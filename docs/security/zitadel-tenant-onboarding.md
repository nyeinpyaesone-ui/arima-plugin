# ZITADEL OIDC and tenant onboarding

## Identity provider decision

ARIMA uses **ZITADEL Cloud** as its managed OIDC provider. Use a dedicated project for each environment and a confidential server-side application for the API/BFF. The provider authenticates people; ARIMA PostgreSQL owns organizations, memberships, roles, permissions and tenant lifecycle.

Do not use a ZITADEL organization ID as the ARIMA tenant ID. Do not authorize a tenant based only on a browser-supplied tenant ID or an OIDC custom tenant claim. A person can belong to multiple ARIMA organizations.

## ZITADEL project setup

1. Create separate Development, Staging and Production projects/instances.
2. Create an OIDC application using Authorization Code + PKCE (S256). For the Go BFF, use a confidential web application and keep its client secret in the deployment secret manager.
3. Configure exact redirect URI: `https://<app-host>/auth/callback`; local development may use `http://localhost:5173/auth/callback` only in the development project.
4. Configure post-logout redirect URI to the exact application origin.
5. Request only `openid profile email`. Ensure email verification is enforced by ZITADEL before ARIMA accepts initial organization provisioning.
6. Configure the API audience/resource according to the ZITADEL project and verify the access token's issuer and audience against the values configured in ARIMA.
7. Never put a client secret in Vite variables, browser storage, source control, or a public repository.

## API configuration

Set these values in the API secret manager:

- `ARIMA_OIDC_ISSUER`: exact HTTPS issuer URL shown by ZITADEL discovery.
- `ARIMA_OIDC_AUDIENCE`: exact API audience configured in ZITADEL.
- `ARIMA_OIDC_CLIENT_ID`: web application client ID (public identifier, not a secret).
- `ARIMA_OIDC_CLIENT_SECRET`: confidential client secret.
- `ARIMA_OIDC_REDIRECT_URL`: exact callback URL.
- `ARIMA_PROVISIONING_DATABASE_URL`: dedicated restricted provisioning database identity; never reuse the migration superuser.
- `ARIMA_OIDC_CLIENT_ID`, `ARIMA_OIDC_CLIENT_SECRET`, `ARIMA_OIDC_REDIRECT_URL`: confidential web-app configuration.

The generic API verifier currently validates JWT signature, issuer, audience, expiry and not-before. A completed browser login should use Authorization Code + PKCE, state and nonce validation, server-side token exchange, and an HttpOnly, Secure, SameSite=Lax session cookie. Do not persist access or refresh tokens in localStorage. Callback, logout, session rotation, CSRF protection and cookie domain settings must be verified against the real deployment origin before production.

## Tenant security model

- The OIDC `sub` is the stable user identity.
- `X-ARIMA-Tenant` selects the current organization; it grants no access by itself.
- Every customer operation checks active membership and the required role permission inside the same tenant transaction.
- PostgreSQL forced RLS remains enabled. The transaction-local `app.tenant_id` is set by the API only after a verified principal is available.
- Tenant discovery is limited to memberships whose `subject` matches the verified caller. It must not expose another user's memberships.
- The API runtime role must not create tenants or memberships. Use a separate, narrowly scoped provisioning identity, with no superuser or BYPASSRLS attribute, for the atomic first-organization transaction.
- Initial owner provisioning must require a verified email identity and assign only the explicit owner permissions. Never accept role names or permission arrays from the browser.

## Migration and local role grants

Apply migration 0004 after migrations 0001–0003. Grant the API role SELECT on tenants and tenant_memberships. Grant the provisioning role only the required INSERT on tenants, tenant_roles, tenant_role_permissions, tenant_memberships and audit_events, plus sequence/UUID extension access if applicable. Because RLS is forced, provisioning must set `app.tenant_id` after inserting the tenant and before inserting tenant-scoped records. Verify these grants with the exact runtime identities in staging.

## Acceptance tests before launch

- Wrong issuer, audience, signature, expiry, nonce or state is rejected.
- A user with no verified email cannot create an organization.
- A user can create one organization and becomes its owner atomically.
- A retry with the same idempotency key cannot create a duplicate organization.
- Selecting a tenant where the user has no active membership returns 403 and reveals no data.
- A user with memberships in two organizations can switch between them; records never cross tenants.
- Suspended or closed tenants cannot be accessed.
- Runtime API credentials cannot insert or mutate tenant memberships.
- Cookies are HttpOnly, Secure in production, SameSite=Lax, rotated after login, and logout invalidates the server-side session.
- CSRF protection is tested for cookie-authenticated state-changing routes.

## Deployment boundary

ZITADEL instance creation, redirect URI registration, DNS, TLS, secrets and provider-side settings require an operator with access to the ZITADEL project. This repository change does not create those external resources or assert that production login is active.
