# Development flow and environment setup

## Canonical development environment

Use the repository Dev Container or GitHub Codespaces. It provides the pinned Go 1.26.11, Node.js 22 and Python 3.12 toolchains plus Docker Compose support. The post-create script verifies tool versions, downloads Go modules, runs `npm ci`, creates an isolated Python virtual environment for pre-commit, and installs the pre-commit/pre-push hooks.

Open the repository in VS Code and select **Dev Containers: Reopen in Container**, or launch a Codespace from the feature branch.

After bootstrap:

```sh
cp configs/arima.env.example .env
make dev-config
make dev-up
curl --fail --silent --show-error http://127.0.0.1:8080/health/live
curl --fail --silent --show-error http://127.0.0.1:8080/health/ready
```

The database volume persists after `make dev-down`; do not use `docker compose down -v` unless you intend to delete local data. The optional worker requires a real HTTPS webhook receiver and token in the ignored local `.env`; do not start it with placeholder values.

## Git workflow

1. Branch from current `main`: `feat/<short-name>`, `fix/<short-name>` or `chore/<short-name>`.
2. Keep each change focused and update tests, migrations, API contracts and runbooks together.
3. Use Conventional Commits and `git commit -s` with your own verified Git identity.
4. Pre-commit runs formatting and repository hygiene checks. Pre-push runs `make check` and `make web-check`.
5. Push normally and open a draft PR to `main`. Never force-push shared history or push directly to `main`.
6. CI builds this exact Dev Container using `devcontainers/ci` and runs `make check`, `make web-check`, pre-commit hooks and Compose configuration validation inside it. The separate repository CI remains authoritative for PostgreSQL integration, live Compose API/worker smoke tests, security scans and container builds. A passing Dev Container job proves the committed toolchain/bootstrap path, not a developer's local Codespace session. Keep the PR draft until all required checks pass and review is complete.

See [Contributing](../CONTRIBUTING.md) and the [engineering execution plan](engineering-execution-plan.md) for task sequencing and acceptance criteria.

## Environment and secrets

The application does not load dotenv files automatically. Compose reads the root `.env` and passes only explicitly configured values to each service. The tracked `configs/arima.env.example` contains local-only sample credentials. Never use those values in staging or production.

Never put production credentials in tracked files, command-line arguments, logs, screenshots or issue comments. Use the hosting provider's secret manager and protected GitHub Environments for deployment controls.

## Local verification

```sh
go mod verify
make check
make web-check
pre-commit run --all-files
docker compose --env-file configs/arima.env.example config --quiet
docker compose --env-file configs/arima.env.example --env-file configs/arima.worker.env.example -f compose.yaml -f compose.worker.yaml config --quiet
```

The worker scheduler/tenant catalogue and its PostgreSQL grants are security-sensitive. The worker must not receive broad membership or business-record access to resolve scheduler startup failures. Keep tenant event operations inside tenant-scoped transactions protected by forced RLS.

## Current implementation and remaining gates

The repository contains the Go API, PostgreSQL tenant isolation and authorization, ZITADEL browser auth/session flow, organization onboarding, customer workflows, and a separate transactional outbox worker. It is not a complete ERP. Inventory, sales, procurement, accounting, payments, payroll, reporting and approval workflows remain future domain releases.

A real OIDC staging application, production database roles/TLS, webhook receiver and monitoring, staging browser E2E, rollback rehearsal and production operations review remain required before production use.
