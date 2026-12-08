package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/nyeinpyaesone-ui/arima/internal/auth"
	"github.com/nyeinpyaesone-ui/arima/internal/tenant"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestPostgresTenantIsolationAndAtomicControls(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("ARIMA_TEST_DATABASE_URL"))
	runtimeDSN := strings.TrimSpace(os.Getenv("ARIMA_TEST_RUNTIME_DATABASE_URL"))
	provisionerDSN := strings.TrimSpace(os.Getenv("ARIMA_TEST_PROVISIONER_DATABASE_URL"))
	if dsn == "" || runtimeDSN == "" || provisionerDSN == "" {
		t.Skip("ARIMA_TEST_DATABASE_URL, ARIMA_TEST_RUNTIME_DATABASE_URL and ARIMA_TEST_PROVISIONER_DATABASE_URL are required")
	}
	if !strings.Contains(dsn, "/arima_test") || !strings.Contains(runtimeDSN, "/arima_test") || !strings.Contains(provisionerDSN, "/arima_test") {
		t.Fatal("refusing to run migration integration test unless both database names include arima_test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	for _, migrationName := range []string{"0001_tenant_foundation.up.sql", "0002_outbox_leases.up.sql", "0003_tenant_authorization.up.sql", "0004_tenant_onboarding.up.sql", "0005_browser_auth_and_signup.up.sql", "0006_tenant_catalog_rls.up.sql", "0007_signup_idempotency_rls.up.sql"} {
		migration, err := os.ReadFile("../../migrations/" + migrationName)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, string(migration)); err != nil {
			t.Fatalf("apply %s to isolated test database: %v", migrationName, err)
		}
	}
	// Seed tenant membership and permission fixtures through the migration identity.
	_, err = db.ExecContext(ctx, `
INSERT INTO tenants (id, slug) VALUES
 ('11111111-1111-4111-8111-111111111111', 'integration-tenant-a'),
 ('22222222-2222-4222-8222-222222222222', 'integration-tenant-b')
ON CONFLICT (id) DO NOTHING;
INSERT INTO tenant_roles (tenant_id, role_key, display_name)
VALUES
 ('11111111-1111-4111-8111-111111111111', 'operator', 'Operator'),
 ('22222222-2222-4222-8222-222222222222', 'operator', 'Operator')
ON CONFLICT DO NOTHING;
INSERT INTO tenant_role_permissions (tenant_id, role_key, permission)
VALUES ('11111111-1111-4111-8111-111111111111', 'operator', 'customer.read')
ON CONFLICT DO NOTHING;
INSERT INTO tenant_memberships (tenant_id, subject, role_key, status)
VALUES
 ('11111111-1111-4111-8111-111111111111', 'user-a', 'operator', 'active'),
 ('22222222-2222-4222-8222-222222222222', 'user-a', 'operator', 'suspended')
ON CONFLICT (tenant_id, subject) DO UPDATE SET status = EXCLUDED.status;`)
	if err != nil {
		t.Fatalf("seed tenant authorization fixtures: %v", err)
	}
	if err := VerifySchema(ctx, db); err != nil {
		t.Fatalf("verify migrated schema and forced tenant RLS: %v", err)
	}
	_, err = db.ExecContext(ctx, `
DO $$
BEGIN
	IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'arima_runtime') THEN
		CREATE ROLE arima_runtime LOGIN PASSWORD 'arima_test_password' NOSUPERUSER NOBYPASSRLS;
	END IF;
END $$;
GRANT CONNECT ON DATABASE arima_test TO arima_runtime;
GRANT USAGE ON SCHEMA public TO arima_runtime;
GRANT SELECT, INSERT, UPDATE ON tenant_records, audit_events, idempotency_keys, outbox_events TO arima_runtime;
GRANT SELECT, INSERT ON tenants TO arima_runtime;
GRANT SELECT, INSERT, UPDATE ON tenant_signup_requests TO arima_runtime;
GRANT SELECT, INSERT ON tenant_roles, tenant_role_permissions, tenant_memberships TO arima_runtime;
DO $
BEGIN
	IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'arima_provisioner_test') THEN
		CREATE ROLE arima_provisioner_test LOGIN PASSWORD 'arima_provisioner_test_password' NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOBYPASSRLS;
	END IF;
END $;
GRANT CONNECT ON DATABASE arima_test TO arima_provisioner_test;
GRANT USAGE ON SCHEMA public TO arima_provisioner_test;
GRANT SELECT, INSERT ON tenants TO arima_provisioner_test;
GRANT SELECT, INSERT, UPDATE ON tenant_signup_requests TO arima_provisioner_test;
GRANT SELECT, INSERT ON tenant_roles, tenant_role_permissions, tenant_memberships TO arima_provisioner_test;
GRANT INSERT ON audit_events, outbox_events TO arima_provisioner_test;
`)
	if err != nil {
		t.Fatalf("create restricted runtime test role: %v", err)
	}
	runtimeDB, err := sql.Open("pgx", runtimeDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer runtimeDB.Close()
	if err := runtimeDB.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	provisionerDB, err := sql.Open("pgx", provisionerDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer provisionerDB.Close()
	if err := provisionerDB.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	if err := VerifyProvisionerRole(ctx, provisionerDB); err != nil {
		t.Fatalf("verify restricted provisioning identity: %v", err)
	}

	// Exercise verified organization signup, owner provisioning, subject-scoped
	// idempotency replay and transactional permission grants under forced RLS.
	onboarding, err := tenant.NewService(runtimeDB, provisionerDB)
	if err != nil {
		t.Fatal(err)
	}
	owner := auth.Principal{Subject: "owner-onboarding-integration", Email: "owner@example.test", EmailVerified: true}
	createdOrganization, err := onboarding.Create(ctx, owner, "signup-integration-key-0001", "ARIMA Owner Integration", "signup-correlation-1")
	if err != nil {
		t.Fatalf("create organization and initial owner: %v", err)
	}
	if createdOrganization.Role != "owner" || createdOrganization.Status != "active" {
		t.Fatalf("unexpected initial owner organization: %#v", createdOrganization)
	}
	replayedOrganization, err := onboarding.Create(ctx, owner, "signup-integration-key-0001", "ARIMA Owner Integration", "signup-correlation-2")
	if err != nil {
		t.Fatalf("replay organization signup: %v", err)
	}
	if replayedOrganization.ID != createdOrganization.ID {
		t.Fatalf("signup replay tenant = %s, want %s", replayedOrganization.ID, createdOrganization.ID)
	}
	if _, err := onboarding.Create(ctx, owner, "signup-integration-key-0001", "Different Organization", "signup-correlation-3"); !errors.Is(err, tenant.ErrIdempotencyConflict) {
		t.Fatalf("signup key reuse with different details = %v, want idempotency conflict", err)
	}
	ownerOrganizations, err := onboarding.List(ctx, owner)
	if err != nil {
		t.Fatalf("list owner organizations: %v", err)
	}
	foundOwnerOrganization := false
	for _, organization := range ownerOrganizations {
		if organization.ID == createdOrganization.ID && organization.Role == "owner" {
			foundOwnerOrganization = true
		}
	}
	if !foundOwnerOrganization {
		t.Fatalf("new owner organization not discoverable: %#v", ownerOrganizations)
	}
	onboardingRepository, err := NewPostgres(runtimeDB)
	if err != nil {
		t.Fatal(err)
	}
	if err := onboardingRepository.WithinTenant(ctx, createdOrganization.ID, func(tx *TenantTx) error {
		return tx.RequirePermission(ctx, owner.Subject, "customer.write")
	}); err != nil {
		t.Fatalf("initial owner must receive customer.write: %v", err)
	}
	if err := onboardingRepository.WithinTenant(ctx, createdOrganization.ID, func(tx *TenantTx) error {
		return tx.RequirePermission(ctx, "unrelated-subject", "customer.write")
	}); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("unrelated subject must not receive owner permission: %v", err)
	}

	// Subject-scoped organization discovery must return only active memberships.
	discoveryTx, err := runtimeDB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := discoveryTx.ExecContext(ctx, "SELECT set_config('app.subject', $1, true)", "user-a"); err != nil {
		t.Fatal(err)
	}
	discoveryRows, err := discoveryTx.QueryContext(ctx, `
SELECT t.id::text
FROM tenant_memberships m JOIN tenants t ON t.id = m.tenant_id
WHERE m.subject = $1 AND m.status = 'active' AND t.status = 'active'
ORDER BY t.id`, "user-a")
	if err != nil {
		t.Fatal(err)
	}
	discovered := make([]string, 0)
	for discoveryRows.Next() {
		var id string
		if err := discoveryRows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		discovered = append(discovered, id)
	}
	if err := discoveryRows.Close(); err != nil {
		t.Fatal(err)
	}
	if err := discoveryTx.Commit(); err != nil {
		t.Fatal(err)
	}
	if len(discovered) != 1 || discovered[0] != "11111111-1111-4111-8111-111111111111" {
		t.Fatalf("subject discovery leaked inactive/foreign organizations: %v", discovered)
	}

	// Signup idempotency rows are visible only to the transaction-local verified subject.
	signupTx, err := runtimeDB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := signupTx.ExecContext(ctx, "SELECT set_config('app.subject', $1, true)", "user-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := signupTx.ExecContext(ctx, "INSERT INTO tenant_signup_requests (subject, idempotency_key, request_hash) VALUES ($1, $2, $3)", "user-a", "rls-check-key-0001", make([]byte, 32)); err != nil {
		t.Fatalf("insert signup idempotency row under matching subject: %v", err)
	}
	var ownSignupRows int
	if err := signupTx.QueryRowContext(ctx, "SELECT count(*) FROM tenant_signup_requests").Scan(&ownSignupRows); err != nil {
		t.Fatal(err)
	}
	if ownSignupRows != 1 {
		t.Fatalf("matching subject sees %d signup rows, want 1", ownSignupRows)
	}
	if err := signupTx.Commit(); err != nil {
		t.Fatal(err)
	}
	otherSubjectTx, err := runtimeDB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := otherSubjectTx.ExecContext(ctx, "SELECT set_config('app.subject', $1, true)", "user-b"); err != nil {
		t.Fatal(err)
	}
	var foreignSignupRows int
	if err := otherSubjectTx.QueryRowContext(ctx, "SELECT count(*) FROM tenant_signup_requests").Scan(&foreignSignupRows); err != nil {
		t.Fatal(err)
	}
	if foreignSignupRows != 0 {
		t.Fatalf("different subject sees %d signup rows, want 0", foreignSignupRows)
	}
	if err := otherSubjectTx.Commit(); err != nil {
		t.Fatal(err)
	}

	const tenantA = "11111111-1111-4111-8111-111111111111"
	const tenantB = "22222222-2222-4222-8222-222222222222"

	for _, tenant := range []struct{ id, slug string }{{tenantA, "integration-tenant-a"}, {tenantB, "integration-tenant-b"}} {
		if _, err := db.ExecContext(ctx, "INSERT INTO tenants (id, slug) VALUES ($1::uuid, $2) ON CONFLICT (id) DO NOTHING", tenant.id, tenant.slug); err != nil {
			t.Fatal(err)
		}
	}

	schedulerRepo, err := NewPostgres(db)
	if err != nil {
		t.Fatal(err)
	}
	firstPage, err := schedulerRepo.ListTenantIDs(ctx, "", 1)
	if err != nil || len(firstPage) != 1 {
		t.Fatalf("first scheduler tenant page = %v, err=%v", firstPage, err)
	}
	secondPage, err := schedulerRepo.ListTenantIDs(ctx, firstPage[0], 1)
	if err != nil || len(secondPage) != 1 || secondPage[0] == firstPage[0] {
		t.Fatalf("second scheduler tenant page = %v, err=%v", secondPage, err)
	}
	if _, err := schedulerRepo.ListTenantIDs(ctx, "", 0); err == nil {
		t.Fatal("invalid scheduler page size must be rejected")
	}
	repo, err := NewPostgres(runtimeDB)
	if err != nil {
		t.Fatal(err)
	}

	authorizer, err := auth.NewPostgresAuthorizer(runtimeDB)
	if err != nil {
		t.Fatal(err)
	}
	if err := authorizer.Authorize(ctx, auth.Principal{Subject: "user-a", TenantID: tenantA}, "customer.read"); err != nil {
		t.Fatalf("active tenant membership should grant permission: %v", err)
	}

	if err := authorizer.Authorize(ctx, auth.Principal{Subject: "user-a", TenantID: tenantB}, "customer.read"); !errors.Is(err, auth.ErrPermissionDenied) {
		t.Fatalf("suspended membership must be denied: %v", err)
	}

	// An active membership must still be denied when the organization itself is suspended.
	_, err = db.ExecContext(ctx, `
INSERT INTO tenant_role_permissions (tenant_id, role_key, permission)
VALUES ($1::uuid, 'operator', 'customer.read') ON CONFLICT DO NOTHING;
UPDATE tenant_memberships SET status = 'active' WHERE tenant_id = $1::uuid AND subject = 'user-a';
UPDATE tenants SET status = 'suspended' WHERE id = $1::uuid;`, tenantB)
	if err != nil {
		t.Fatalf("suspend organization fixture: %v", err)
	}
	if err := authorizer.Authorize(ctx, auth.Principal{Subject: "user-a", TenantID: tenantB}, "customer.read"); !errors.Is(err, auth.ErrPermissionDenied) {
		t.Fatalf("suspended organization must be denied despite active membership: %v", err)
	}
	if err := authorizer.Authorize(ctx, auth.Principal{Subject: "unknown-user", TenantID: tenantA}, "customer.read"); !errors.Is(err, auth.ErrPermissionDenied) {
		t.Fatalf("unknown tenant member must be denied: %v", err)
	}
	if err := authorizer.Authorize(ctx, auth.Principal{Subject: "user-a", TenantID: tenantA}, "customer.write"); !errors.Is(err, auth.ErrPermissionDenied) {
		t.Fatalf("ungranted permission must be denied: %v", err)
	}

	if err := repo.WithinTenant(ctx, tenantA, func(tx *TenantTx) error {
		if err := tx.RequirePermission(ctx, "user-a", "customer.read"); err != nil {
			return err
		}
		if err := tx.RequirePermission(ctx, "user-a", "customer.write"); !errors.Is(err, ErrPermissionDenied) {
			t.Fatalf("ungranted permission in mutation transaction must be denied: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatalf("transactional permission check: %v", err)
	}
	if err := repo.WithinTenant(ctx, tenantB, func(tx *TenantTx) error {
		if err := tx.RequirePermission(ctx, "user-a", "customer.read"); !errors.Is(err, ErrPermissionDenied) {
			t.Fatalf("suspended membership must be denied inside transaction: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatalf("tenant B permission check: %v", err)
	}
	if err := repo.WithinTenant(ctx, "not-a-uuid", func(*TenantTx) error { return nil }); !errors.Is(err, ErrInvalidTenant) {
		t.Fatalf("invalid tenant ID should be rejected before opening a transaction, got %v", err)
	}

	var recordID string
	var outboxID string
	var deadLetterID string
	var leaseRecoveryID string
	err = repo.WithinTenant(ctx, tenantA, func(tx *TenantTx) error {
		record, err := tx.UpsertRecord(ctx, "customer", "customer-1", 0, json.RawMessage(`{"name":"Tenant A"}`))
		if err != nil {
			return err
		}
		recordID = record.ID
		if record.Version != 1 || record.TenantID != tenantA {
			t.Fatalf("unexpected created record: %#v", record)
		}
		if _, err := tx.UpsertRecord(ctx, "customer", "customer-1", 0, json.RawMessage(`{"name":"overwrite"}`)); !errors.Is(err, ErrVersionConflict) {
			t.Fatalf("create with duplicate external ID should conflict, got %v", err)
		}
		updated, err := tx.UpsertRecord(ctx, "customer", "customer-1", 1, json.RawMessage(`{"name":"Updated"}`))
		if err != nil {
			return err
		}
		if updated.Version != 2 {
			t.Fatalf("version = %d, want 2", updated.Version)
		}
		if err := tx.AppendAudit(ctx, "user-1", "customer.updated", "customer", recordID, "succeeded", "correlation-1", json.RawMessage(`{"test":true}`)); err != nil {
			return err
		}
		outboxID, err = tx.EnqueueOutbox(ctx, "customer", recordID, "customer.updated", json.RawMessage(`{"record_id":"`+recordID+`"}`))
		if err != nil {
			return err
		}
		deadLetterID, err = tx.EnqueueOutbox(ctx, "customer", recordID, "customer.notification", json.RawMessage(`{"record_id":"`+recordID+`"}`))
		if err != nil {
			return err
		}
		leaseRecoveryID, err = tx.EnqueueOutbox(ctx, "customer", recordID, "customer.lease_recovery", json.RawMessage(`{"record_id":"`+recordID+`"}`))
		if err != nil {
			return err
		}
		if _, err := tx.tx.ExecContext(ctx, "UPDATE outbox_events SET available_at = now() - interval '1 second' WHERE tenant_id = $1::uuid AND id = $2::uuid", tenantA, outboxID); err != nil {
			return err
		}
		if _, err := tx.tx.ExecContext(ctx, "UPDATE outbox_events SET available_at = now() + interval '1 hour' WHERE tenant_id = $1::uuid AND id = $2::uuid", tenantA, deadLetterID); err != nil {
			return err
		}
		if _, err := tx.tx.ExecContext(ctx, "UPDATE outbox_events SET available_at = now() + interval '1 hour' WHERE tenant_id = $1::uuid AND id = $2::uuid", tenantA, leaseRecoveryID); err != nil {
			return err
		}
		result, err := tx.BeginIdempotency(ctx, "request-key-0001", []byte(`{"action":"update","id":"customer-1"}`), time.Hour)
		if err != nil {
			return err
		}
		if !result.Created {
			t.Fatal("first idempotency reservation should be new")
		}
		return tx.CompleteIdempotency(ctx, "request-key-0001", 200, json.RawMessage(`{"accepted":true}`))
	})
	if err != nil {
		t.Fatal(err)
	}

	err = repo.WithinTenant(ctx, tenantA, func(tx *TenantTx) error {
		event, err := tx.ClaimOutbox(ctx, "integration-worker", time.Minute)
		if err != nil {
			return err
		}
		if event.ID != outboxID || event.Attempts != 1 || event.TenantID != tenantA {
			t.Fatalf("unexpected claimed outbox event: %#v", event)
		}
		return tx.MarkOutboxPublished(ctx, event.ID, "integration-worker")
	})
	if err != nil {
		t.Fatalf("claim and acknowledge outbox event: %v", err)
	}
	err = repo.WithinTenant(ctx, tenantA, func(tx *TenantTx) error {
		if _, err := tx.tx.ExecContext(ctx, "UPDATE outbox_events SET available_at = now() WHERE tenant_id = $1::uuid AND id = $2::uuid", tenantA, deadLetterID); err != nil {
			return err
		}
		event, err := tx.ClaimOutbox(ctx, "integration-worker-2", time.Minute)
		if err != nil {
			return err
		}
		if event.ID != deadLetterID {
			t.Fatalf("claimed event ID = %q, want %q", event.ID, deadLetterID)
		}
		dead, err := tx.FailOutbox(ctx, event.ID, "integration-worker-2", "provider_unavailable", 1)
		if err != nil {
			return err
		}
		if !dead {
			t.Fatal("event at max attempts should enter dead_letter")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Make the recovery event available only after the dead-letter fixture is settled.
	err = repo.WithinTenant(ctx, tenantA, func(tx *TenantTx) error {
		_, err := tx.tx.ExecContext(ctx, "UPDATE outbox_events SET available_at = now() - interval '1 second' WHERE tenant_id = $1::uuid AND id = $2::uuid", tenantA, leaseRecoveryID)
		return err
	})
	if err != nil {
		t.Fatalf("make lease recovery event available: %v", err)
	}

	// An expired lease is reclaimable, and a stale owner cannot acknowledge it.
	err = repo.WithinTenant(ctx, tenantA, func(tx *TenantTx) error {
		event, err := tx.ClaimOutbox(ctx, "lease-owner-old", time.Minute)
		if err != nil {
			return err
		}
		if event.ID != leaseRecoveryID || event.Attempts != 1 {
			t.Fatalf("unexpected first lease claim: %#v", event)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("claim initial lease: %v", err)
	}
	err = repo.WithinTenant(ctx, tenantA, func(tx *TenantTx) error {
		_, err := tx.tx.ExecContext(ctx, "UPDATE outbox_events SET available_at = now() - interval '1 second', lease_until = now() - interval '1 second' WHERE tenant_id = $1::uuid AND id = $2::uuid", tenantA, leaseRecoveryID)
		return err
	})
	if err != nil {
		t.Fatalf("expire outbox lease: %v", err)
	}
	err = repo.WithinTenant(ctx, tenantA, func(tx *TenantTx) error {
		event, err := tx.ClaimOutbox(ctx, "lease-owner-new", time.Minute)
		if err != nil {
			return err
		}
		if event.ID != leaseRecoveryID || event.Attempts != 2 {
			t.Fatalf("expired lease was not reclaimed: %#v", event)
		}
		if err := tx.MarkOutboxPublished(ctx, event.ID, "lease-owner-old"); err == nil {
			t.Fatal("stale lease owner must not acknowledge reclaimed event")
		}
		return tx.MarkOutboxPublished(ctx, event.ID, "lease-owner-new")
	})
	if err != nil {
		t.Fatalf("reclaim and acknowledge expired lease: %v", err)
	}

	err = repo.WithinTenant(ctx, tenantA, func(tx *TenantTx) error {
		if _, err := tx.ClaimOutbox(ctx, "integration-worker-3", time.Minute); !errors.Is(err, ErrNoOutboxEvent) {
			t.Fatalf("published/dead-letter events must not be claimed again, got %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	err = repo.WithinTenant(ctx, tenantB, func(tx *TenantTx) error {
		if _, err := tx.GetRecord(ctx, "customer", "customer-1"); !errors.Is(err, ErrRecordNotFound) {
			t.Fatalf("tenant B must not read tenant A record; got %v", err)
		}
		var count int
		if err := tx.tx.QueryRowContext(ctx, "SELECT count(*) FROM audit_events").Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			t.Fatalf("tenant B sees %d tenant A audit rows", count)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	err = repo.WithinTenant(ctx, tenantA, func(tx *TenantTx) error {
		result, err := tx.BeginIdempotency(ctx, "request-key-0001", []byte(`{"action":"update","id":"customer-1"}`), time.Hour)
		if err != nil {
			return err
		}
		var replayBody struct {
			Accepted bool `json:"accepted"`
		}
		if err := json.Unmarshal(result.ResponseBody, &replayBody); err != nil {
			return fmt.Errorf("decode replay response: %w", err)
		}
		if !result.Completed || result.ResponseStatus != 200 || !replayBody.Accepted {
			t.Fatalf("unexpected idempotent replay result: %#v", result)
		}
		_, err = tx.BeginIdempotency(ctx, "request-key-0001", []byte(`{"action":"delete","id":"customer-1"}`), time.Hour)
		if !errors.Is(err, ErrIdempotencyConflict) {
			t.Fatalf("different request payload must conflict, got %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
