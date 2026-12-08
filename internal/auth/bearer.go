package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
)

var ErrInvalidToken = errors.New("invalid bearer token")

const TenantSelectorHeader = "X-ARIMA-Tenant"

type Principal struct {
	Subject       string
	TenantID      string
	Email         string
	EmailVerified bool
	DisplayName   string
}

type principalContextKey struct{}

func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalContextKey{}).(Principal)
	return p, ok
}

type TokenVerifier interface {
	Verify(ctx context.Context, token string) (Principal, error)
}

// RequireBearer authenticates the caller. X-ARIMA-Tenant is a selector only;
// authorization remains enforced by active membership and permissions inside
// each tenant-scoped database transaction. The selected tenant is never trusted
// as proof of access.
func RequireBearer(verifier TokenVerifier, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if verifier == nil {
			http.Error(w, "authentication is not configured", http.StatusServiceUnavailable)
			return
		}
		header := r.Header.Get("Authorization")
		scheme, token, ok := strings.Cut(header, " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") || strings.TrimSpace(token) == "" || strings.ContainsAny(token, " \t\r\n") {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		principal, err := verifier.Verify(r.Context(), token)
		if err != nil || strings.TrimSpace(principal.Subject) == "" {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if selected := strings.TrimSpace(r.Header.Get(TenantSelectorHeader)); selected != "" {
			if strings.ContainsAny(selected, " \t\r\n") || len(selected) > 64 {
				http.Error(w, "invalid tenant selector", http.StatusBadRequest)
				return
			}
			principal.TenantID = selected
		}
		ctx := context.WithValue(r.Context(), principalContextKey{}, principal)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
