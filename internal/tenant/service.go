package tenant

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/nyeinpyaesone-ui/arima/internal/auth"
)

var (
	ErrUnauthenticated     = errors.New("verified identity required")
	ErrInvalidInput        = errors.New("invalid organization registration")
	ErrIdempotencyConflict = errors.New("idempotency key reused with different organization data")
)

type Organization struct {
	ID          string `json:"id"`
	Slug        string `json:"slug"`
	DisplayName string `json:"display_name"`
	Status      string `json:"status"`
	Role        string `json:"role"`
}

type Service struct {
	readDB      *sql.DB
	provisionDB *sql.DB
}

func NewService(readDB, provisionDB *sql.DB) (*Service, error) {
	if readDB == nil || provisionDB == nil {
		return nil, errors.New("tenant read and restricted provisioning databases are required")
	}
	return &Service{readDB: readDB, provisionDB: provisionDB}, nil
}

func (s *Service) List(ctx context.Context, principal auth.Principal) ([]Organization, error) {
	if strings.TrimSpace(principal.Subject) == "" || len(principal.Subject) > 255 {
		return nil, ErrUnauthenticated
	}
	tx, err := s.readDB.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin tenant discovery: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "SELECT set_config('app.subject', $1, true)", principal.Subject); err != nil {
		return nil, fmt.Errorf("set identity context: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `
SELECT t.id::text, t.slug, t.display_name, t.status, m.role_key
FROM tenant_memberships m
JOIN tenants t ON t.id = m.tenant_id
WHERE m.subject = $1 AND m.status = 'active' AND t.status = 'active'
ORDER BY t.display_name, t.id
LIMIT 200`, principal.Subject)
	if err != nil {
		return nil, fmt.Errorf("list organization memberships: %w", err)
	}
	defer rows.Close()
	result := make([]Organization, 0)
	for rows.Next() {
		var org Organization
		if err := rows.Scan(&org.ID, &org.Slug, &org.DisplayName, &org.Status, &org.Role); err != nil {
			return nil, fmt.Errorf("scan organization: %w", err)
		}
		result = append(result, org)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate organizations: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit tenant discovery: %w", err)
	}
	return result, nil
}

func (s *Service) Create(ctx context.Context, principal auth.Principal, key, displayName, correlationID string) (Organization, error) {
	displayName = strings.TrimSpace(displayName)
	key = strings.TrimSpace(key)
	if strings.TrimSpace(principal.Subject) == "" || !principal.EmailVerified || strings.TrimSpace(principal.Email) == "" {
		return Organization{}, ErrUnauthenticated
	}
	if displayName == "" || len([]rune(displayName)) > 160 || key == "" || len(key) < 8 || len(key) > 200 {
		return Organization{}, ErrInvalidInput
	}
	if correlationID == "" || len(correlationID) > 128 {
		return Organization{}, ErrInvalidInput
	}
	payload, _ := json.Marshal(struct {
		DisplayName string `json:"display_name"`
	}{displayName})
	requestHash := sha256.Sum256(payload)
	tenantID, err := newUUID()
	if err != nil {
		return Organization{}, fmt.Errorf("generate tenant ID: %w", err)
	}
	slug := makeSlug(displayName) + "-" + tenantID[len(tenantID)-8:]

	tx, err := s.provisionDB.BeginTx(ctx, nil)
	if err != nil {
		return Organization{}, fmt.Errorf("begin organization provisioning: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, "SELECT set_config('app.subject', $1, true)", principal.Subject); err != nil {
		return Organization{}, fmt.Errorf("set provisioning identity context: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "SELECT set_config('app.tenant_id', $1, true)", tenantID); err != nil {
		return Organization{}, fmt.Errorf("set provisioning tenant context: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "SELECT set_config('app.subject', $1, true)", principal.Subject); err != nil {
		return Organization{}, fmt.Errorf("set provisioning subject context: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO tenant_signup_requests (subject, idempotency_key, request_hash)
VALUES ($1, $2, $3)
ON CONFLICT (subject, idempotency_key) DO NOTHING`, principal.Subject, key, requestHash[:]); err != nil {
		return Organization{}, fmt.Errorf("reserve signup idempotency key: %w", err)
	}
	var existingHash []byte
	var existingTenant sql.NullString
	if err := tx.QueryRowContext(ctx, `
SELECT request_hash, tenant_id::text FROM tenant_signup_requests
WHERE subject = $1 AND idempotency_key = $2 FOR UPDATE`, principal.Subject, key).Scan(&existingHash, &existingTenant); err != nil {
		return Organization{}, fmt.Errorf("read signup idempotency record: %w", err)
	}
	if !equalBytes(existingHash, requestHash[:]) {
		return Organization{}, ErrIdempotencyConflict
	}
	if existingTenant.Valid {
		if _, err := tx.ExecContext(ctx, "SELECT set_config('app.tenant_id', $1, true)", existingTenant.String); err != nil {
			return Organization{}, err
		}
		var org Organization
		err := tx.QueryRowContext(ctx, `
SELECT t.id::text, t.slug, t.display_name, t.status, m.role_key
FROM tenants t JOIN tenant_memberships m ON m.tenant_id = t.id
WHERE t.id = $1::uuid AND m.subject = $2 AND m.status = 'active'`, existingTenant.String, principal.Subject).
			Scan(&org.ID, &org.Slug, &org.DisplayName, &org.Status, &org.Role)
		if err != nil {
			return Organization{}, fmt.Errorf("load idempotent organization result: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return Organization{}, err
		}
		return org, nil
	}

	_, err = tx.ExecContext(ctx, `
INSERT INTO tenants (id, slug, display_name, created_by_subject, status)
VALUES ($1::uuid, $2, $3, $4, 'active')`, tenantID, slug, displayName, principal.Subject)
	if err != nil {
		return Organization{}, fmt.Errorf("create tenant: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO tenant_roles (tenant_id, role_key, display_name)
VALUES ($1::uuid, 'owner', 'Owner')`, tenantID); err != nil {
		return Organization{}, fmt.Errorf("create owner role: %w", err)
	}
	for _, permission := range []string{"customer.read", "customer.write", "tenant.manage", "tenant.members_manage"} {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO tenant_role_permissions (tenant_id, role_key, permission)
VALUES ($1::uuid, 'owner', $2)`, tenantID, permission); err != nil {
			return Organization{}, fmt.Errorf("grant owner permission: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO tenant_memberships (tenant_id, subject, role_key, status)
VALUES ($1::uuid, $2, 'owner', 'active')`, tenantID, principal.Subject); err != nil {
		return Organization{}, fmt.Errorf("assign initial owner membership: %w", err)
	}
	details, _ := json.Marshal(map[string]string{"slug": slug, "display_name": displayName})
	if _, err := tx.ExecContext(ctx, `
INSERT INTO audit_events (tenant_id, actor_subject, action, resource_type, resource_id, outcome, correlation_id, details)
VALUES ($1::uuid, $2, 'tenant.created', 'tenant', $1, 'succeeded', $3, $4::jsonb)`,
		tenantID, principal.Subject, correlationID, string(details)); err != nil {
		return Organization{}, fmt.Errorf("write tenant provisioning audit event: %w", err)
	}

	eventPayload, _ := json.Marshal(map[string]string{"tenant_id": tenantID, "owner_subject": principal.Subject})
	if _, err := tx.ExecContext(ctx, `
INSERT INTO outbox_events (tenant_id, aggregate_type, aggregate_id, event_type, payload)
VALUES ($1::uuid, 'tenant', $1, 'tenant.created', $2::jsonb)`, tenantID, string(eventPayload)); err != nil {
		return Organization{}, fmt.Errorf("enqueue tenant provisioning event: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE tenant_signup_requests SET tenant_id = $3::uuid
WHERE subject = $1 AND idempotency_key = $2`, principal.Subject, key, tenantID); err != nil {
		return Organization{}, fmt.Errorf("complete signup idempotency record: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Organization{}, fmt.Errorf("commit organization provisioning: %w", err)
	}
	return Organization{ID: tenantID, Slug: slug, DisplayName: displayName, Status: "active", Role: "owner"}, nil
}

func newUUID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(raw[:])
	return encoded[:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:], nil
}

var slugSeparators = regexp.MustCompile(`[^a-z0-9]+`)

func makeSlug(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(value) {
		if unicode.IsLetter(r) && r <= unicode.MaxASCII || unicode.IsDigit(r) && r <= unicode.MaxASCII {
			b.WriteRune(r)
		} else if unicode.IsSpace(r) || r == '-' || r == '_' {
			b.WriteByte('-')
		}
	}
	slug := strings.Trim(slugSeparators.ReplaceAllString(b.String(), "-"), "-")
	if len(slug) > 80 {
		slug = strings.Trim(slug[:80], "-")
	}
	if slug == "" {
		slug = "organization"
	}
	return slug
}

func equalBytes(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	var diff byte
	for i := range a {
		diff |= a[i] ^ b[i]
	}
	return diff == 0
}
