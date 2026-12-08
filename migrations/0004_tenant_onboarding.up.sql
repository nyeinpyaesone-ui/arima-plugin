-- Tenant onboarding metadata and self-service tenant discovery.
-- Membership remains the authorization source; the selected tenant header is only a selector.
ALTER TABLE tenants
    ADD COLUMN display_name text NOT NULL DEFAULT 'Organization'
        CHECK (length(trim(display_name)) BETWEEN 1 AND 160),
    ADD COLUMN created_by_subject text,
    ADD COLUMN status text NOT NULL DEFAULT 'active'
        CHECK (status IN ('active', 'suspended', 'closed'));

CREATE INDEX tenants_status_created_idx ON tenants (status, created_at DESC);

-- Permit an authenticated subject to discover only its own memberships.
-- The application sets app.subject transaction-locally after OIDC verification.
CREATE POLICY membership_self_discovery
    ON tenant_memberships
    FOR SELECT
    USING (subject = current_setting('app.subject', true));

COMMENT ON COLUMN tenants.created_by_subject IS
    'Immutable OIDC subject that initiated initial organization provisioning.';
COMMENT ON COLUMN tenants.status IS
    'Tenant lifecycle state; suspended and closed tenants must not be served.';
