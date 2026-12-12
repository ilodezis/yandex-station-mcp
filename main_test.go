package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/ilodezis/yandex-station-mcp/internal/station"
)

func setOAuthEnv(t *testing.T, vals map[string]string) {
	t.Helper()
	for _, k := range []string{"OAUTH_PASSWORD", "OAUTH_TOKEN_SECRET", "OAUTH_CLIENT_SECRET", "OAUTH_CLIENT_ID", "OAUTH_REDIRECT_URIS", "OAUTH_TOKEN_TTL_DAYS", "PUBLIC_URL"} {
		t.Setenv(k, vals[k])
	}
}

func TestOAuthStaysOffWithoutConfig(t *testing.T) {
	setOAuthEnv(t, nil)
	g, err := oauthFromEnv()
	if err != nil || g != nil {
		t.Errorf("got %v, %v; want off without error (existing deployments have no OAuth vars)", g, err)
	}
}

func TestPartialOAuthConfigIsAnErrorNotSilentlyOff(t *testing.T) {
	setOAuthEnv(t, map[string]string{"OAUTH_PASSWORD": "owner-password-123"})
	if _, err := oauthFromEnv(); err == nil {
		t.Error("a half-configured gate must fail startup, not run without OAuth")
	}
}

func TestFullOAuthConfigTurnsItOn(t *testing.T) {
	setOAuthEnv(t, map[string]string{
		"OAUTH_PASSWORD":      "owner-password-123",
		"OAUTH_TOKEN_SECRET":  "token-secret-token-secret-token-secret-0123",
		"OAUTH_CLIENT_SECRET": "client-secret-client-secret-01",
		"PUBLIC_URL":          "https://station.example.com",
	})
	g, err := oauthFromEnv()
	if err != nil || g == nil {
		t.Fatalf("got %v, %v", g, err)
	}
}

func TestBadTTLIsAnError(t *testing.T) {
	setOAuthEnv(t, map[string]string{
		"OAUTH_PASSWORD":       "owner-password-123",
		"OAUTH_TOKEN_SECRET":   "token-secret-token-secret-token-secret-0123",
		"OAUTH_CLIENT_SECRET":  "client-secret-client-secret-01",
		"OAUTH_TOKEN_TTL_DAYS": "soon",
	})
	if _, err := oauthFromEnv(); err == nil {
		t.Error("non-numeric TTL accepted")
	}
}

func TestBuildStationBackendSelection(t *testing.T) {
	cfg := station.DefaultConfig()

	// Unknown backend
	t.Setenv("STATION_BACKEND", "invalid_backend")
	if _, err := buildStation(cfg); err == nil || !strings.Contains(err.Error(), "unknown STATION_BACKEND") {
		t.Errorf("expected error on unknown backend, got %v", err)
	}

	// Luna backend
	t.Setenv("STATION_BACKEND", "luna")
	t.Setenv("LUNA_ADDR", "http://127.0.0.1:8099")
	st, err := buildStation(cfg)
	if err != nil {
		t.Fatalf("luna buildStation error: %v", err)
	}
	if _, ok := st.Backend().(*station.LunaBackend); !ok {
		t.Errorf("backend is %T, want *station.LunaBackend", st.Backend())
	}

	// SSH backend with missing key fails
	t.Setenv("STATION_BACKEND", "ssh")
	t.Setenv("STATION_KEY_FILE", "/nonexistent/key/file")
	t.Setenv("STATION_HOST_KEY", "SHA256:dummy")
	if _, err := buildStation(cfg); err == nil {
		t.Error("ssh buildStation with missing key must fail")
	}
}

func TestOAuthRedirectURIsEnv(t *testing.T) {
	chatgptCB := "https://chatgpt.com/connector/oauth/test123"
	setOAuthEnv(t, map[string]string{
		"OAUTH_PASSWORD":      "owner-password-123",
		"OAUTH_TOKEN_SECRET":  "token-secret-token-secret-token-secret-0123",
		"OAUTH_CLIENT_SECRET": "client-secret-client-secret-01",
		"OAUTH_REDIRECT_URIS": "https://claude.ai/api/mcp/auth_callback, " + chatgptCB,
	})
	g, err := oauthFromEnv()
	if err != nil || g == nil {
		t.Fatalf("got %v, %v", g, err)
	}
	mux := http.NewServeMux()
	g.Register(mux)

	for _, tc := range []struct {
		uri  string
		want int
	}{
		{"https://claude.ai/api/mcp/auth_callback", http.StatusOK},
		{chatgptCB, http.StatusOK},
		{"https://evil.example/cb", http.StatusBadRequest},
	} {
		q := url.Values{
			"response_type":         {"code"},
			"client_id":             {"station-claude-connector"},
			"redirect_uri":          {tc.uri},
			"code_challenge":        {"dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"},
			"code_challenge_method": {"S256"},
		}
		req := httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+q.Encode(), nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("redirect_uri=%q: status = %d, want %d", tc.uri, rec.Code, tc.want)
		}
	}
}
