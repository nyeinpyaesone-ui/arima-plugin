# Engineering execution plan

This is the ordered work queue for making the current onboarding branch safe to develop and review. Execute each task as a separate, reviewable commit. Do not combine infrastructure cleanup with ERP feature work.

## Current branch baseline

- Branch: `feat/zitadel-tenant-onboarding`
- PR: #28 (draft; do not merge yet)
- Baseline commit: `3cc897a21748f845870c59aad07927ed3b7e711a`
- Web CI and container build passed at the baseline.
- Go CI failed during the local Compose smoke test with `permission denied for table tenant_memberships`.
- Root cause found in `migrations/0006_tenant_catalog_rls.up.sql`: the `tenants` SELECT policy includes an `EXISTS` subquery against `tenant_memberships`, alongside `OR current_user = 'arima_outbox'`. PostgreSQL still requires the querying role to have privileges on relations referenced by the policy expression; the boolean OR does not remove that privilege requirement.
- `ListTenantIDs` itself selects only `tenants.id`; `VerifyOutboxWorkerSchema` checks only `tenants`, `outbox_events` and lease metadata. The worker intentionally has no membership-table grant. The policy—not the scheduler SQL—is the likely privilege boundary defect.
- Do not grant the worker membership-table access. Replace the shared catalogue SELECT policy with role-scoped policies: API membership-aware visibility, worker-only catalogue ID enumeration, and narrowly scoped provisioner access. Consider column-level `SELECT(id)` for the worker, and add migration-order handling because PostgreSQL requires policy target roles to exist when the migration is applied.

## Execution queue

### DEVX-01 — Reproducible Dev Container

**Status:** Configuration committed; automated clean-container verification added; first successful run pending.

- [ ] Open the repository in the Dev Container / Codespace.
- [ ] Confirm Go 1.26.11, Node 22, Python 3.12 and Docker Compose.
- [ ] Confirm post-create completes from a clean container.
- [ ] Confirm Go modules and frontend dependencies install without modifying lockfiles.
- [ ] Start the API/web stack using the documented local environment.
- [ ] Record actual command output and environment details in the PR.

**Acceptance:** A clean Codespace can bootstrap without undocumented host dependencies. The Dev Container CI workflow must build the same configuration and pass all repository checks before this task is complete.

### DEVX-02 — Pre-commit and commit discipline

**Status:** Configuration committed; automated hook execution added to Dev Container CI; first successful run pending.

- [ ] Install pre-commit and both Git hook types.
- [ ] Verify formatting/whitespace/YAML/JSON/private-key hooks.
- [ ] Verify pre-push runs `make check` and `make web-check`.
- [ ] Verify a deliberately malformed fixture is rejected, then remove the fixture.
- [ ] Confirm `git commit -s` works with the contributor's verified Git identity.

**Acceptance:** Local hooks provide fast feedback; the Dev Container CI executes the hooks; existing integration CI remains the final authority.

### DEVX-04 — Execute checks inside the committed Dev Container

**Status:** Workflow committed; first GitHub Actions run pending.

- [ ] Build the exact repository Dev Container in GitHub Actions using `devcontainers/ci`.
- [ ] Execute toolchain checks and `go mod verify` inside the container.
- [ ] Execute `make check`, `make web-check` and `pre-commit run --all-files` inside the container.
- [ ] Validate both API and worker Compose configurations inside the container.
- [ ] Keep PostgreSQL integration and live Compose worker smoke coverage in the existing dedicated CI workflow; do not treat static Compose config validation as runtime proof.
- [ ] Fix any reproducibility failures in a separate focused commit and rerun the workflow.

**Acceptance:** The Dev Container build and its in-container checks pass on a clean GitHub Actions runner. This validates the committed environment definition; it does not replace real Codespace verification or database-backed integration CI.

### BLOCKER-01 — Repair worker tenant discovery without widening privileges

- [x] Trace `ListTenantIDs`, worker startup schema verification, migration 0006 and the worker role grants.
- [ ] Add a forward-only migration replacing the shared `tenants` SELECT policy with role-targeted policies for `arima_api`, `arima_outbox` and `arima_provisioner`.
- [ ] Ensure the worker policy exposes tenant IDs only; prefer column-level `SELECT(id)` and verify no membership/business table access.
- [ ] Define and document the role-bootstrap-before-migration requirement (or another safe deployment ordering) before targeting role names in RLS policies.
- [ ] Keep event reads/claims tenant-scoped under forced RLS.
- [ ] Add PostgreSQL regression coverage for worker scheduler enumeration, API membership visibility and provisioner tenant-scoped access.
- [ ] Run the full Compose API + worker smoke test and verify readiness plus exact effective privileges.

**Acceptance:** Worker startup/readiness pass with `NOSUPERUSER NOBYPASSRLS`, `SELECT(id)` only on `tenants`, no membership/business access, and API/provisioner tenant visibility unchanged.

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
3. `fix(rls): scope tenant catalogue policies by runtime role`
4. `ci(devcontainer): execute repository checks in canonical workspace`
5. `docs(dev-flow): reconcile setup and verification instructions`

This sequence is a plan, not a claim that all four tasks are complete. Update this checklist only with observed evidence. Push normally to the feature branch; never force-push or merge while CI is red.
