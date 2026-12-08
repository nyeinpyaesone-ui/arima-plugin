-- Server-side OIDC state and opaque browser sessions. Tokens never reach browser storage.
CREATE TABLE auth_login_states (
    state_hash bytea PRIMARY KEY CHECK (octet_length(state_hash) = 32),
    nonce text NOT NULL CHECK (length(nonce) BETWEEN 32 AND 128),
    code_verifier text NOT NULL CHECK (length(code_verifier) BETWEEN 43 AND 128),
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX auth_login_states_expiry_idx ON auth_login_states (expires_at);

CREATE TABLE auth_sessions (
    session_hash bytea PRIMARY KEY CHECK (octet_length(session_hash) = 32),
    subject text NOT NULL CHECK (length(trim(subject)) BETWEEN 1 AND 255),
    email text NOT NULL DEFAULT '',
    email_verified boolean NOT NULL DEFAULT false,
    display_name text NOT NULL DEFAULT '',
    csrf_hash bytea NOT NULL CHECK (octet_length(csrf_hash) = 32),
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX auth_sessions_subject_idx ON auth_sessions (subject, expires_at DESC);
CREATE INDEX auth_sessions_expiry_idx ON auth_sessions (expires_at);

-- Signup idempotency is scoped to the verified identity and unique request key.
CREATE TABLE tenant_signup_requests (
    subject text NOT NULL CHECK (length(trim(subject)) BETWEEN 1 AND 255),
    idempotency_key text NOT NULL CHECK (length(idempotency_key) BETWEEN 8 AND 200),
    request_hash bytea NOT NULL CHECK (octet_length(request_hash) = 32),
    tenant_id uuid REFERENCES tenants(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (subject, idempotency_key)
);
CREATE INDEX tenant_signup_requests_tenant_idx ON tenant_signup_requests (tenant_id);

COMMENT ON TABLE auth_sessions IS
    'Opaque server-side browser sessions. Only SHA-256 token hashes are persisted.';
COMMENT ON TABLE auth_login_states IS
    'Short-lived OIDC state, nonce and PKCE verifier records; consumed once on callback.';
COMMENT ON TABLE tenant_signup_requests IS
    'Idempotency ledger for verified-subject organization provisioning.';
