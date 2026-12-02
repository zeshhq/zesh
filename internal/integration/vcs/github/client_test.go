package github

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zeshhq/zesh/internal/integration/credential"
	"github.com/zeshhq/zesh/internal/integration/vcs"
)

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func newMockGitHubHTTPClient(handler http.HandlerFunc) *http.Client {
	return &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			handler(rec, req)
			return rec.Result(), nil
		}),
	}
}

func generateTestRSAKeyPEM(t *testing.T) (*rsa.PrivateKey, []byte) {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa.GenerateKey failed: %v", err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(priv),
	})
	return priv, pemBytes
}

func TestSignAppJWT_VerifiableSignatureAndClaims(t *testing.T) {
	priv, pemBytes := generateTestRSAKeyPEM(t)
	parsed, err := ParseRSAPrivateKey(pemBytes)
	if err != nil {
		t.Fatalf("ParseRSAPrivateKey failed: %v", err)
	}

	now := time.Unix(1700000000, 0).UTC()
	jwtStr, err := SignAppJWT(98765, parsed, now)
	if err != nil {
		t.Fatalf("SignAppJWT failed: %v", err)
	}

	parts := strings.Split(jwtStr, ".")
	if len(parts) != 3 {
		t.Fatalf("expected 3 JWT segments, got %d", len(parts))
	}

	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatalf("decode signature failed: %v", err)
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(&priv.PublicKey, crypto.SHA256, digest[:], sig); err != nil {
		t.Fatalf("JWT RS256 signature verification failed: %v", err)
	}

	payloadJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decode payload failed: %v", err)
	}
	var claims struct {
		Iat int64  `json:"iat"`
		Exp int64  `json:"exp"`
		Iss string `json:"iss"`
	}
	if err := json.Unmarshal(payloadJSON, &claims); err != nil {
		t.Fatalf("unmarshal claims failed: %v", err)
	}
	if claims.Iss != "98765" || claims.Iat != now.Unix()-60 || claims.Exp != now.Unix()+600 {
		t.Fatalf("unexpected JWT claims: %+v", claims)
	}
}

func TestClient_PAT_CloneAuthAndCreatePR(t *testing.T) {
	ctx := context.Background()
	var gotAuthHeader string
	var gotPRPayload map[string]any

	hc := newMockGitHubHTTPClient(func(w http.ResponseWriter, r *http.Request) {
		gotAuthHeader = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/zeshhq/demo":
			_, _ = w.Write([]byte(`{"default_branch":"main"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/zeshhq/demo/pulls":
			if err := json.NewDecoder(r.Body).Decode(&gotPRPayload); err != nil {
				t.Fatalf("decode PR payload: %v", err)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"number":42,"url":"https://api.github.com/repos/zeshhq/demo/pulls/42","html_url":"https://github.com/zeshhq/demo/pull/42","state":"open","draft":true}`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	})

	resolver := &credential.MockResolver{
		ResolveOrgGitHubFunc: func(context.Context) (*credential.GitHubCredential, error) {
			return &credential.GitHubCredential{
				Method: credential.GitHubAuthPAT,
				Token:  "ghp_org_pat_secret",
			}, nil
		},
	}

	client := NewClient(resolver, WithBaseURL("https://mock.github.local"), WithHTTPClient(hc))

	auth, err := client.GetCloneAuth(ctx, "zeshhq/demo")
	if err != nil {
		t.Fatalf("GetCloneAuth failed: %v", err)
	}
	if auth.CloneURL != "https://github.com/zeshhq/demo.git" || auth.Username != "x-access-token" || auth.Token != "ghp_org_pat_secret" {
		t.Fatalf("unexpected CloneAuth: %+v", auth)
	}

	pr, err := client.CreatePullRequest(ctx, vcs.PRRequest{
		RepoFullName: "zeshhq/demo",
		Title:        "fix: resolve nil pointer",
		Body:         "Fixed the bug in handler.",
		HeadBranch:   "zesh/fix-12",
		Draft:        true,
		IssueNumber:  12,
	})
	if err != nil {
		t.Fatalf("CreatePullRequest failed: %v", err)
	}

	if gotAuthHeader != "Bearer ghp_org_pat_secret" {
		t.Fatalf("unexpected Authorization header: %q", gotAuthHeader)
	}
	if pr.Number != 42 || !pr.Draft || pr.HTMLURL != "https://github.com/zeshhq/demo/pull/42" {
		t.Fatalf("unexpected PRDetails: %+v", pr)
	}
	if gotPRPayload["base"] != "main" || gotPRPayload["head"] != "zesh/fix-12" {
		t.Fatalf("unexpected PR branches: %+v", gotPRPayload)
	}
	if !strings.Contains(gotPRPayload["body"].(string), "Closes #12") {
		t.Fatalf("expected PR body to link issue #12, got %q", gotPRPayload["body"])
	}
}

func TestClient_GitHubApp_InstallationTokenExchangeAndCaching(t *testing.T) {
	ctx := context.Background()
	_, pemBytes := generateTestRSAKeyPEM(t)

	var tokenRequests atomic.Int32
	currentTime := time.Unix(1700000000, 0).UTC()

	hc := newMockGitHubHTTPClient(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/app/installations/555/access_tokens":
			auth := r.Header.Get("Authorization")
			if !strings.HasPrefix(auth, "Bearer ") || strings.Count(auth, ".") != 2 {
				t.Fatalf("expected Bearer JWT on installation token request, got %q", auth)
			}
			n := tokenRequests.Add(1)
			w.WriteHeader(http.StatusCreated)
			exp := currentTime.Add(1 * time.Hour).Format(time.RFC3339)
			_, _ = w.Write([]byte(`{"token":"ghs_install_tok_` + string(rune('0'+n)) + `","expires_at":"` + exp + `"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/repos/zeshhq/demo/contents/README.md":
			if r.Header.Get("Authorization") != "Bearer ghs_install_tok_1" {
				t.Fatalf("expected installation token on contents call, got %q", r.Header.Get("Authorization"))
			}
			encoded := base64.StdEncoding.EncodeToString([]byte("# Hello Zesh\n"))
			_, _ = w.Write([]byte(`{"type":"file","encoding":"base64","content":"` + encoded + `"}`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	})

	resolver := &credential.MockResolver{
		ResolveOrgGitHubFunc: func(context.Context) (*credential.GitHubCredential, error) {
			return &credential.GitHubCredential{
				Method:         credential.GitHubAuthApp,
				AppID:          101,
				InstallationID: 555,
				PrivateKeyPEM:  pemBytes,
			}, nil
		},
	}

	client := NewClient(
		resolver,
		WithBaseURL("https://mock.github.local"),
		WithHTTPClient(hc),
		WithClock(func() time.Time { return currentTime }),
	)

	auth1, err := client.GetCloneAuth(ctx, "zeshhq/demo")
	if err != nil {
		t.Fatalf("first GetCloneAuth failed: %v", err)
	}
	if auth1.Token != "ghs_install_tok_1" {
		t.Fatalf("got token %q, want ghs_install_tok_1", auth1.Token)
	}

	// Second call within expiry reuses cached installation token without hitting /access_tokens.
	content, err := client.GetFileContents(ctx, "zeshhq/demo", "main", "README.md")
	if err != nil {
		t.Fatalf("GetFileContents failed: %v", err)
	}
	if string(content) != "# Hello Zesh\n" {
		t.Fatalf("unexpected file contents: %q", string(content))
	}
	if tokenRequests.Load() != 1 {
		t.Fatalf("expected cached token reuse (1 exchange call), got %d", tokenRequests.Load())
	}

	// Advance clock past refresh margin -> refreshes token.
	currentTime = currentTime.Add(59 * time.Minute)
	auth2, err := client.GetCloneAuth(ctx, "zeshhq/demo")
	if err != nil {
		t.Fatalf("refreshed GetCloneAuth failed: %v", err)
	}
	if auth2.Token != "ghs_install_tok_2" || tokenRequests.Load() != 2 {
		t.Fatalf("expected refreshed token on second call, got %q (calls=%d)", auth2.Token, tokenRequests.Load())
	}
}

func TestClient_ValidationErrors(t *testing.T) {
	ctx := context.Background()
	client := NewClient(&credential.MockResolver{})

	if _, err := client.GetCloneAuth(ctx, "invalid-slug"); !errors.Is(err, vcs.ErrInvalidRepo) {
		t.Fatalf("expected ErrInvalidRepo, got %v", err)
	}
	if _, err := client.CreatePullRequest(ctx, vcs.PRRequest{RepoFullName: "org/repo", Title: "", HeadBranch: "b"}); !errors.Is(err, vcs.ErrInvalidPRRequest) {
		t.Fatalf("expected ErrInvalidPRRequest for empty title, got %v", err)
	}
	if _, err := client.CreatePullRequest(ctx, vcs.PRRequest{RepoFullName: "org/repo", Title: "t", HeadBranch: ""}); !errors.Is(err, vcs.ErrInvalidPRRequest) {
		t.Fatalf("expected ErrInvalidPRRequest for empty head, got %v", err)
	}
}
