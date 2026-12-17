SHELL := /bin/bash
.DEFAULT_GOAL := build
.PHONY: prepare prebuild build

# Treat command-line values (including Git tags) as data, not Make expressions.
override VERSION := $(value VERSION)
override NAME := $(value NAME)
export VERSION NAME

override repo := docker.io/dpanel/plugin
override store := runtime/store
pluginName := [a-z0-9][a-z0-9-]*[-_][a-z0-9][a-z0-9-]*
setup = set -euo pipefail; fail() { echo "$$*" >&2; exit 1; }

# Defaults apply only to absent keys, not explicit nulls or unknown fields.
storeFilter := \
	def directory: type == "string" and test("\\A[[:alnum:]_. /-]+\\z") and \
		(rtrimstr("/") | split("/") | length > 0 and all(. != "" and . != "." and . != "..")); \
	if length != 1 then error("expected one YAML document") else .[0] end \
	| if (.repository.source | type != "string" or endswith(".git") or endswith("/") or \
		(test("\\Ahttps?://[a-zA-Z0-9._:-]+/[a-zA-Z0-9._/-]+\\z") | not)) \
	  then error("invalid repository.source") else . end \
	| if (.apps | type != "array") then error("apps must be an array") else . end \
	| .apps |= map( \
		if type != "object" or (.name | type != "string" or (test("\\A$(pluginName)\\z") | not)) \
		then error("invalid apps entry or plugin name") else . end \
		| {channel:"stable", bootstrap:"compose", prebuild:false, ignore:[]} + . \
		| if (keys - ["name","channel","bootstrap","prebuild","ignore"] | length > 0) then error("\(.name): unknown store field") \
		  elif .channel != "stable" and .channel != "beta" then error("\(.name): invalid channel") \
		  elif .bootstrap != "compose" then error("\(.name): invalid bootstrap") \
		  elif (.prebuild | type != "boolean") then error("\(.name): invalid prebuild") \
		  elif (.ignore | type != "array" or (all(.[]; directory) | not)) then error("\(.name): invalid ignore directory") \
		  else . end) \
	| (.apps | group_by(.name) | map(select(length > 1) | .[0].name)) as $$duplicate \
	| if $$duplicate != [] then error("duplicate plugin name: \($$duplicate | join(", "))") else . end

# Both a full release and a standalone prebuild must check the source before pushing.
readPlugin = \
	[[ -d ./$$name && ! -L ./$$name ]] || fail "Invalid plugin directory: $$name"; \
	for file in manifest.yaml docker-compose.yaml; do \
		[[ -f ./$$name/$$file && -s ./$$name/$$file && ! -L ./$$name/$$file ]] || fail "Invalid file: $$name/$$file"; \
	done; \
	plugin_version=$$(yq -o=json '.plugin' "./$$name/manifest.yaml" | jq -ers --arg name "$$name" \
		'select(length == 1 and .[0].name == $$name) | .[0].version | strings | select(test("\\A[^[:space:][:cntrl:]]+\\z"))') \
		|| fail "Invalid plugin.name or plugin.version: $$name"

checkCompose = \
	config=$$(docker compose -f "$$dir/docker-compose.yaml" config --format json --no-path-resolution | \
		jq -ce '.services | objects | select(length > 0) | map_values({image,build})') || fail "Invalid Compose configuration: $$name"; \
	root=$$(realpath "$$dir"); \
	context_list=$$(jq -r '.[] | select(.build != null) | [.build.context, (.build.dockerfile // "Dockerfile")] | @tsv' <<< "$$config"); \
	while IFS=$$'\t' read -r context dockerfile; do \
		[[ -n $$context_list ]] || break; \
		[[ $$context != /* && $$dockerfile != /* && -d $$root/$$context ]] || fail "Invalid build context: $$name/$$context"; \
		context_dir=$$(realpath "$$root/$$context"); \
		[[ $$context_dir == "$$root" || $$context_dir == "$$root/"* ]] || fail "Build context outside plugin: $$name/$$context"; \
		path=$$(realpath "$$context_dir/$$dockerfile") || fail "Missing Dockerfile: $$name/$$context/$$dockerfile"; \
		[[ $$path == "$$root/"* && -f $$path && -s $$path ]] || fail "Invalid Dockerfile: $$name/$$context/$$dockerfile"; \
	done <<< "$$context_list"; \
	if [[ $$prebuild == true ]]; then \
		image=$$(jq -er '.server | select(.build != null) | .image | strings' <<< "$$config") || fail "Missing server.build or server.image: $$name"; \
		[[ $$image =~ ^dpanel/plugin:[a-z0-9][a-z0-9_-]*$$ && $$image != dpanel/plugin:latest && $$image != dpanel/plugin:beta && \
			$$image != "dpanel/plugin:$$VERSION" && $$image != dpanel/plugin:sha-* ]] || fail "Invalid runtime image: $$name"; \
	fi

# Resolve all channel-specific settings here. The build consumes only the staged output.
prepare:
	@$(setup); \
	[[ ! -L runtime ]] || fail 'Invalid runtime directory'; \
	mkdir -p runtime; \
	rm -rf $(store); rm -f runtime/image-args runtime/store-image.json; \
	mkdir $(store)
	@$(setup); \
	manifest=$$(yq -o=json '.' manifest.yaml | jq -ces '$(storeFilter)'); \
	release=; \
	if [[ -z $$VERSION ]]; then \
		version=beta; args=(--tag $(repo):beta); \
		manifest=$$(jq -c '.apps[].prebuild = false' <<< "$$manifest"); \
	else \
		version=$${VERSION#v}; \
		[[ $$VERSION =~ ^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$$ && -n $$version && $$VERSION != beta && $$VERSION != latest && $$VERSION != sha-* ]] || fail 'Invalid VERSION'; \
		tags=("$$VERSION" latest); args=(); \
		if [[ -n $${GITHUB_SHA:-} ]]; then \
			[[ $$GITHUB_SHA =~ ^[0-9a-f]{40}$$ ]] || fail 'Expected a full commit SHA in GITHUB_SHA'; \
			release=$$GITHUB_SHA; tags+=("sha-$$release"); args+=(--label "com.dpanel.store.commit=$$release"); \
		fi; \
		for tag in "$${tags[@]}"; do args+=(--tag "$(repo):$$tag" --tag "registry.cn-hangzhou.aliyuncs.com/dpanel/plugin:$$tag"); done; \
	fi; \
	if [[ -z $$release ]]; then release=worktree-$$(uuidgen); fi; \
	source=$$(jq -r '.repository.source' <<< "$$manifest"); \
	app_list=$$(jq -c '.apps[]' <<< "$$manifest"); publish=(); \
	while IFS= read -r app; do \
		[[ -n $$app ]] || break; \
		name=$$(jq -r '.name' <<< "$$app"); \
		$(readPlugin); \
		exclude=(--exclude=.git --exclude=.DS_Store --exclude=node_modules); \
		if [[ -z $$VERSION ]]; then \
			exclude+=(--exclude=/build/ --exclude=/dist/ --exclude=/tests/ --exclude=/Makefile); \
		else \
			channel=$$(jq -r '.channel' <<< "$$app"); \
			[[ $$channel == stable ]] || continue; \
			exclude+=(--exclude=dist); \
			ignore=$$(jq -r '.ignore[] | rtrimstr("/")' <<< "$$app"); \
			while IFS= read -r path; do [[ -n $$path ]] && exclude+=("--exclude=/$$path/"); done <<< "$$ignore"; \
		fi; \
		dir=$(store)/$$name; \
		rsync -rt "$${exclude[@]}" "./$$name/" "$$dir/"; \
		prebuild=$$(jq -r '.prebuild' <<< "$$app"); \
		if [[ $$prebuild == true ]]; then dir=./$$name; fi; \
		$(checkCompose); \
		publish+=("$$app"); \
		args+=(--label "com.dpanel.plugin.$$name.version=$$plugin_version"); \
	done <<< "$$app_list"; \
	[[ $${#publish[@]} -gt 0 ]] || fail 'No plugins to publish for this store'; \
	created_at=$$(date -u +%Y-%m-%dT%H:%M:%SZ); \
	printf '%s\n' "$${publish[@]}" | jq -s --arg source "$$source" --arg version "$$version" --arg release "$$release" --arg createdAt "$$created_at" \
		'{repository: {$$source, $$version, $$release, $$createdAt}, apps: map({name,channel,bootstrap,prebuild})}' | \
		yq -p=json -o=yaml '(.repository.version, .repository.release, .repository.createdAt) style="double"' - > $(store)/manifest.yaml; \
	printf '%s\n' "$${args[@]}" \
		--annotation "manifest:com.dpanel.version=$$version" --annotation "manifest:com.dpanel.release=$$release" \
		--label "com.dpanel.version=$$version" --label "com.dpanel.release=$$release" \
		--label "com.dpanel.image.createdAt=$$created_at" --label com.dpanel.store.root=/ --label "com.dpanel.store.source=$$source" \
		--label com.dpanel.plugin.root=/ --label "com.dpanel.plugin.source=$$source" > runtime/image-args; \
	echo "Prepared $(store) ($$version)"

readLatest = \
	latest='{}'; \
	has_latest=$$(skopeo list-tags docker://$(repo) | jq -er '.Tags | arrays | (index("latest") != null) | tostring'); \
	if [[ $$has_latest == true ]]; then \
		latest=$$(skopeo --override-os linux --override-arch amd64 inspect --config docker://$(repo):latest | \
			jq -ce '.config | objects | (.Labels // {}) | objects | with_entries(select(.key | startswith("com.dpanel.plugin.")))'); \
	fi

prebuild:
	@$(setup); \
	name=$$NAME; \
	[[ $$name =~ ^$(pluginName)$$ ]] || fail 'Usage: make prebuild NAME=dp-xxx'; \
	yq -o=json '.' manifest.yaml | jq -e --arg name "$$name" 'any(.apps[]; .name == $$name)' >/dev/null || fail "Unknown plugin: $$name"; \
	$(readPlugin); \
	dir=./$$name; prebuild=true; \
	$(checkCompose); \
	latest=$${STORE_LATEST_LABELS:-}; \
	if [[ -z $$latest ]]; then $(readLatest); fi; \
	old_version=$$(jq -er --arg key "com.dpanel.plugin.$$name.version" '.[$$key] // "" | strings' <<< "$$latest"); \
	if [[ $$old_version == "$$plugin_version" ]]; then echo "Skip $$image ($$plugin_version)"; exit 0; fi; \
	args=(--set server.platform=linux/amd64 --set server.platform+=linux/arm64); \
	for proxy in HTTP_PROXY HTTPS_PROXY NO_PROXY http_proxy https_proxy no_proxy; do \
		if [[ -n $${!proxy:-} ]]; then args+=(--set "server.args.$$proxy"); fi; \
	done; \
	echo "Publishing $$image ($$plugin_version)"; \
	cd "$$dir"; docker buildx bake -f docker-compose.yaml --push "$${args[@]}" server

# Read the previous release once for the whole batch, never for a source-only store.
prebuildList = \
	name_list=$$(yq -r '.apps[] | select(.prebuild) | .name' $(store)/manifest.yaml); \
	if [[ -n $$name_list ]]; then \
		$(readLatest); \
		for name in $$name_list; do \
			STORE_LATEST_LABELS="$$latest" $(MAKE) prebuild NAME="$$name"; \
		done; \
	fi

build: prepare
	@set -euo pipefail; $(prebuildList)
	@set -euo pipefail; \
	args=(); while IFS= read -r arg; do args+=("$$arg"); done < runtime/image-args; \
	echo 'Publishing $(store)'; \
	printf 'FROM scratch\nCOPY . /\n' | docker buildx build -f - $(store) \
		--platform linux/amd64 --provenance=false --output type=image,oci-mediatypes=true,push=true \
		--metadata-file "$${STORE_METADATA_FILE:-runtime/store-image.json}" "$${args[@]}"
