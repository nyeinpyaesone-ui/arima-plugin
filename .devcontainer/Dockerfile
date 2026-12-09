# Pinned multi-architecture Microsoft Go development image.
# Keep this aligned with go.mod's toolchain directive.
FROM mcr.microsoft.com/devcontainers/go:1.26-bookworm@sha256:f848c0d10256ec05e45b0d84a7f3eb1cf33ec1f6c6b4a596ae66aa081018b6ff

USER root
RUN apt-get update \
    && apt-get install --yes --no-install-recommends \
      ca-certificates curl jq postgresql-client shellcheck \
    && rm -rf /var/lib/apt/lists/*

# Keep Go's module and build caches under the remote user's home directory.
# Dev Containers may update vscode's UID to match the host workspace; paths
# outside the home directory can retain the image's original numeric ownership.
# Explicitly select the module's minimum toolchain because this pinned base image
# can lag behind Go patch releases. The Go command downloads and verifies it.
ENV GOPATH=/home/vscode/go \
    GOTOOLCHAIN=go1.26.11+auto
RUN mkdir -p /home/vscode/go/pkg/mod /home/vscode/.cache/go-build \
    && chown -R vscode:vscode /home/vscode/go /home/vscode/.cache/go-build

USER vscode
