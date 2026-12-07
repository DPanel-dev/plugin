SHELL := /bin/bash
# Keep a caller-supplied tag literal, including when it comes from a GitHub ref.
override VERSION := $(value VERSION)
export VERSION

.PHONY: build
build:
	@set -eu; \
	VERSION=$${VERSION:-beta-$$(date -u +%Y%m%d%H%M%S)}; version=$${VERSION#v}; \
	[[ $$VERSION =~ ^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$$ && -n $$version ]] || { echo 'Invalid VERSION' >&2; exit 1; }; \
	source_url="$${GITHUB_SERVER_URL:-https://github.com}/$${GITHUB_REPOSITORY:-DPanel-dev/plugin}"; \
	tags=("$$VERSION" latest); labels=(--label com.dpanel.store.root=/); \
	if [[ -n $${GITHUB_SHA:-} ]]; then \
		release=$$GITHUB_SHA; tags+=("sha-$$release"); labels+=(--label "com.dpanel.store.commit=$$release"); \
	else \
		release="worktree-$$(uuidgen)"; \
	fi; \
	refs=(); for tag in "$${tags[@]}"; do \
		refs+=(--tag "docker.io/dpanel/plugin:$$tag" --tag "registry.cn-hangzhou.aliyuncs.com/dpanel/plugin:$$tag"); \
	done; \
	printf 'Publishing dpanel/plugin:%s and latest\n' "$$VERSION"; \
	printf 'FROM scratch\nCOPY . /\n' | docker buildx build -f - . \
		--platform linux/amd64 --provenance=false --output type=image,oci-mediatypes=true,push=true \
		--annotation "manifest:com.dpanel.version=$$version" --annotation "manifest:com.dpanel.release=$$release" \
		--label "com.dpanel.version=$$version" --label "com.dpanel.release=$$release" \
		--label "com.dpanel.image.createdAt=$$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
		--label "com.dpanel.store.source=$$source_url" \
		--label com.dpanel.plugin.root=/ --label "com.dpanel.plugin.source=$$source_url" \
		"$${labels[@]}" "$${refs[@]}"
