#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

printf '\n==> Verifying toolchain\n'
go version
node --version
npm --version
python3 --version
docker compose version

printf '\n==> Preparing Python tooling\n'
python3 -m venv .devcontainer/.venv
.devcontainer/.venv/bin/python -m pip install --upgrade pip
.devcontainer/.venv/bin/python -m pip install 'pre-commit==4.2.0'
export PATH="$PWD/.devcontainer/.venv/bin:$PATH"

printf '\n==> Preparing Go dependencies\n'
go mod download
go mod verify

printf '\n==> Preparing frontend dependencies\n'
npm --prefix web ci --no-audit --no-fund

printf '\n==> Installing Git hooks\n'
make hooks-install

printf '\nDev Container bootstrap complete. Run "make dev-up" to start the local stack.\n'
