# ARIMA development container

This is a development-only toolchain, not the production runtime image.

## Included toolchain

- Go 1.26 on the pinned Microsoft Debian Bookworm development image.
- Node.js 22 and npm for the React/Vite frontend.
- Docker CLI, Buildx and Compose via Docker-outside-of-Docker.
- GitHub CLI, PostgreSQL client, jq, curl and ShellCheck.
- VS Code Go, Docker, YAML and GitHub Actions extensions.

The image supports AMD64 and ARM64. Its base is pinned by OCI digest; update that digest deliberately and validate both architectures through CI.

## Open the workspace

1. Install Docker Desktop or a supported Docker Engine with Compose.
2. Open this repository in VS Code.
3. Run the Dev Containers: Reopen in Container command.
4. Wait for post-create.sh to verify Go modules and install the committed web lockfile.

GitHub Codespaces can use the same .devcontainer/devcontainer.json.

## Start local services

The workspace does not start services or create local credentials automatically.

    make dev-up
    curl --fail --silent --show-error http://127.0.0.1:8080/health/live
    curl --fail --silent --show-error http://127.0.0.1:8080/health/ready

Run the frontend in another terminal:

    npm --prefix web run dev -- --host 0.0.0.0

The worker is opt-in. Configure a real HTTPS receiver and its local-only token in the ignored root .env before running make dev-worker. Never use the example placeholder receiver as a live destination.

## Validate the workspace

    bash .devcontainer/validate.sh

GitHub Actions builds and publishes the prebuilt workspace image to GHCR from trusted main pushes. Pull requests build and validate the image without publishing. The repository configuration remains Dockerfile-based so contributors can build from source without depending on GHCR package visibility.

## Security boundaries

- Never place real credentials in tracked files, devcontainer metadata, image build arguments or container labels.
- Checked-in configs/*.env.example files are local-only examples, not production secrets.
- Production database URLs and webhook credentials belong in the hosting provider's secret manager.
- The Docker socket grants substantial host access. Use this workspace only on a trusted development machine or isolated Codespace; do not treat the container as a security boundary.
- Worker health port 8081 is local-development-only and must remain private in deployed environments.
- This configuration does not select an OIDC provider, create an identity-provider application, or provision tenant identities.
