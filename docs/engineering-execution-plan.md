# Engineering execution plan

This is the ordered work queue for making the current onboarding branch safe to develop and review. Execute each task as a separate, reviewable commit. Do not combine infrastructure cleanup with ERP feature work.

## Current branch baseline

- Branch: `feat/zitadel-tenant-onboarding`
- PR: #28 (draft; do not merge yet)
- Baseline commit: `3cc897a21748f845870c59aad07927ed3b7e711a`
- Web CI and container build passed at the baseline.
- Go CI failed during the local Compose smoke test: the outbox worker attempted to read `tenant_memberships`, but its database role is intentionally not granted access. The worker did not become ready within the smoke-test window.
- This failure is a least-privilege/query-contract mismatch. Do not solve it by granting the worker membership-table access unless a reviewed security design proves that access is required.

## Execution queue

### DEVX-01 — Reproducible Dev Container

**Status:** Configuration committed; clean-container verification pending.

- [ ] Open the repository in the Dev Container / Codespace.
- [ ] Confirm Go 1.26.11, Node 22, Python 3.12 and Docker Compose.
- [ ] Confirm post-create completes from a clean container.
- [ ] Confirm Go modules and frontend dependencies install without modifying lockfiles.
- [ ] Start the API/web stack using the documented local environment.
- [ ] Record actual command output and environment details in the PR.

**Acceptance:** A clean Codespace can bootstrap without undocumented host dependencies.

### DEVX-02 — Pre-commit and commit discipline

**Status:** Configuration committed; runtime verification pending.

- [ ] Install pre-commit and both Git hook types.
- [ ] Verify formatting/whitespace/YAML/JSON/private-key hooks.
- [ ] Verify pre-push runs `make check` and `make web-check`.
- [ ] Verify a deliberately malformed fixture is rejected, then remove the fixture.
- [ ] Confirm `git commit -s` works with the contributor's verified Git identity.

**Acceptance:** Local hooks provide fast feedback; CI remains the final authority.

### BLOCKER-01 — Repair worker tenant discovery without widening privileges

- [ ] Trace `ListTenantIDs`, worker startup schema verification and the worker role grants.
- [ ] Decide the minimal scheduler enumeration contract. Prefer enumerating active tenant IDs from `tenants` only if this is sufficient for lifecycle semantics.
- [ ] Keep event reads/claims tenant-scoped under forced RLS.
- [ ] Do not add `SELECT` on `tenant_memberships` to the worker role merely to make CI green.
- [ ] Add a PostgreSQL integration assertion proving the worker can enumerate only its approved catalogue and cannot read memberships or business records.
- [ ] Run the full Compose API + worker smoke test and verify readiness plus the exact expected database privileges.

**Acceptance:** Worker startup and readiness pass while the worker remains `NOSUPERUSER NOBYPASSRLS` and has no business-record or membership-table access.

### DEVX-03 — Documentation and quality-gate consistency

- [ ] Reconcile README, development workflow, migrations README and CI with the actual migration count and current auth/onboarding architecture.
- [ ] Document local API, web and optional worker startup separately.
- [ ] Ensure every documented command exists in the Makefile or scripts.
- [ ] Keep secret handling and local-only sample credentials explicit.

**Acceptance:** One canonical setup path; no contradictory migration numbers or stale architecture descriptions.

### SEC-01 — Staging acceptance

- [ ] Configure a real ZITADEL development/staging application in the external secret manager.
- [ ] Verify login, callback, logout, CSRF, session rotation and signing-key rotation.
- [ ] Verify tenant registration, organization switching and customer create/list.
- [ ] Verify tenant isolation, suspended membership/tenant denial and provisioner role boundaries.
- [ ] Capture redacted evidence; never paste credentials or tokens into the PR.

**Acceptance:** Real browser E2E and database security checks pass in a protected staging environment.

## Commit sequence

Keep each logical unit in its own commit:

1. `chore(devcontainer): add reproducible Go and web workspace`
2. `chore(git-hooks): add pre-commit and pre-push quality gates`
3. `fix(outbox): align tenant scheduler query with worker grants`
4. `docs(dev-flow): reconcile setup and verification instructions`

This sequence is a plan, not a claim that all four tasks are complete. Update this checklist only with observed evidence. Push normally to the feature branch; never force-push or merge while CI is red.
