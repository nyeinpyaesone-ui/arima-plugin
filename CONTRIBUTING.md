# Contributing to ARIMA

## Development environment

Use the repository Dev Container as the canonical development environment. Open the repository in VS Code and select **Dev Containers: Reopen in Container**, or create a GitHub Codespace from the feature branch.

The container pins Go 1.26.11, Node.js 22 and Python 3.12, installs Docker Compose support, downloads Go modules, runs `npm ci`, and installs the repository Git hooks. Do not install project dependencies globally.

After the container is ready:

```sh
cp configs/arima.env.example .env
make dev-config
make dev-up
```

The local environment uses sample-only credentials. Never place production credentials in `.env`, tracked files, terminal transcripts or pull-request comments.

## Work-item execution

1. Start from an up-to-date `main` and create a focused branch: `feat/<topic>`, `fix/<topic>` or `chore/<topic>`.
2. Read the relevant code, migrations, tests and runbooks before editing.
3. Write a short task plan with scope, invariants, tests and rollback considerations.
4. Implement one logical change at a time. Update tests and documentation with behavior changes.
5. Run the relevant targeted tests while iterating.
6. Run `pre-commit run --all-files` before opening a PR. The installed pre-commit hook also runs on every commit.
7. The pre-push hook runs `make check` and `make web-check`. CI remains the authoritative integration and container verification.
8. Push the branch and open/update a draft PR. Never push directly to `main`.

## Commit and push policy

Use Conventional Commits:

- `feat(scope): add capability`
- `fix(scope): correct behavior`
- `test(scope): cover regression`
- `chore(scope): update tooling`
- `docs(scope): explain workflow`

Keep commits small and independently reviewable. A commit should represent one coherent change and include its tests/docs. Do not amend or force-push shared branch history. Do not commit generated artifacts, local environment files, credentials or unreviewed database dumps.

This repository requires signed-off commits. Before committing, configure your verified Git identity and use:

```sh
git config user.name "Your verified GitHub name"
git config user.email "Your verified GitHub noreply or verified email"
git commit -s -m "type(scope): concise imperative summary"
```

Do not invent another contributor's identity or add a sign-off on their behalf.

## Required checks

```sh
go mod verify
make check
make web-check
pre-commit run --all-files
docker compose --env-file configs/arima.env.example config --quiet
docker compose --env-file configs/arima.env.example --env-file configs/arima.worker.env.example -f compose.yaml -f compose.worker.yaml config --quiet
```

For database changes, add migration-forward and tenant/RLS integration coverage. Never weaken forced RLS or grant broad worker/provisioner access to make a test pass.

## Pull-request gate

A PR is ready for review only when:

- Scope and security invariants are described.
- Tests cover the changed behavior and relevant failure paths.
- Formatting, vet, tests, frontend build and workflow checks pass.
- Compose smoke tests and container builds pass in CI.
- No secrets or generated files are included.
- Remaining environment-dependent checks are clearly listed.

Keep PRs draft while any required check is failing or unverified. Merge only after required reviews and branch-protection checks pass.
