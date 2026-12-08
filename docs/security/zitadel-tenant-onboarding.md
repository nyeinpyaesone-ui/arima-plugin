# ZITADEL OIDC and tenant onboarding

## Identity provider decision

ARIMA uses **ZITADEL Cloud** as its managed OIDC provider. Use a separate project/instance for Development, Staging and Production. ZITADEL authenticates people; ARIMA PostgreSQL owns organizations, memberships, roles, permissions and tenant lifecycle.

Do not use a ZITADEL organization ID as the ARIMA tenant ID. Do not authorize a tenant based only on a browser-supplied tenant ID or an OIDC custom tenant claim. A person can belong to multiple ARIMA organizations.

## ZITADEL project setup

1. Create separate Development, Staging and Production projects/instances.
2. Create a confidential OIDC web application using Authorization Code + PKCE (S256).
3. Configure the exact callback URI: `https://<app-host>/auth/callback`. Local development may use `http://localhost:5173/auth/callback` only in the development project.
4. Request `openid profile email`; ensure ZITADEL issues an `email_verified` claim after verification.
5. Configure the application's client secret in the server secret manager.
6. Never put client secrets, database URLs or provider tokens in Vite variables, browser storage or source control.

## API configuration

Set these values in the API secret manager:

- `ARIMA_OIDC_ISSUER`: exact HTTPS issuer URL shown by ZITADEL discovery.
- `ARIMA_OIDC_CLIENT_ID`: confidential web application's client ID.
- `ARIMA_OIDC_CLIENT_SECRET`: confidential web application's secret.
- `ARIMA_OIDC_REDIRECT_URL`: exact callback URL registered in ZITADEL.
- `ARIMA_DATABASE_URL`: restricted API runtime database identity.
- `ARIMA_PROVISIONING_DATABASE_URL`: separate restricted tenant provisioning identity; never reuse the migration superuser.
- `ARIMA_OIDC_AUDIENCE`: optional reserved audience for a separate bearer-token API integration. Browser login validates the ID token against the web application's client ID; this setting is not required for browser sessions.

The browser flow performs Authorization Code + PKCE S256, browser-bound state validation, nonce validation, ID-token signature/issuer/audience/expiry validation and server-side token exchange. It creates a 12-hour opaque session; only the SHA-256 session-token hash is stored in PostgreSQL. Provider access/refresh tokens are discarded and never returned to JavaScript. Session cookies are HttpOnly, SameSite=Lax and Secure outside development. A separate readable CSRF cookie is checked against the session's stored hash on every state-changing browser request.

Local logout revokes the ARIMA session and clears its cookies. It does not terminate the user's ZITADEL single-sign-on session; the user may be silently authenticated again by the identity provider.

## Tenant security model

- The OIDC `sub` is the stable user identity.
- `X-ARIMA-Tenant` selects the current organization; it grants no access by itself.
- Every customer operation checks active membership, active tenant lifecycle state and the required role permission inside the same tenant transaction.
- PostgreSQL forced RLS protects business tables, memberships and the tenant catalogue.
- Tenant discovery is limited to memberships whose `subject` matches the verified caller.
- The API runtime role cannot create tenants or memberships. A separate provisioner identity, with no superuser or BYPASSRLS attribute, creates the tenant and its initial owner.
- Initial owner provisioning requires a verified email and assigns a server-defined permission set. Role names and permissions are never accepted from the browser.

## Migration and local role grants

Apply migrations `0001` through `0006` in order. The local grant script provisions separate API, worker and provisioner identities. In production, provision equivalent identities through the cloud database's secret/role-management process:

- API: customer business DML, session/login-state storage and read-only tenant membership/catalogue access.
- Worker: tenant ID enumeration and outbox lease/publish updates only.
- Provisioner: tenant/signup, owner role/permission/membership, audit and outbox inserts only.

The provisioner sets transaction-local `app.tenant_id` before tenant-scoped inserts. Neither runtime identity may be superuser or BYPASSRLS. Verify exact grants and RLS behavior under the deployed identities in staging.

## Acceptance tests before launch

- Wrong issuer, audience, signature, expiry, nonce, state or PKCE verifier is rejected.
- OIDC state is bound to the initiating browser and consumed once.
- A user without a verified email cannot create an organization.
- Organization, owner role, permissions, membership, audit, outbox and signup idempotency commit atomically.
- Same-key/same-payload retries return the original organization; same-key/different-payload retries conflict.
- Selecting a tenant without active membership returns 403 and reveals no customer data.
- Users with memberships in multiple organizations can switch; customer records never cross tenants.
- Suspended/closed tenants and suspended/revoked memberships cannot perform business operations.
- Session cookies are HttpOnly, Secure in production and SameSite=Lax; logout revokes the server-side session.
- CSRF protection is tested for cookie-authenticated mutations.
- Runtime roles cannot bypass RLS or perform tenant provisioning outside their assigned grants.

## Deployment boundary

ZITADEL project creation, redirect URI registration, domain, TLS, secret provisioning, ingress rate limits and provider-side policies require an operator with access to the ZITADEL project and hosting platform. No live ZITADEL credentials or external resources are created by this repository change.
