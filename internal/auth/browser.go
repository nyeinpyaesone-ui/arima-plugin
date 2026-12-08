package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const (
	SessionCookieName   = "arima_session"
	CSRFCookieName      = "arima_csrf"
	OIDCStateCookieName = "arima_oidc_state"
	CSRFHeaderName      = "X-CSRF-Token"
)

type BrowserSession struct {
	Principal Principal
	CSRFHash  []byte
}

type browserSessionContextKey struct{}

func BrowserSessionFromContext(ctx context.Context) (BrowserSession, bool) {
	session, ok := ctx.Value(browserSessionContextKey{}).(BrowserSession)
	return session, ok
}

// BrowserAuth implements server-side OIDC Authorization Code + PKCE sessions.
// Only opaque, random session identifiers are sent to the browser; provider
// tokens remain inside the server-side code exchange and are discarded.
type BrowserAuth struct {
	db         *sql.DB
	oauth      oauth2.Config
	verifier   *oidc.IDTokenVerifier
	secure     bool
	sessionTTL time.Duration
}

func NewBrowserAuth(ctx context.Context, db *sql.DB, issuer, clientID, clientSecret, redirectURL string, secureCookies bool) (*BrowserAuth, error) {
	if db == nil {
		return nil, errors.New("browser authentication database is required")
	}
	issuer = strings.TrimSpace(issuer)
	clientID = strings.TrimSpace(clientID)
	redirectURL = strings.TrimSpace(redirectURL)
	if issuer == "" || clientID == "" || strings.TrimSpace(clientSecret) == "" || redirectURL == "" {
		return nil, errors.New("OIDC issuer, client ID, client secret and redirect URL are required")
	}
	issuerURL, err := url.Parse(issuer)
	if err != nil || issuerURL.Scheme != "https" || issuerURL.Hostname() == "" || issuerURL.User != nil || issuerURL.RawQuery != "" || issuerURL.Fragment != "" {
		return nil, errors.New("OIDC issuer must be an absolute HTTPS URL without user info, query or fragment")
	}
	callbackURL, err := url.Parse(redirectURL)
	if err != nil || callbackURL.Hostname() == "" || callbackURL.User != nil || callbackURL.RawQuery != "" || callbackURL.Fragment != "" || callbackURL.Path != "/auth/callback" || (callbackURL.Scheme != "https" && !(callbackURL.Scheme == "http" && (callbackURL.Hostname() == "localhost" || callbackURL.Hostname() == "127.0.0.1"))) {
		return nil, errors.New("OIDC redirect URL must use HTTPS (HTTP is allowed only for localhost development)")
	}
	provider, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		return nil, fmt.Errorf("discover OIDC provider: %w", err)
	}
	return &BrowserAuth{
		db: db,
		oauth: oauth2.Config{
			ClientID: clientID, ClientSecret: clientSecret, RedirectURL: redirectURL,
			Endpoint: provider.Endpoint(), Scopes: []string{oidc.ScopeOpenID, "profile", "email"},
		},
		verifier: provider.Verifier(&oidc.Config{ClientID: clientID}),
		secure:   secureCookies, sessionTTL: 12 * time.Hour,
	}, nil
}

func randomURLToken(size int) (string, error) {
	raw := make([]byte, size)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func tokenHash(value string) []byte {
	sum := sha256.Sum256([]byte(value))
	return sum[:]
}

func (b *BrowserAuth) BeginLogin(w http.ResponseWriter, r *http.Request) error {
	state, err := randomURLToken(32)
	if err != nil {
		return fmt.Errorf("generate OIDC state: %w", err)
	}
	nonce, err := randomURLToken(32)
	if err != nil {
		return fmt.Errorf("generate OIDC nonce: %w", err)
	}
	verifier, err := randomURLToken(32)
	if err != nil {
		return fmt.Errorf("generate PKCE verifier: %w", err)
	}
	_, err = b.db.ExecContext(r.Context(), `DELETE FROM auth_login_states WHERE expires_at <= now()`)
	if err != nil {
		return fmt.Errorf("clean expired OIDC login state: %w", err)
	}
	_, err = b.db.ExecContext(r.Context(), `
INSERT INTO auth_login_states (state_hash, nonce, code_verifier, expires_at)
VALUES ($1, $2, $3, now() + interval '10 minutes')`, tokenHash(state), nonce, verifier)
	if err != nil {
		return fmt.Errorf("persist OIDC login state: %w", err)
	}
	http.SetCookie(w, &http.Cookie{Name: OIDCStateCookieName, Value: state, Path: "/auth/callback", MaxAge: 600, HttpOnly: true, Secure: b.secure, SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, b.oauth.AuthCodeURL(state, oauth2.SetAuthURLParam("nonce", nonce), oauth2.S256ChallengeOption(verifier)), http.StatusFound)
	return nil
}

type loginState struct{ nonce, verifier string }

// consumeLoginState makes the OIDC state single-use, even when callback requests race.
func (b *BrowserAuth) consumeLoginState(ctx context.Context, state string) (loginState, error) {
	tx, err := b.db.BeginTx(ctx, nil)
	if err != nil {
		return loginState{}, err
	}
	defer tx.Rollback()
	var value loginState
	err = tx.QueryRowContext(ctx, `
SELECT nonce, code_verifier FROM auth_login_states
WHERE state_hash = $1 AND expires_at > now()
FOR UPDATE`, tokenHash(state)).Scan(&value.nonce, &value.verifier)
	if err != nil {
		return loginState{}, errors.New("invalid or expired OIDC state")
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM auth_login_states WHERE state_hash = $1`, tokenHash(state)); err != nil {
		return loginState{}, err
	}
	if err := tx.Commit(); err != nil {
		return loginState{}, err
	}
	return value, nil
}

func (b *BrowserAuth) CompleteLogin(w http.ResponseWriter, r *http.Request) error {
	state, code := r.URL.Query().Get("state"), r.URL.Query().Get("code")
	if state == "" || code == "" || len(state) > 512 || len(code) > 4096 {
		return errors.New("OIDC callback is missing required parameters")
	}
	stateCookie, cookieErr := r.Cookie(OIDCStateCookieName)
	if cookieErr != nil || subtle.ConstantTimeCompare([]byte(stateCookie.Value), []byte(state)) != 1 {
		return errors.New("OIDC state does not match the initiating browser")
	}
	http.SetCookie(w, &http.Cookie{Name: OIDCStateCookieName, Value: "", Path: "/auth/callback", MaxAge: -1, HttpOnly: true, Secure: b.secure, SameSite: http.SameSiteLaxMode})
	login, err := b.consumeLoginState(r.Context(), state)
	if err != nil {
		return err
	}
	token, err := b.oauth.Exchange(r.Context(), code, oauth2.VerifierOption(login.verifier))
	if err != nil {
		return fmt.Errorf("exchange OIDC authorization code: %w", err)
	}
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		return errors.New("OIDC provider did not return an ID token")
	}
	idToken, err := b.verifier.Verify(r.Context(), rawIDToken)
	if err != nil {
		return errors.New("OIDC ID token validation failed")
	}
	if idToken.Nonce != login.nonce {
		return errors.New("OIDC nonce validation failed")
	}
	var claims struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return errors.New("OIDC identity claims are invalid")
	}
	if strings.TrimSpace(idToken.Subject) == "" {
		return errors.New("OIDC subject is missing")
	}

	// Rotate any pre-existing browser session so authentication cannot retain a
	// stale session identifier across a new login.
	if previous, cookieErr := r.Cookie(SessionCookieName); cookieErr == nil && previous.Value != "" && len(previous.Value) <= 256 {
		if _, err := b.db.ExecContext(r.Context(), `DELETE FROM auth_sessions WHERE session_hash = $1`, tokenHash(previous.Value)); err != nil {
			return fmt.Errorf("revoke previous browser session: %w", err)
		}
	}
	sessionToken, err := randomURLToken(32)
	if err != nil {
		return fmt.Errorf("generate session: %w", err)
	}
	csrfToken, err := randomURLToken(32)
	if err != nil {
		return fmt.Errorf("generate CSRF token: %w", err)
	}
	_, err = b.db.ExecContext(r.Context(), `
INSERT INTO auth_sessions (session_hash, subject, email, email_verified, display_name, csrf_hash, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, now() + $7 * interval '1 second')`,
		tokenHash(sessionToken), idToken.Subject, strings.TrimSpace(claims.Email),
		claims.EmailVerified, strings.TrimSpace(claims.Name), tokenHash(csrfToken), b.sessionTTL.Seconds())
	if err != nil {
		return fmt.Errorf("create browser session: %w", err)
	}
	b.setSessionCookies(w, sessionToken, csrfToken, b.sessionTTL)
	http.Redirect(w, r, "/app", http.StatusSeeOther)
	return nil
}

func (b *BrowserAuth) setSessionCookies(w http.ResponseWriter, session, csrf string, ttl time.Duration) {
	http.SetCookie(w, &http.Cookie{Name: SessionCookieName, Value: session, Path: "/", MaxAge: int(ttl.Seconds()), HttpOnly: true, Secure: b.secure, SameSite: http.SameSiteLaxMode})
	http.SetCookie(w, &http.Cookie{Name: CSRFCookieName, Value: csrf, Path: "/", MaxAge: int(ttl.Seconds()), HttpOnly: false, Secure: b.secure, SameSite: http.SameSiteStrictMode})
}

func (b *BrowserAuth) ClearCookies(w http.ResponseWriter) {
	for _, name := range []string{SessionCookieName, CSRFCookieName} {
		http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: "/", MaxAge: -1, HttpOnly: name == SessionCookieName, Secure: b.secure, SameSite: http.SameSiteLaxMode})
	}
}

func (b *BrowserAuth) LoadSession(ctx context.Context, r *http.Request) (BrowserSession, error) {
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil || cookie.Value == "" || len(cookie.Value) > 256 {
		return BrowserSession{}, errors.New("unauthenticated")
	}
	var session BrowserSession
	err = b.db.QueryRowContext(ctx, `
SELECT subject, email, email_verified, display_name, csrf_hash
FROM auth_sessions WHERE session_hash = $1 AND expires_at > now()`, tokenHash(cookie.Value)).
		Scan(&session.Principal.Subject, &session.Principal.Email, &session.Principal.EmailVerified, &session.Principal.DisplayName, &session.CSRFHash)
	if err != nil {
		return BrowserSession{}, errors.New("unauthenticated")
	}
	_, _ = b.db.ExecContext(ctx, `UPDATE auth_sessions SET last_seen_at = now() WHERE session_hash = $1`, tokenHash(cookie.Value))
	return session, nil
}

func (b *BrowserAuth) RequireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session, err := b.LoadSession(r.Context(), r)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if selected := strings.TrimSpace(r.Header.Get(TenantSelectorHeader)); selected != "" {
			if len(selected) > 64 || strings.ContainsAny(selected, " \t\r\n") {
				http.Error(w, "invalid tenant selector", http.StatusBadRequest)
				return
			}
			session.Principal.TenantID = selected
		}
		ctx := context.WithValue(r.Context(), principalContextKey{}, session.Principal)
		ctx = context.WithValue(ctx, browserSessionContextKey{}, session)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func RequireCSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session, ok := BrowserSessionFromContext(r.Context())
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		cookie, err := r.Cookie(CSRFCookieName)
		header := r.Header.Get(CSRFHeaderName)
		if err != nil || cookie.Value == "" || header == "" || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(header)) != 1 ||
			subtle.ConstantTimeCompare(tokenHash(cookie.Value), session.CSRFHash) != 1 {
			http.Error(w, "csrf validation failed", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (b *BrowserAuth) Logout(w http.ResponseWriter, r *http.Request) error {
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil || cookie.Value == "" {
		return errors.New("authenticated session cookie is missing")
	}
	if _, err := b.db.ExecContext(r.Context(), `DELETE FROM auth_sessions WHERE session_hash = $1`, tokenHash(cookie.Value)); err != nil {
		return fmt.Errorf("revoke browser session: %w", err)
	}
	b.ClearCookies(w)
	w.WriteHeader(http.StatusNoContent)
	return nil
}
