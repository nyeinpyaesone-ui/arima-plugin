package tenant

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/nyeinpyaesone-ui/arima/internal/auth"
)

func TestMakeSlug(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"Arima Trading Co.", "arima-trading-co"},
		{"  North / South & Co  ", "north-south-co"},
		{"東京", "organization"},
	} {
		if got := makeSlug(tc.input); got != tc.want {
			t.Errorf("makeSlug(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
	if got := makeSlug(strings.Repeat("a", 200)); len(got) > 80 {
		t.Fatalf("slug length = %d, want <= 80", len(got))
	}
}

func TestNewServiceRequiresBothDatabaseIdentities(t *testing.T) {
	if _, err := NewService(nil, nil); err == nil {
		t.Fatal("nil database identities must be rejected")
	}
}

func TestListRequiresVerifiedSubjectBeforeDatabaseAccess(t *testing.T) {
	service := &Service{}
	if _, err := service.List(context.Background(), auth.Principal{}); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("got %v, want ErrUnauthenticated", err)
	}
}

func TestCreateRequiresVerifiedEmailBeforeDatabaseAccess(t *testing.T) {
	service := &Service{}
	_, err := service.Create(context.Background(), auth.Principal{
		Subject: "user-1", Email: "owner@example.com", EmailVerified: false,
	}, "signup-key-0001", "Arima Trading", "request-1")
	if !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("got %v, want ErrUnauthenticated", err)
	}
}

func TestCreateValidatesDisplayNameAndIdempotencyBeforeDatabaseAccess(t *testing.T) {
	service := &Service{}
	principal := auth.Principal{Subject: "user-1", Email: "owner@example.com", EmailVerified: true}
	if _, err := service.Create(context.Background(), principal, "short", "Arima", "request-1"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("short idempotency key: got %v, want ErrInvalidInput", err)
	}
	if _, err := service.Create(context.Background(), principal, "signup-key-0001", strings.Repeat("x", 161), "request-1"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("long display name: got %v, want ErrInvalidInput", err)
	}
}

func TestCreateRejectsMissingIdentityBeforeDatabaseAccess(t *testing.T) {
	service := &Service{}
	_, err := service.Create(context.Background(), auth.Principal{
		Email: "owner@example.com", EmailVerified: true,
	}, "signup-key-0001", "Acme", "request-1")
	if !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("got %v, want ErrUnauthenticated", err)
	}
}

func TestCreateRejectsInvalidCorrelationMetadataBeforeDatabaseAccess(t *testing.T) {
	service := &Service{}
	principal := auth.Principal{Subject: "user-1", Email: "owner@example.com", EmailVerified: true}
	for _, correlationID := range []string{"", strings.Repeat("x", 129)} {
		_, err := service.Create(context.Background(), principal, "signup-key-0001", "Acme", correlationID)
		if !errors.Is(err, ErrInvalidInput) {
			t.Errorf("correlation ID length %d: got %v, want ErrInvalidInput", len(correlationID), err)
		}
	}
}

func TestNewUUIDProducesVersionFourUUID(t *testing.T) {
	value, err := newUUID()
	if err != nil {
		t.Fatalf("newUUID() error = %v", err)
	}
	if len(value) != 36 || value[14] != '4' || !strings.ContainsRune("89ab", rune(value[19])) {
		t.Fatalf("newUUID() = %q, not a canonical UUIDv4", value)
	}
}
