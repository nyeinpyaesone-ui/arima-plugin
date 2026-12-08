# Browser authentication and tenant provisioning

## Runtime flow

- Browser visits `GET /auth/login`; API creates single-use state, nonce and PKCE verifier in PostgreSQL and sets a browser-bound HttpOnly state cookie.
- ZITADEL redirects to `GET /auth/callback`; API validates the state cookie, consumes state once, exchanges the code server-side, validates the ID token signature/issuer/audience/expiry/nonce and creates an opaque server-side session.
- Browser receives an HttpOnly session cookie and a separate readable CSRF cookie. OIDC access/refresh tokens are never returned to JavaScript or persisted in localStorage.
- `GET /api/v1/session` returns the verified identity.
- `GET /api/v1/tenants` returns active organization memberships for that identity.
- Mutating browser requests require `X-CSRF-Token` to match the readable CSRF cookie and the hash stored with the server-side session.
- `POST /auth/logout` requires CSRF, revokes the server-side session and clears both cookies. It does not end the ZITADEL SSO session.

Sessions have a 12-hour absolute lifetime. Only the hash of the random session token is stored in PostgreSQL. The current implementation does not persist refresh tokens or implement silent session renewal.

## Organization provisioning

- Registration requires an authenticated session with a verified email claim.
- API generates tenant UUID and unique slug server-side; browser cannot choose tenant ID, owner role or permissions.
- A dedicated provisioning DB identity creates the tenant, owner role, role permissions, active owner membership, audit event, transactional outbox event and signup idempotency record in one transaction.
- The API runtime DB identity is not granted tenant/role/membership INSERT privileges.
- Tenant selection is a selector only; each customer request checks active membership, tenant lifecycle state and permission under forced RLS.

## Required secrets

Configure `ARIMA_OIDC_ISSUER`, `ARIMA_OIDC_CLIENT_ID`, `ARIMA_OIDC_CLIENT_SECRET`, `ARIMA_OIDC_REDIRECT_URL`, `ARIMA_DATABASE_URL` and `ARIMA_PROVISIONING_DATABASE_URL` in the server secret manager. Never expose client secrets, database URLs or provider tokens as `VITE_*` variables.

## Production checklist

- ZITADEL app is confidential, Authorization Code + PKCE S256, with exact callback URL.
- HTTPS at the edge; Secure cookies enabled; trusted reverse proxy and same-origin `/auth/*` and `/api/*` routing configured.
- Use separate runtime and provisioning DB credentials. Neither is superuser or BYPASSRLS.
- Apply all migrations before deployment; verify grants with each runtime identity.
- Add ingress rate limiting for login, callback and signup; configure email verification and provider MFA policy.
- Configure exact allowed frontend origin and CSP at deployment.
- Exercise wrong issuer/audience/nonce/state/PKCE, expired/consumed login state, CSRF, logout revocation, verified-email gate, signup idempotency, tenant membership and RLS isolation in staging.
