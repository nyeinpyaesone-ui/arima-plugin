#!/usr/bin/env bash
set -euo pipefail
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"
echo "== Toolchain =="
go version
test "$(go env GOVERSION)" = "go1.26.11" || {
  echo "Expected Go 1.26.11 to match go.mod and CI." >&2
  exit 1
}
node --version
npm --version
docker --version
docker compose version
psql --version
gh --version
shellcheck --version
echo "== Shell verification =="
shellcheck .devcontainer/post-create.sh .devcontainer/validate.sh scripts/arima-setup.sh scripts/env-preflight.sh scripts/migrate-local.sh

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
