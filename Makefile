SHELL := /bin/bash
.DEFAULT_GOAL := build
# Keep a caller-supplied tag literal, including when it comes from a GitHub ref.
override VERSION := $(value VERSION)
export VERSION

.PHONY: build
build:
	@set -euo pipefail; \
	tmp=$$(mktemp -d); trap 'rm -rf "$$tmp"' EXIT; mkdir "$$tmp/store"; \
	source_url=https://github.com/DPanel-dev/plugin; repo=docker.io/dpanel/plugin; \
	release=; labels=(--label com.dpanel.store.root=/); \
	if [[ -z $$VERSION ]]; then \
		version=beta; refs=(--tag "$$repo:beta"); \
	else \
		version=$${VERSION#v}; \
		[[ $$VERSION =~ ^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$$ && -n $$version && $$VERSION != beta && $$VERSION != latest && $$VERSION != sha-* ]] || { echo 'Invalid VERSION' >&2; exit 1; }; \
		tags=("$$VERSION" latest); refs=(); \
		if [[ -n $${GITHUB_SHA:-} ]]; then \
			[[ $$GITHUB_SHA =~ ^[0-9a-f]{40}$$ ]] || { echo 'Expected a full commit SHA in GITHUB_SHA' >&2; exit 1; }; \
			release=$$GITHUB_SHA; labels+=(--label "com.dpanel.store.commit=$$release"); tags+=("sha-$$release"); \
		fi; \
		for tag in "$${tags[@]}"; do refs+=(--tag "$$repo:$$tag" --tag "registry.cn-hangzhou.aliyuncs.com/dpanel/plugin:$$tag"); done; \
		bake_args=(--set server.platform=linux/amd64 --set server.platform+=linux/arm64); \
		for proxy in HTTP_PROXY HTTPS_PROXY NO_PROXY http_proxy https_proxy no_proxy; do \
			if [[ -n $${!proxy:-} ]]; then bake_args+=(--set "server.args.$$proxy"); fi; \
		done; \
		previous='{}'; \
		has_latest=$$(skopeo list-tags "docker://$$repo" | jq -er '.Tags | arrays | (index("latest") != null) | tostring'); \
		if [[ $$has_latest == true ]]; then \
			previous=$$(skopeo --override-os linux --override-arch amd64 inspect --config "docker://$$repo:latest" | jq -ce '.config | objects | (.Labels // {}) | objects'); \
		fi; \
	fi; \
	release=$${release:-worktree-$$(uuidgen)}; \
	for manifest in ./*/manifest.yaml; do \
		dir=$${manifest%/*}; plugin=$${dir##*/}; \
		[[ ! -L $$dir && -f $$manifest && -f $$dir/docker-compose.yaml ]] || { echo "Invalid plugin directory: $$dir" >&2; exit 1; }; \
		name=$$(yq -er '.plugin.name | select(tag == "!!str" and length > 0)' "$$manifest"); \
		[[ $$name == "$$plugin" ]] || { echo "Plugin name differs from directory: $$plugin" >&2; exit 1; }; \
		plugin_version=$$(yq -er '.plugin.version | select(tag == "!!str" and length > 0)' "$$manifest"); \
		key="com.dpanel.plugin.$$name.version"; labels+=(--label "$$key=$$plugin_version"); \
		exclude=(--exclude=.git --exclude=.DS_Store --exclude=node_modules); \
		if [[ -n $$VERSION ]]; then \
			prebuild=$$(yq -er '(.plugin.package.prebuild // false) | select(tag == "!!bool") | to_string' "$$manifest"); \
			if [[ $$prebuild == true ]]; then \
				image=$$(docker compose -f "$$dir/docker-compose.yaml" config --images server); \
				[[ $$image =~ ^dpanel/plugin:[a-z0-9][a-z0-9_-]*$$ && $$image != dpanel/plugin:latest && $$image != dpanel/plugin:beta && $$image != "dpanel/plugin:$$VERSION" && $$image != dpanel/plugin:sha-* ]] || { echo "Invalid runtime image: $$image" >&2; exit 1; }; \
				yq -e '.services.server.build != null' "$$dir/docker-compose.yaml" >/dev/null || { echo "Missing server.build: $$plugin" >&2; exit 1; }; \
				old_version=$$(jq -er --arg key "$$key" '.[$$key] // "" | strings' <<< "$$previous"); \
				if [[ $$old_version == "$$plugin_version" ]]; then echo "Skip $$image ($$plugin_version)"; else \
					echo "Publishing $$image ($$plugin_version)"; \
					(cd "$$dir" && docker buildx bake -f docker-compose.yaml --push "$${bake_args[@]}" server); \
				fi; \
			fi; \
			yq -er '(.plugin.package.ignore // []) | select(tag == "!!seq" and all_c(tag == "!!str" and test("^[[:alnum:]_. /-]+$$"))) | join("\n")' "$$manifest" > "$$tmp/paths"; \
			while IFS= read -r path; do \
				[[ -z $$path ]] && continue; path=$${path%/}; \
				case "/$$path/" in *'//'*|*'/../'*|*'/./'*) echo "Invalid ignore directory: $$path" >&2; exit 1;; esac; \
				printf '/%s/\n' "$$path"; \
			done < "$$tmp/paths" > "$$tmp/ignore"; \
			exclude+=(--exclude=dist --exclude-from="$$tmp/ignore"); \
		else \
			exclude+=(--exclude=/build/ --exclude=/dist/ --exclude=/tests/ --exclude=/Makefile); \
		fi; \
		rsync -rt "$${exclude[@]}" "$$dir/" "$$tmp/store/$$name/"; \
	done; \
	echo "Publishing store: $$version"; \
	printf 'FROM scratch\nCOPY . /\n' | docker buildx build -f - "$$tmp/store" \
		--platform linux/amd64 --provenance=false --output type=image,oci-mediatypes=true,push=true \
		--metadata-file "$${STORE_METADATA_FILE:-$$tmp/store-image.json}" \
		--annotation "manifest:com.dpanel.version=$$version" --annotation "manifest:com.dpanel.release=$$release" \
		--label "com.dpanel.version=$$version" --label "com.dpanel.release=$$release" \
		--label "com.dpanel.image.createdAt=$$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
		--label "com.dpanel.store.source=$$source_url" --label com.dpanel.plugin.root=/ --label "com.dpanel.plugin.source=$$source_url" \
		"$${labels[@]}" "$${refs[@]}"
