# ARIMA Platform

**Go-first ERP core and AI integration bridge.** The repository is an evolving engineering foundation, not a complete production ERP application.

## Current implemented scope

- Go HTTP API with ZITADEL OIDC Authorization Code + PKCE browser login, nonce/state validation, opaque server-side sessions, CSRF protection, logout revocation, graceful shutdown and readiness probes.
- PostgreSQL migrations for forced RLS across business records and tenant catalogue, hashed browser sessions, one-time OIDC state, signup idempotency, audit events, transactional outbox, worker leases, tenant roles, permissions and memberships.
- Self-service organization registration with verified-email gating, server-generated tenant IDs/slugs, atomic initial owner role/permissions/membership, audit and outbox events using a separate restricted provisioning identity.
- Subject-scoped organization discovery and tenant switching; a browser-supplied tenant selector is never treated as authorization.
- Authenticated React workspace with organization switcher, customer directory and customer create form.
- Tenant-scoped customer create/read/list API with permission checks inside tenant transactions; suspended tenants and inactive memberships are denied.
- Customer listing uses bounded keyset pagination, stable external-ID ordering and an opaque cursor; tenant and resource-type filtering remain enforced in SQL and PostgreSQL RLS.
- Customer creation atomically commits the customer record, audit event, idempotency result and outbox event.
- Standalone outbox worker with bounded tenant pagination, concurrent-safe leases, delivery timeout, authenticated HTTPS webhook publisher, retry and dead-letter handling.
- Multi-architecture container image builds for Linux AMD64 and ARM64; the image contains both API and worker binaries.

The system is not yet production-ready. ZITADEL project configuration and secrets, rate limiting, deployment-specific HTTPS/proxy/CSP configuration, production role provisioning, webhook receiver, worker monitoring, staging security tests and rollback still require environment-specific verification. Product modules such as inventory, sales, purchasing, accounting, payments, branches, reporting and approval workflows remain future implementation work.

## Quick start

Requirements: Go 1.26.11, Docker Engine and the Docker Compose plugin. PostgreSQL 15+ and the React static web container are started locally by Compose.

```sh
cp configs/arima.env.example .env
make dev-up
curl --fail --silent --show-error http://127.0.0.1:8080/health/live
curl --fail --silent --show-error http://127.0.0.1:8080/health/ready
# Open http://localhost:5173
```

Compose starts PostgreSQL, applies migrations 0001–0006 once using a migration ledger, provisions separate local-only API/worker/provisioner database roles, starts the Go API, and serves the React app through Nginx on port 5173. Nginx proxies `/auth/*` and `/api/*` to the API on the same origin, so the HttpOnly session and CSRF cookies work without exposing provider tokens to the browser. Configure the ZITADEL variables in ignored `.env` and register the exact `ARIMA_OIDC_REDIRECT_URL` callback (default `http://localhost:5173/auth/callback`) to enable browser sign-in. The database volume persists after `make dev-down`. Do not run `docker compose down -v` unless you intend to delete the local database.

For local Go checks, run `go mod download`, `go mod verify`, `make check`, and `go run ./cmd/erp-api`. Without configured browser OIDC credentials, the workspace loads but sign-in remains unavailable (the API fails closed). The API requires both runtime and restricted provisioning database identities when browser authentication is enabled. Run `make web-check` to type-check and build the frontend.


## API routes

| Method | Path | Authentication | Purpose |
| --- | --- | --- | --- |
| GET | /health/live | None | Process liveness |
| GET | /health/ready | None | API and PostgreSQL readiness |
| GET | /auth/login | None | Start OIDC Authorization Code + PKCE |
| GET | /auth/callback | OIDC state + callback code | Validate identity and establish server-side session |
| POST | /auth/logout | Session + CSRF | Revoke session and clear cookies |
| GET | /api/v1/session | Session cookie | Return authenticated identity |
| GET | /api/v1/tenants | Session cookie | List active organization memberships |
| POST | /api/v1/tenants | Session + CSRF + idempotency key | Create organization and initial owner |
| GET | /api/v1/customers?limit=&after= | Session + selected tenant | List tenant customers |
| POST | /api/v1/customers | Session + CSRF + selected tenant + idempotency key | Create customer |
| GET | /api/v1/customers/{externalID} | Session + selected tenant | Read tenant customer |

Customer create accepts JSON fields external_id, name, phone, email and notes. Request bodies are limited to 64 KiB. Unknown fields are rejected. Idempotency keys must be 8–200 characters. A repeated key with the same normalized request returns the stored response; reuse with a different request returns 409.

## Runtime configuration

API variables:

- ARIMA_ENV: set to production to enforce OIDC and verified PostgreSQL TLS.
- ARIMA_ADDR: default :8080.
- ARIMA_OIDC_ISSUER: exact HTTPS ZITADEL issuer URL.
- ARIMA_OIDC_CLIENT_ID, ARIMA_OIDC_CLIENT_SECRET and ARIMA_OIDC_REDIRECT_URL: confidential web application settings; never expose the client secret to Vite/browser variables.
- ARIMA_DATABASE_URL: API runtime PostgreSQL URL. Production requires sslmode=verify-full.
- ARIMA_PROVISIONING_DATABASE_URL: dedicated restricted tenant-provisioning PostgreSQL identity. Production requires sslmode=verify-full.
- ARIMA_OIDC_AUDIENCE: optional reserved audience for a separate bearer-token API integration; browser sessions validate ID tokens against the web client ID.
- ARIMA_READ_HEADER_TIMEOUT, ARIMA_READ_TIMEOUT, ARIMA_WRITE_TIMEOUT and ARIMA_IDLE_TIMEOUT: validated Go durations.

The browser flow uses provider discovery and JWKS through go-oidc, Authorization Code + PKCE S256, browser-bound state, nonce validation, a 12-hour opaque server-side session, HttpOnly session cookie and synchronizer CSRF token. Provider tokens are never returned to the browser. The verified OIDC subject is the user identity; ARIMA resolves organization membership from PostgreSQL. X-ARIMA-Tenant is only an organization selector and never an authorization grant. The application does not load dotenv files automatically.

## Database and tenant access

Apply the reviewed migrations in order:

1. migrations/0001_tenant_foundation.up.sql
2. migrations/0002_outbox_leases.up.sql
3. migrations/0003_tenant_authorization.up.sql
4. migrations/0004_tenant_onboarding.up.sql
5. migrations/0005_browser_auth_and_signup.up.sql
6. migrations/0006_tenant_catalog_rls.up.sql

The API never runs migrations at startup. Use a dedicated migration identity. API, worker and provisioner identities must be NOSUPERUSER and NOBYPASSRLS. The provisioner has only the DML required to create a tenant and its first owner; it is not the general API identity. The API role requires read-only access to tenant role/membership tables and only required business DML. The worker role requires SELECT on tenants and SELECT/UPDATE on outbox_events; it must not receive business-record or membership administration access.

Organization owner provisioning is transactional and uses the restricted provisioning identity. Additional role/member administration remains a trusted workflow in [tenant access provisioning](docs/runbooks/tenant-access-provisioning.md). Never accept role names or permissions from client-controlled token claims or request bodies.

## Outbox worker

The same container image includes `/erp-api` and `/outbox-worker`. Start the worker as a separate process by overriding the image **entrypoint** to `/outbox-worker` (not merely its command). The optional local Compose overlay is `compose.worker.yaml`. For local use, add a real HTTPS receiver URL and token to ignored `.env`, then run `make dev-worker`. Never run it with sample placeholder values. It exposes internal liveness/readiness endpoints on port 8081; readiness checks the worker database connection only, not webhook delivery.

Required worker environment:

- ARIMA_OUTBOX_DATABASE_URL: dedicated PostgreSQL worker identity; production requires sslmode=verify-full.
- ARIMA_OUTBOX_WEBHOOK_URL: HTTPS endpoint for the event receiver.
- ARIMA_OUTBOX_WEBHOOK_TOKEN: bearer token stored in the hosting provider's secret manager.

The webhook receiver must durably accept events and deduplicate using the event ID supplied in Idempotency-Key and X-ARIMA-Event-ID. Delivery is at-least-once, not exactly-once. 2xx means durable acceptance; 429/5xx are retried, other non-2xx responses are dead-lettered. Do not log tokens or full event payloads.

## CI and release boundary

PR CI runs workflow lint, module integrity/tidy checks, formatting, vet, vulnerability scanning, race-enabled PostgreSQL integration tests and a Linux binary build. Container validation builds both Linux AMD64 and ARM64 images without publishing on pull requests. GHCR publishing is limited to pushes on main. Staging deployment is manually dispatched from main and requires a protected staging environment and a reviewed provider adapter. No production deployment is configured by this baseline.

## Documentation

- [Authentication boundary](docs/security/authentication-boundary.md)
- [ZITADEL and tenant onboarding](docs/security/zitadel-tenant-onboarding.md)
- [Browser sessions and owner provisioning](docs/security/browser-auth-and-provisioning.md)
- [Development workflow](docs/development-workflow.md)
- [Database migrations](migrations/README.md)
- [Tenant access provisioning](docs/runbooks/tenant-access-provisioning.md)
- [Staging deployment](docs/runbooks/staging-deployment.md)
- [OpenAPI contract](api/openapi/openapi.yaml)

## Layout

- cmd/erp-api: API executable.
- cmd/outbox-worker: standalone event worker executable.
- internal/auth: bearer and OIDC authentication plus permission evaluation.
- internal/customer: transactional customer service.
- internal/outbox: worker scheduler and HTTPS webhook publisher.
- internal/store: PostgreSQL tenant repository, RLS-aware transactions and outbox lease operations.
- internal/transport/httpapi: HTTP routes and request validation.
- migrations: reviewed SQL migrations.
- .github/workflows: CI, container validation/publishing, release and guarded staging workflows.
