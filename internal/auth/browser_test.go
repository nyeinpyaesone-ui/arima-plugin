package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequireCSRFValidatesDoubleSubmitAgainstSessionHash(t *testing.T) {
	const csrf = "random-csrf-token"
	handler := RequireCSRF(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tenants", nil)
	req.AddCookie(&http.Cookie{Name: CSRFCookieName, Value: csrf})
	req.Header.Set(CSRFHeaderName, csrf)
	ctx := context.WithValue(req.Context(), browserSessionContextKey{}, BrowserSession{CSRFHash: tokenHash(csrf)})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req.WithContext(ctx))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func TestRequireCSRFRejectsMissingAndMismatchedTokens(t *testing.T) {
	handler := RequireCSRF(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("handler must not run when CSRF validation fails")
	}))
	for _, tc := range []struct{ name, cookie, header string }{
		{name: "missing cookie", header: "csrf"},
		{name: "missing header", cookie: "csrf"},
		{name: "mismatched header", cookie: "csrf", header: "other"},
		{name: "wrong session hash", cookie: "csrf", header: "csrf"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
			if tc.cookie != "" {
				req.AddCookie(&http.Cookie{Name: CSRFCookieName, Value: tc.cookie})
			}
			if tc.header != "" {
				req.Header.Set(CSRFHeaderName, tc.header)
			}
			ctx := context.WithValue(req.Context(), browserSessionContextKey{}, BrowserSession{CSRFHash: tokenHash("different")})
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req.WithContext(ctx))
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
			}
		})
	}
}

func TestRequireCSRFRequiresAuthenticatedSession(t *testing.T) {
	rec := httptest.NewRecorder()
	RequireCSRF(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("handler must not run") })).
		ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestSessionCookiesUseSecureHttpOnlySessionCookie(t *testing.T) {
	browser := &BrowserAuth{secure: true}
	rec := httptest.NewRecorder()
	browser.setSessionCookies(rec, "session", "csrf", 12*60*60*1e9)
	cookies := rec.Result().Cookies()
	if len(cookies) != 2 {
		t.Fatalf("got %d cookies, want 2", len(cookies))
	}
	for _, cookie := range cookies {
		switch cookie.Name {
		case SessionCookieName:
			if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode {
				t.Fatalf("unsafe session cookie flags: %#v", cookie)
			}
		case CSRFCookieName:
			if cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode {
				t.Fatalf("unsafe CSRF cookie flags: %#v", cookie)
			}
		default:
			t.Fatalf("unexpected cookie %q", cookie.Name)
		}
	}
}
