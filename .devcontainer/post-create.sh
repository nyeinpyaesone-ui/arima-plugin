#!/usr/bin/env bash
set -euo pipefail
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"
echo "Preparing the pinned Go module graph..."
go mod download
go mod verify
echo "Installing the locked React/Vite workspace dependencies..."
npm --prefix web ci --no-audit --no-fund
echo "Workspace ready. Local services are intentionally not started automatically."
echo "Start PostgreSQL and the API with: make dev-up"
echo "Start the outbox worker only after configuring a real HTTPS receiver in ignored .env: make dev-worker"
