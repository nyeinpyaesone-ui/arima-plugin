-- Restrict signup idempotency records to the verified identity in the current transaction.
ALTER TABLE tenant_signup_requests ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_signup_requests FORCE ROW LEVEL SECURITY;

CREATE POLICY signup_subject_access ON tenant_signup_requests
    USING (subject = current_setting('app.subject', true))
    WITH CHECK (subject = current_setting('app.subject', true));

COMMENT ON TABLE tenant_signup_requests IS
    'Forced-RLS idempotency ledger scoped to the verified OIDC subject set transaction-locally by the API.';
