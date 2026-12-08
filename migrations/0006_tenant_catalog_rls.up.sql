-- Enforce tenant visibility on the tenants catalogue itself.
ALTER TABLE tenants ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenants FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_catalog_access ON tenants
    FOR SELECT
    USING (
        (id::text = current_setting('app.tenant_id', true) AND status = 'active')
        OR current_user = 'arima_outbox'
        OR (
            status = 'active'
            AND EXISTS (
                SELECT 1 FROM tenant_memberships membership
                WHERE membership.tenant_id = tenants.id
                  AND membership.subject = current_setting('app.subject', true)
                  AND membership.status = 'active'
            )
        )
    );
CREATE POLICY tenant_catalog_provision ON tenants
    FOR INSERT
    WITH CHECK (id::text = current_setting('app.tenant_id', true));
CREATE POLICY tenant_catalog_update ON tenants
    FOR UPDATE
    USING (id::text = current_setting('app.tenant_id', true))
    WITH CHECK (id::text = current_setting('app.tenant_id', true));
