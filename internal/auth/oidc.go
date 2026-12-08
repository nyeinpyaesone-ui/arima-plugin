package auth

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"
)

var ErrOIDCNotConfigured = errors.New("OIDC issuer and audience must both be configured")

// OIDCVerifier delegates JWT signature verification to go-oidc and uses provider
// discovery/JWKS rotation. Tenant membership is resolved by ARIMA, not token claims.
type OIDCVerifier struct {
	verifier *oidc.IDTokenVerifier
}

func NewOIDCVerifier(ctx context.Context, issuer, audience string) (*OIDCVerifier, error) {
	issuer = strings.TrimSpace(issuer)
	audience = strings.TrimSpace(audience)
	if issuer == "" || audience == "" {
		return nil, ErrOIDCNotConfigured
	}
	parsedIssuer, err := url.Parse(issuer)
	if err != nil || parsedIssuer.Scheme != "https" || parsedIssuer.Hostname() == "" ||
		parsedIssuer.User != nil || parsedIssuer.RawQuery != "" || parsedIssuer.Fragment != "" {
		return nil, errors.New("OIDC issuer must be an absolute HTTPS URL without user info, query, or fragment")
	}
	provider, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		return nil, fmt.Errorf("discover OIDC provider: %w", err)
	}
	return &OIDCVerifier{verifier: provider.Verifier(&oidc.Config{ClientID: audience})}, nil
}

// Verify validates the JWT and returns identity claims. tenant_id is deliberately
// optional for multi-organization users; ARIMA checks the selected tenant against
// the caller's active database membership for every protected operation.
func (v *OIDCVerifier) Verify(ctx context.Context, rawToken string) (Principal, error) {
	if v == nil || v.verifier == nil {
		return Principal{}, ErrOIDCNotConfigured
	}
	token, err := v.verifier.Verify(ctx, rawToken)
	if err != nil {
		return Principal{}, ErrInvalidToken
	}
	var claims struct {
		TenantID      string `json:"tenant_id"`
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
	}
	if err := token.Claims(&claims); err != nil || strings.TrimSpace(token.Subject) == "" {
		return Principal{}, ErrInvalidToken
	}
	return Principal{
		Subject: token.Subject, TenantID: strings.TrimSpace(claims.TenantID),
		Email: strings.TrimSpace(claims.Email), EmailVerified: claims.EmailVerified,
		DisplayName: strings.TrimSpace(claims.Name),
	}, nil
}

func NewOIDCVerifierFromEnv(ctx context.Context, getenv func(string) string) (TokenVerifier, error) {
	if getenv == nil {
		return nil, errors.New("environment reader must not be nil")
	}
	issuer := strings.TrimSpace(getenv("ARIMA_OIDC_ISSUER"))
	audience := strings.TrimSpace(getenv("ARIMA_OIDC_AUDIENCE"))
	if issuer == "" && audience == "" {
		return nil, nil
	}
	if issuer == "" || audience == "" {
		return nil, ErrOIDCNotConfigured
	}
	return NewOIDCVerifier(ctx, issuer, audience)
}
