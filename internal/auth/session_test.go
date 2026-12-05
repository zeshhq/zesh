package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/zeshhq/zesh/internal/config"
)

func newTestSessionManager() *SessionManager {
	return NewSessionManager(
		config.SecurityConfig{SessionSecret: []byte("0123456789abcdef0123456789abcdef")},
		config.AuthConfig{SessionTTL: time.Hour, CookieSecure: false},
	)
}

func TestNewSessionManager_PanicsOnShortSecret(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic on short session secret")
		}
	}()
	_ = NewSessionManager(config.SecurityConfig{SessionSecret: []byte("short")}, config.AuthConfig{})
}

func TestSessionManager_IssueAndRead(t *testing.T) {
	sm := newTestSessionManager()
	userID := uuid.New()

	rr := httptest.NewRecorder()
	if err := sm.IssueSession(rr, userID); err != nil {
		t.Fatalf("IssueSession failed: %v", err)
	}

	cookies := rr.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("expected 1 cookie, got %d", len(cookies))
	}
	if !cookies[0].HttpOnly || cookies[0].Name != SessionCookieName {
		t.Fatalf("unexpected cookie attributes: %+v", cookies[0])
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(cookies[0])

	gotID, err := sm.ReadSession(req)
	if err != nil {
		t.Fatalf("ReadSession failed: %v", err)
	}
	if gotID != userID {
		t.Fatalf("expected user ID %s, got %s", userID, gotID)
	}
}

func TestSessionManager_RejectsTamperedCookie(t *testing.T) {
	sm := newTestSessionManager()
	rr := httptest.NewRecorder()
	if err := sm.IssueSession(rr, uuid.New()); err != nil {
		t.Fatalf("IssueSession failed: %v", err)
	}

	c := rr.Result().Cookies()[0]
	parts := strings.Split(c.Value, ".")
	c.Value = parts[0] + ".tamperedsignature"

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(c)

	if _, err := sm.ReadSession(req); err == nil {
		t.Fatal("expected tampered cookie to be rejected")
	}
}

func TestSessionManager_RejectsExpiredCookie(t *testing.T) {
	sm := newTestSessionManager()
	now := time.Now().UTC()
	sm.now = func() time.Time { return now }

	rr := httptest.NewRecorder()
	if err := sm.IssueSession(rr, uuid.New()); err != nil {
		t.Fatalf("IssueSession failed: %v", err)
	}

	sm.now = func() time.Time { return now.Add(2 * time.Hour) }

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(rr.Result().Cookies()[0])

	if _, err := sm.ReadSession(req); err != ErrExpiredSession {
		t.Fatalf("expected ErrExpiredSession, got %v", err)
	}
}

func TestSessionManager_OAuthStateLifecycle(t *testing.T) {
	sm := newTestSessionManager()

	loginRR := httptest.NewRecorder()
	state, err := sm.IssueOAuthState(loginRR)
	if err != nil {
		t.Fatalf("IssueOAuthState failed: %v", err)
	}
	if state == "" {
		t.Fatal("expected non-empty state")
	}

	callbackReq := httptest.NewRequest(http.MethodGet, "/callback", nil)
	callbackReq.AddCookie(loginRR.Result().Cookies()[0])

	verifyRR := httptest.NewRecorder()
	if err := sm.VerifyOAuthState(verifyRR, callbackReq, state); err != nil {
		t.Fatalf("VerifyOAuthState failed: %v", err)
	}

	// Mismatched state must fail.
	mismatchRR := httptest.NewRecorder()
	if err := sm.VerifyOAuthState(mismatchRR, callbackReq, "wrong-state"); err == nil {
		t.Fatal("expected VerifyOAuthState to reject mismatched state")
	}
}
