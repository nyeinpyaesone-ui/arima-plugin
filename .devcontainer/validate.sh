#!/usr/bin/env bash
set -euo pipefail
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"
echo "== Toolchain =="
go version
node --version
npm --version
docker --version
docker compose version
psql --version
gh --version
shellcheck --version
echo "== Go verification =="
go mod verify
make check
echo "== Web verification =="
npm --prefix web ci --no-audit --no-fund
npm --prefix web run typecheck
npm --prefix web run build
echo "== Compose configuration validation =="
docker compose --env-file configs/arima.env.example config --quiet
docker compose --env-file configs/arima.env.example --env-file configs/arima.worker.env.example -f compose.yaml -f compose.worker.yaml config --quiet
echo "Dev Container validation passed."
