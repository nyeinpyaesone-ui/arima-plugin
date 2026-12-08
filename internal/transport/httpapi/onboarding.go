package httpapi

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/nyeinpyaesone-ui/arima/internal/auth"
	"github.com/nyeinpyaesone-ui/arima/internal/tenant"
)

type tenantHandler struct{ service *tenant.Service }

type createTenantRequest struct {
	DisplayName string `json:"display_name"`
}

func registerBrowserRoutes(mux *http.ServeMux, browser *auth.BrowserAuth, tenants *tenant.Service) {
	mux.HandleFunc("GET /auth/login", func(w http.ResponseWriter, r *http.Request) {
		if err := browser.BeginLogin(w, r); err != nil {
			http.Error(w, "login could not be started", http.StatusServiceUnavailable)
		}
	})
	mux.HandleFunc("GET /auth/callback", func(w http.ResponseWriter, r *http.Request) {
		if err := browser.CompleteLogin(w, r); err != nil {
			http.Error(w, "authentication failed; restart sign-in", http.StatusUnauthorized)
		}
	})
	mux.Handle("GET /api/v1/session", browser.RequireSession(http.HandlerFunc(currentSession)))
	mux.Handle("POST /auth/logout", browser.RequireSession(auth.RequireCSRF(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := browser.Logout(w, r); err != nil {
			http.Error(w, "session revocation failed", http.StatusServiceUnavailable)
		}
	}))))
	h := &tenantHandler{service: tenants}
	mux.Handle("GET /api/v1/tenants", browser.RequireSession(http.HandlerFunc(h.list)))
	mux.Handle("POST /api/v1/tenants", browser.RequireSession(auth.RequireCSRF(http.HandlerFunc(h.create))))
}

type sessionResponse struct {
	Subject       string `json:"subject"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	DisplayName   string `json:"display_name"`
}

func currentSession(w http.ResponseWriter, r *http.Request) {
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	writeJSON(w, http.StatusOK, sessionResponse{
		Subject: principal.Subject, Email: principal.Email,
		EmailVerified: principal.EmailVerified, DisplayName: principal.DisplayName,
	})
}

func (h *tenantHandler) list(w http.ResponseWriter, r *http.Request) {
	if h.service == nil {
		http.Error(w, "tenant service is unavailable", http.StatusServiceUnavailable)
		return
	}
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	result, err := h.service.List(r.Context(), principal)
	if err != nil {
		http.Error(w, "organization lookup failed", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": result})
}

func (h *tenantHandler) create(w http.ResponseWriter, r *http.Request) {
	if h.service == nil {
		http.Error(w, "tenant service is unavailable", http.StatusServiceUnavailable)
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		http.Error(w, "content type must be application/json", http.StatusUnsupportedMediaType)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var input createTenantRequest
	if err := decoder.Decode(&input); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "invalid organization request", http.StatusBadRequest)
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		http.Error(w, "request must contain one JSON object", http.StatusBadRequest)
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	correlation := strings.TrimSpace(r.Header.Get("X-Request-ID"))
	if correlation == "" {
		var raw [16]byte
		if _, err := rand.Read(raw[:]); err != nil {
			http.Error(w, "request initialization failed", http.StatusInternalServerError)
			return
		}
		correlation = hex.EncodeToString(raw[:])
	}
	if len(correlation) > 128 || !safeHeaderToken(correlation) {
		http.Error(w, "invalid request ID", http.StatusBadRequest)
		return
	}
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	result, err := h.service.Create(r.Context(), principal, key, input.DisplayName, correlation)
	switch {
	case errors.Is(err, tenant.ErrUnauthenticated):
		http.Error(w, "verified email is required to create an organization", http.StatusForbidden)
	case errors.Is(err, tenant.ErrInvalidInput):
		http.Error(w, "invalid organization details or idempotency key", http.StatusBadRequest)
	case errors.Is(err, tenant.ErrIdempotencyConflict):
		http.Error(w, "idempotency key was used with different organization details", http.StatusConflict)
	case err != nil:
		http.Error(w, "organization provisioning failed", http.StatusInternalServerError)
	default:
		writeJSON(w, http.StatusCreated, result)
	}
}
