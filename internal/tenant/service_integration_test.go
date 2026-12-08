package tenant

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/nyeinpyaesone-ui/arima/internal/auth"
	"github.com/nyeinpyaesone-ui/arima/internal/store"
)

func TestPostgresOrganizationProvisioningAndTenantIsolation(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("ARIMA_TENANT_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("ARIMA_TENANT_TEST_DATABASE_URL is required")
	}
	if !strings.Contains(dsn, "/arima_tenant_test") {
		t.Fatal("refusing to reset a database whose name does not include arima_tenant_test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	adminDB, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer adminDB.Close()
	if err := adminDB.PingContext(ctx); err != nil {
		t.Fatal(err)
	}

	// This test owns a disposable database and resets its schema for repeatable runs.
	if _, err := adminDB.ExecContext(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatalf("reset isolated tenant test schema: %v", err)
	}
	for _, name := range []string{
		"0001_tenant_foundation.up.sql",
		"0002_outbox_leases.up.sql",
		"0003_tenant_authorization.up.sql",
		"0004_tenant_onboarding.up.sql",
		"0005_browser_auth_and_signup.up.sql",
		"0006_tenant_catalog_rls.up.sql",
	} {
		migration, err := os.ReadFile("../../migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := adminDB.ExecContext(ctx, string(migration)); err != nil {
			t.Fatalf("apply %s: %v", name, err)
		}
	}

	_, err = adminDB.ExecContext(ctx, `
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'arima_tenant_runtime_test') THEN
        CREATE ROLE arima_tenant_runtime_test LOGIN PASSWORD 'arima_tenant_runtime_test_password' NOSUPERUSER NOBYPASSRLS;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'arima_tenant_provisioner_test') THEN
        CREATE ROLE arima_tenant_provisioner_test LOGIN PASSWORD 'arima_tenant_provisioner_test_password' NOSUPERUSER NOBYPASSRLS;
    END IF;
END $$;
ALTER ROLE arima_tenant_runtime_test WITH LOGIN PASSWORD 'arima_tenant_runtime_test_password' NOSUPERUSER NOBYPASSRLS;
ALTER ROLE arima_tenant_provisioner_test WITH LOGIN PASSWORD 'arima_tenant_provisioner_test_password' NOSUPERUSER NOBYPASSRLS;
GRANT CONNECT ON DATABASE arima_tenant_test TO arima_tenant_runtime_test, arima_tenant_provisioner_test;
GRANT USAGE ON SCHEMA public TO arima_tenant_runtime_test, arima_tenant_provisioner_test;
GRANT SELECT ON tenants, tenant_roles, tenant_role_permissions, tenant_memberships TO arima_tenant_runtime_test;
GRANT SELECT, INSERT ON tenants TO arima_tenant_provisioner_test;
GRANT SELECT, INSERT, UPDATE ON tenant_signup_requests TO arima_tenant_provisioner_test;
GRANT SELECT, INSERT ON tenant_roles, tenant_role_permissions, tenant_memberships TO arima_tenant_provisioner_test;
GRANT INSERT ON audit_events, outbox_events TO arima_tenant_provisioner_test;`)
	if err != nil {
		t.Fatalf("create isolated runtime identities: %v", err)
	}

	runtimeURL, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	runtimeURL.User = url.UserPassword("arima_tenant_runtime_test", "arima_tenant_runtime_test_password")
	runtimeDB, err := sql.Open("pgx", runtimeURL.String())
	if err != nil {
		t.Fatal(err)
	}
	defer runtimeDB.Close()
	if err := runtimeDB.PingContext(ctx); err != nil {
		t.Fatal(err)
	}

	provisionURL, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	provisionURL.User = url.UserPassword("arima_tenant_provisioner_test", "arima_tenant_provisioner_test_password")
	provisionDB, err := sql.Open("pgx", provisionURL.String())
	if err != nil {
		t.Fatal(err)
	}
	defer provisionDB.Close()
	if err := provisionDB.PingContext(ctx); err != nil {
		t.Fatal(err)
	}

	service, err := NewService(runtimeDB, provisionDB)
	if err != nil {
		t.Fatal(err)
	}
	ownerA := auth.Principal{Subject: "owner-a", Email: "owner-a@example.com", EmailVerified: true}
	ownerB := auth.Principal{Subject: "owner-b", Email: "owner-b@example.com", EmailVerified: true}

	orgA, err := service.Create(ctx, ownerA, "signup-owner-a-0001", "Northstar Trading", "tenant-test-a")
	if err != nil {
		t.Fatalf("provision organization A: %v", err)
	}
	var unscopedSignupRows int
	if err := provisionDB.QueryRowContext(ctx, "SELECT count(*) FROM tenant_signup_requests").Scan(&unscopedSignupRows); err != nil {
		t.Fatal(err)
	}
	if unscopedSignupRows != 0 {
		t.Fatalf("provisioner saw %d signup rows without a verified subject context", unscopedSignupRows)
	}
	subjectTx, err := provisionDB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := subjectTx.ExecContext(ctx, "SELECT set_config('app.subject', $1, true)", ownerA.Subject); err != nil {
		t.Fatal(err)
	}
	var ownerSignupRows int
	if err := subjectTx.QueryRowContext(ctx, "SELECT count(*) FROM tenant_signup_requests").Scan(&ownerSignupRows); err != nil {
		t.Fatal(err)
	}
	if err := subjectTx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if ownerSignupRows != 1 {
		t.Fatalf("owner subject should see one signup row, got %d", ownerSignupRows)
	}

	orgAReplay, err := service.Create(ctx, ownerA, "signup-owner-a-0001", "Northstar Trading", "tenant-test-a-retry")
	if err != nil || orgAReplay.ID != orgA.ID || orgAReplay.Role != "owner" {
		t.Fatalf("idempotent organization replay = %#v, err=%v", orgAReplay, err)
	}
	if _, err := service.Create(ctx, ownerA, "signup-owner-a-0001", "Different Organization", "tenant-test-conflict"); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("same key with different payload must conflict, got %v", err)
	}

	orgB, err := service.Create(ctx, ownerB, "signup-owner-b-0001", "Bluebird Services", "tenant-test-b")
	if err != nil {
		t.Fatalf("provision organization B: %v", err)
	}
	listA, err := service.List(ctx, ownerA)
	if err != nil || len(listA) != 1 || listA[0].ID != orgA.ID || listA[0].Role != "owner" {
		t.Fatalf("owner A discovered foreign organizations: %#v, err=%v", listA, err)
	}
	listB, err := service.List(ctx, ownerB)
	if err != nil || len(listB) != 1 || listB[0].ID != orgB.ID || listB[0].Role != "owner" {
		t.Fatalf("owner B discovered foreign organizations: %#v, err=%v", listB, err)
	}
	unknown, err := service.List(ctx, auth.Principal{Subject: "unrelated-user"})
	if err != nil || len(unknown) != 0 {
		t.Fatalf("unrelated identity discovered organizations: %#v, err=%v", unknown, err)
	}

	repository, err := store.NewPostgres(runtimeDB)
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.WithinTenant(ctx, orgA.ID, func(tx *store.TenantTx) error {
		if err := tx.RequirePermission(ctx, ownerA.Subject, "customer.write"); err != nil {
			return err
		}
		return tx.RequirePermission(ctx, ownerA.Subject, "tenant.manage")
	}); err != nil {
		t.Fatalf("owner A must receive the initial owner permission set: %v", err)
	}
	if err := repository.WithinTenant(ctx, orgB.ID, func(tx *store.TenantTx) error {
		if err := tx.RequirePermission(ctx, ownerA.Subject, "customer.read"); !errors.Is(err, store.ErrPermissionDenied) {
			t.Fatalf("owner A must not access organization B: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// No tenant context means the restricted runtime cannot enumerate the tenant catalogue.
	var visibleWithoutContext int
	if err := runtimeDB.QueryRowContext(ctx, "SELECT count(*) FROM tenants").Scan(&visibleWithoutContext); err != nil {
		t.Fatal(err)
	}
	if visibleWithoutContext != 0 {
		t.Fatalf("runtime role saw %d tenants without identity/tenant context", visibleWithoutContext)
	}

	// Suspension blocks operations even while the owner's membership remains active.
	if _, err := adminDB.ExecContext(ctx, "UPDATE tenants SET status = 'suspended' WHERE id = $1::uuid", orgA.ID); err != nil {
		t.Fatal(err)
	}
	listA, err = service.List(ctx, ownerA)
	if err != nil || len(listA) != 0 {
		t.Fatalf("suspended tenant remained discoverable: %#v, err=%v", listA, err)
	}
	if err := repository.WithinTenant(ctx, orgA.ID, func(tx *store.TenantTx) error {
		if err := tx.RequirePermission(ctx, ownerA.Subject, "customer.read"); !errors.Is(err, store.ErrPermissionDenied) {
			t.Fatalf("suspended tenant must deny permission despite active membership: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	var runtimeBypass, provisionerBypass bool
	if err := adminDB.QueryRowContext(ctx, "SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname='arima_tenant_runtime_test'").Scan(&runtimeBypass); err != nil {
		t.Fatal(err)
	}
	if err := adminDB.QueryRowContext(ctx, "SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname='arima_tenant_provisioner_test'").Scan(&provisionerBypass); err != nil {
		t.Fatal(err)
	}
	if runtimeBypass || provisionerBypass {
		t.Fatal("runtime and provisioner identities must not bypass RLS")
	}

	var auditCount, outboxCount int
	if err := adminDB.QueryRowContext(ctx, "SELECT count(*) FROM audit_events WHERE tenant_id = $1::uuid AND action='tenant.created'", orgB.ID).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if err := adminDB.QueryRowContext(ctx, "SELECT count(*) FROM outbox_events WHERE tenant_id = $1::uuid AND event_type='tenant.created'", orgB.ID).Scan(&outboxCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 || outboxCount != 1 {
		t.Fatalf("tenant provisioning audit/outbox rows = %d/%d, want 1/1", auditCount, outboxCount)
	}
}
