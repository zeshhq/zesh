package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zeshhq/zesh/internal/config"
)

const (
	SessionCookieName    = "zesh_session"
	OAuthStateCookieName = "zesh_oauth_state"

	minSecretBytes = 32
	oauthStateTTL  = 10 * time.Minute
)

var (
	ErrMissingSession = errors.New("auth: missing session cookie")
	ErrInvalidSession = errors.New("auth: invalid or tampered session")
	ErrExpiredSession = errors.New("auth: session expired")
	ErrInvalidState   = errors.New("auth: invalid or expired oauth state")
)

type sessionClaims struct {
	UserID    uuid.UUID `json:"uid"`
	ExpiresAt int64     `json:"exp"`
}

type oauthStateClaims struct {
	State     string `json:"state"`
	ExpiresAt int64  `json:"exp"`
}

// SessionManager issues and verifies HMAC-SHA256 signed HTTP-only session cookies.
type SessionManager struct {
	secret       []byte
	ttl          time.Duration
	cookieSecure bool
	now          func() time.Time
}

// NewSessionManager constructs a SessionManager from SecurityConfig and AuthConfig.
func NewSessionManager(secCfg config.SecurityConfig, authCfg config.AuthConfig) *SessionManager {
	if len(secCfg.SessionSecret) < minSecretBytes {
		panic(fmt.Sprintf("auth: session secret must be at least %d bytes", minSecretBytes))
	}
	ttl := authCfg.SessionTTL
	if ttl <= 0 {
		ttl = 7 * 24 * time.Hour
	}

	secretCopy := make([]byte, len(secCfg.SessionSecret))
	copy(secretCopy, secCfg.SessionSecret)

	return &SessionManager{
		secret:       secretCopy,
		ttl:          ttl,
		cookieSecure: authCfg.CookieSecure,
		now:          func() time.Time { return time.Now().UTC() },
	}
}

// IssueSession signs a session token for userID and writes it as an HttpOnly cookie.
func (m *SessionManager) IssueSession(w http.ResponseWriter, userID uuid.UUID) error {
	if userID == uuid.Nil {
		return errors.New("auth: user id cannot be nil")
	}

	expires := m.now().Add(m.ttl)
	token, err := m.signPayload(sessionClaims{
		UserID:    userID,
		ExpiresAt: expires.Unix(),
	})
	if err != nil {
		return fmt.Errorf("sign session token: %w", err)
	}

	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		MaxAge:   int(m.ttl.Seconds()),
		HttpOnly: true,
		Secure:   m.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
	return nil
}

// ClearSession expires the session cookie on the client.
func (m *SessionManager) ClearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0).UTC(),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   m.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

// ReadSession extracts and verifies the user ID from the request session cookie.
func (m *SessionManager) ReadSession(r *http.Request) (uuid.UUID, error) {
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		return uuid.Nil, ErrMissingSession
	}

	var claims sessionClaims
	if err := m.verifyPayload(cookie.Value, &claims); err != nil {
		return uuid.Nil, err
	}

	if claims.UserID == uuid.Nil {
		return uuid.Nil, ErrInvalidSession
	}
	if m.now().Unix() > claims.ExpiresAt {
		return uuid.Nil, ErrExpiredSession
	}

	return claims.UserID, nil
}

// IssueOAuthState creates a cryptographically random state string and binds it to
// a short-lived signed cookie to protect the OAuth callback against CSRF.
func (m *SessionManager) IssueOAuthState(w http.ResponseWriter) (string, error) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate oauth state: %w", err)
	}
	state := hex.EncodeToString(raw)

	expires := m.now().Add(oauthStateTTL)
	token, err := m.signPayload(oauthStateClaims{
		State:     state,
		ExpiresAt: expires.Unix(),
	})
	if err != nil {
		return "", fmt.Errorf("sign oauth state: %w", err)
	}

	http.SetCookie(w, &http.Cookie{
		Name:     OAuthStateCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		MaxAge:   int(oauthStateTTL.Seconds()),
		HttpOnly: true,
		Secure:   m.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
	return state, nil
}

// VerifyOAuthState validates the returned OAuth state parameter against the signed
// cookie and clears the one-time cookie regardless of outcome.
func (m *SessionManager) VerifyOAuthState(w http.ResponseWriter, r *http.Request, state string) error {
	http.SetCookie(w, &http.Cookie{
		Name:     OAuthStateCookieName,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0).UTC(),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   m.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})

	if state == "" {
		return ErrInvalidState
	}

	cookie, err := r.Cookie(OAuthStateCookieName)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		return ErrInvalidState
	}

	var claims oauthStateClaims
	if err := m.verifyPayload(cookie.Value, &claims); err != nil {
		return ErrInvalidState
	}

	if m.now().Unix() > claims.ExpiresAt {
		return ErrInvalidState
	}

	if subtle.ConstantTimeCompare([]byte(claims.State), []byte(state)) != 1 {
		return ErrInvalidState
	}

	return nil
}

func (m *SessionManager) signPayload(payload any) (string, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(raw)
	sig := m.computeMAC(encoded)
	return encoded + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func (m *SessionManager) verifyPayload(token string, dst any) error {
	parts := strings.Split(token, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return ErrInvalidSession
	}

	providedSig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ErrInvalidSession
	}

	expectedSig := m.computeMAC(parts[0])
	if !hmac.Equal(providedSig, expectedSig) {
		return ErrInvalidSession
	}

	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return ErrInvalidSession
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return ErrInvalidSession
	}
	return nil
}

func (m *SessionManager) computeMAC(data string) []byte {
	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}
