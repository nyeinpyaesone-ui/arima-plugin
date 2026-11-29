# Pinned multi-architecture Microsoft Go development image.
# Keep this aligned with go.mod's toolchain directive.
FROM mcr.microsoft.com/devcontainers/go:1.26-bookworm@sha256:f848c0d10256ec05e45b0d84a7f3eb1cf33ec1f6c6b4a596ae66aa081018b6ff

USER root
RUN apt-get update \
    && apt-get install --yes --no-install-recommends \
      ca-certificates curl jq postgresql-client shellcheck \
    && rm -rf /var/lib/apt/lists/*

# Keep the Go module and build caches in image-owned, vscode-writable paths.
# Do not mount Docker named volumes over these paths: fresh local volumes may
# be initialized as root and mask this image-layer ownership.
RUN mkdir -p /go/pkg/mod /home/vscode/.cache/go-build \
    && chown -R vscode:vscode /go/pkg/mod /home/vscode/.cache/go-build

USER vscode
