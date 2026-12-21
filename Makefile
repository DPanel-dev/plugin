SHELL := /bin/bash
.DEFAULT_GOAL := help
.PHONY: help build package

# Treat command-line values (including Git tags) as data, not Make expressions.
override VERSION := $(value VERSION)
override NAME := $(value NAME)
export VERSION NAME

override repo := docker.io/dpanel/plugin
override store := runtime/store
pluginName := [a-z0-9][a-z0-9-]*[-_][a-z0-9][a-z0-9-]*
pluginExclude := --exclude=.git --exclude=.DS_Store --exclude=node_modules
sourceExclude := $(pluginExclude) --exclude=/build/ --exclude=/dist/ --exclude=/tests/ --exclude=/Makefile
setup = set -euo pipefail; fail() { echo "$$*" >&2; exit 1; }

prepareRuntime = \
	[[ ! -L runtime ]] || fail 'Invalid runtime directory'; \
	mkdir -p runtime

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
	done <<< "$$context_list"

checkPrebuild = \
	image=$$(jq -er '.server | select(.build != null) | .image | strings' <<< "$$config") || fail "Missing server.build or server.image: $$name"; \
	[[ $$image =~ ^dpanel/plugin:[a-z0-9][a-z0-9_-]*$$ && $$image != dpanel/plugin:latest && $$image != dpanel/plugin:beta && \
		$$image != "dpanel/plugin:$$VERSION" && $$image != dpanel/plugin:sha-* ]] || fail "Invalid runtime image: $$name"

readStore = \
	$(prepareRuntime); \
	manifest=$$(yq -o=json '.' manifest.yaml | jq -ces '$(storeFilter)')

prepareStore = \
	if [[ -z $$VERSION ]]; then manifest=$$(jq -c '.apps[].prebuild = false' <<< "$$manifest"); fi; \
	if [[ -z $$release ]]; then release=worktree-$$(uuidgen); fi; \
	source=$$(jq -r '.repository.source' <<< "$$manifest"); \
	app_list=$$(jq -c '.apps[]' <<< "$$manifest"); publish=(); \
	while IFS= read -r app; do \
		[[ -n $$app ]] || break; \
		name=$$(jq -r '.name' <<< "$$app"); \
		$(readPlugin); \
		if [[ -z $$VERSION ]]; then \
			exclude=($(sourceExclude)); \
		else \
			channel=$$(jq -r '.channel' <<< "$$app"); \
			[[ $$channel == stable ]] || continue; \
			exclude=($(pluginExclude) --exclude=dist); \
			ignore=$$(jq -r '.ignore[] | rtrimstr("/")' <<< "$$app"); \
			while IFS= read -r path; do [[ -n $$path ]] && exclude+=("--exclude=/$$path/"); done <<< "$$ignore"; \
		fi; \
		dir="$$store_dir/$$name"; \
		rsync -rt "$${exclude[@]}" "./$$name/" "$$dir/"; \
		prebuild=$$(jq -r '.prebuild' <<< "$$app"); \
		if [[ $$prebuild == true ]]; then dir=./$$name; fi; \
		$(checkCompose); \
		if [[ $$prebuild == true ]]; then $(checkPrebuild); fi; \
		publish+=("$$app"); \
		args+=(--label "com.dpanel.plugin.$$name.version=$$plugin_version"); \
	done <<< "$$app_list"; \
	[[ $${\#publish[@]} -gt 0 ]] || fail 'No plugins to publish for this store'; \
	created_at=$$(date -u +%Y-%m-%dT%H:%M:%SZ); \
	printf '%s\n' "$${publish[@]}" | jq -s --arg source "$$source" --arg version "$$version" --arg release "$$release" --arg createdAt "$$created_at" \
		'{repository: {$$source, $$version, $$release, $$createdAt}, apps: map({name,channel,bootstrap,prebuild})}' | \
		yq -p=json -o=yaml '(.repository.version, .repository.release, .repository.createdAt) style="double"' - > "$$store_dir/manifest.yaml"

readLatest = \
	latest='{}'; \
	has_latest=$$(skopeo list-tags docker://$(repo) | jq -er '.Tags | arrays | (index("latest") != null) | tostring'); \
	if [[ $$has_latest == true ]]; then \
		latest=$$(skopeo --override-os linux --override-arch amd64 inspect --config docker://$(repo):latest | \
			jq -ce '.config | objects | (.Labels // {}) | objects | with_entries(select(.key | startswith("com.dpanel.plugin.")))'); \
	fi

prebuild = \
	$(readPlugin); \
	dir=./$$name; \
	$(checkCompose); \
	$(checkPrebuild); \
	old_version=$$(jq -er --arg key "com.dpanel.plugin.$$name.version" '.[$$key] // "" | strings' <<< "$$latest"); \
	if [[ $$old_version == "$$plugin_version" ]]; then echo "Skip $$image ($$plugin_version)"; continue; fi; \
	args=(--set server.platform=linux/amd64 --set server.platform+=linux/arm64); \
	for proxy in HTTP_PROXY HTTPS_PROXY NO_PROXY http_proxy https_proxy no_proxy; do \
		if [[ -n $${!proxy:-} ]]; then args+=(--set "server.args.$$proxy"); fi; \
	done; \
	echo "Publishing $$image ($$plugin_version)"; \
	(cd "$$dir" && docker buildx bake -f docker-compose.yaml --push "$${args[@]}" server)

# Read the previous release once for the whole batch, never for a source-only store.
prebuildList = \
	name_list=$$(yq -r '.apps[] | select(.prebuild) | .name' $(store)/manifest.yaml); \
	if [[ -n $$name_list ]]; then \
		$(readLatest); \
		for name in $$name_list; do \
			$(prebuild); \
		done; \
	fi

help:
	@highlight=; reset=; \
	if [[ -t 1 && $$TERM != dumb && -z $$NO_COLOR ]]; then \
		highlight=$$'\033[1;36m'; reset=$$'\033[0m'; \
	fi; \
	printf '%s\n' "$${highlight}DPanel Plugin - 插件打包与发布工具$${reset}" \
		'' "$${highlight}Usage:$${reset}" \
		'  make <command> [options]' \
		'' "$${highlight}Commands:$${reset}"; \
	printf '  %-12s%s\n' \
		help    '显示帮助信息' \
		build   '构建并发布插件商店' \
		package '打包单个插件为 ZIP 文件'; \
	printf '\n%s\n' "$${highlight}Options:$${reset}"; \
	printf '  %-12s%s\n' \
		VERSION '商店发布版本，未指定时发布测试版' \
		NAME    '插件目录名，与插件清单中的 plugin.name 一致'; \
	printf '\n%s\n' "$${highlight}Examples:$${reset}"; \
	printf '  %-34s%s\n' \
		'make build'                     '发布测试版商店' \
		'make build VERSION=1.0.0'       '发布正式版商店' \
		'make package NAME=dp-demo'      '独立打包指定插件'; \
	printf '\n%s\n' "$${highlight}Output:$${reset}"; \
	printf '  %-34s%s\n' \
		'runtime/store/'     '商店构建目录' \
		'runtime/<name>.zip' '单插件安装包'

package:
	@$(setup); \
	[[ $$NAME =~ ^$(pluginName)$$ ]] || fail 'Usage: make package NAME=dp-xxx'; \
	name=$$NAME; \
	$(readPlugin); \
	$(prepareRuntime); \
	package_dir=$$(mktemp -d runtime/.package.XXXXXXXX); \
	trap 'rm -rf "$$package_dir"' EXIT; \
	dir="$$package_dir/$$name"; \
	rsync -rt $(sourceExclude) "./$$name/" "$$dir/"; \
	$(checkCompose); \
	(cd "$$dir" && zip -q -X -y -r ../package.zip .); \
	[[ ! -d runtime/$$NAME.zip ]] || fail "Invalid package destination: runtime/$$NAME.zip"; \
	mv -f "$$package_dir/package.zip" "runtime/$$NAME.zip"; \
	echo "Created runtime/$$NAME.zip"

build:
	@$(setup); \
	$(readStore); \
	rm -rf $(store); rm -f runtime/image-args runtime/store-image.json; \
	mkdir $(store); store_dir=$(store); \
	release=; \
	if [[ -z $$VERSION ]]; then \
		version=beta; args=(--tag $(repo):beta); \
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
	$(prepareStore); \
	printf '%s\n' "$${args[@]}" \
		--annotation "manifest:com.dpanel.version=$$version" --annotation "manifest:com.dpanel.release=$$release" \
		--label "com.dpanel.version=$$version" --label "com.dpanel.release=$$release" \
		--label "com.dpanel.image.createdAt=$$created_at" --label com.dpanel.store.root=/ --label "com.dpanel.store.source=$$source" \
		--label com.dpanel.plugin.root=/ --label "com.dpanel.plugin.source=$$source" > runtime/image-args; \
	echo "Prepared $(store) ($$version)"
	@$(setup); $(prebuildList)
	@set -euo pipefail; \
	args=(); while IFS= read -r arg; do args+=("$$arg"); done < runtime/image-args; \
	echo 'Publishing $(store)'; \
	printf 'FROM scratch\nCOPY . /\n' | docker buildx build -f - $(store) \
		--platform linux/amd64 --provenance=false --output type=image,oci-mediatypes=true,push=true \
		--metadata-file "$${STORE_METADATA_FILE:-runtime/store-image.json}" "$${args[@]}"
