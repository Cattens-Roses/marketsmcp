package app

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type bearerTransport string

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

func start(t *testing.T) (*Config, string, *httptest.Server) {
	t.Helper()
	cfg, password, err := OpenConfig(t.TempDir(), false)
	if err != nil || password == "" {
		t.Fatal(password, err)
	}
	srv := httptest.NewServer(NewService(cfg).Handler())
	t.Cleanup(srv.Close)
	return cfg, password, srv
}

func connect(url, token string) (*mcp.ClientSession, error) {
	c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	return c.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: url + "/mcp", HTTPClient: &http.Client{Transport: bearerTransport(token)}, MaxRetries: -1}, nil)
}

func TestMCP(t *testing.T) {
	t.Parallel()
	cfg, _, srv := start(t)
	if _, err := connect(srv.URL, "wrong"); err == nil {
		t.Fatal("a wrong token was accepted")
	}
	s, err := connect(srv.URL, cfg.get().MCPToken)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	tools, err := s.ListTools(context.Background(), nil)
	if err != nil || len(tools.Tools) != 3 {
		t.Fatal(tools, err)
	}
	for name, c := range map[string]struct {
		tool, want string
		args       map[string]any
	}{
		"list":     {"list_marketplaces", "allegrolokalnie.pl", map[string]any{}},
		"disabled": {"search_listings", "olx.ro is disabled", map[string]any{"query": "x", "marketplaces": []string{"olx.ro"}}},
		"unknown":  {"search_listings", "unknown marketplace", map[string]any{"query": "x", "marketplaces": []string{"ebay"}}},
		"empty":    {"search_listings", "letters or digits", map[string]any{"query": " !! "}},
		"range":    {"search_listings", "greater than max_price", map[string]any{"query": "x", "min_price": 5, "max_price": 1}},
		"foreign":  {"get_listing", "supported marketplace", map[string]any{"url": "https://example.com/oferta/x"}},
		"internal": {"get_listing", "full https://", map[string]any{"url": "http://192.168.0.1/oferta/x"}},
	} {
		r, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: c.tool, Arguments: c.args})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := r.Content[0].(*mcp.TextContent).Text; !strings.Contains(got, c.want) || r.IsError != (name != "list") {
			t.Errorf("%s: isError=%v %s", name, r.IsError, got)
		}
	}
}

func TestPanel(t *testing.T) {
	t.Parallel()
	cfg, password, srv := start(t)
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar}
	do := func(method, path, body, origin string) int {
		t.Helper()
		r, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		res, err := browser.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	expect := func(want, got int, what string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: HTTP %d, want %d", what, got, want)
		}
	}
	expect(200, do("GET", "/", "", ""), "page")
	expect(200, do("GET", "/healthz", "", ""), "health")
	expect(401, do("GET", "/api/state", "", ""), "state without login")
	expect(401, do("POST", "/api/token/rotate", "{}", ""), "rotate without login")
	expect(401, do("POST", "/api/login", `{"password":"nope"}`, ""), "wrong password")
	expect(200, do("POST", "/api/login", `{"password":"`+password+`"}`, ""), "login")
	expect(200, do("GET", "/api/state", "", ""), "state")
	expect(403, do("POST", "/api/token/rotate", "{}", "https://evil.example"), "cross-site request")

	old := cfg.get().MCPToken
	expect(200, do("POST", "/api/token/rotate", "{}", srv.URL), "rotate")
	if cfg.checkToken(old) {
		t.Error("the old token still works")
	}
	expect(200, do("POST", "/api/marketplace", `{"id":"olx.ro","enabled":true}`, ""), "enable")
	expect(400, do("POST", "/api/marketplace", `{"id":"nope","enabled":true}`, ""), "unknown marketplace")
	expect(400, do("POST", "/api/settings", `{"cache_seconds":1,"delay_millis":0}`, ""), "no delay")
	expect(200, do("POST", "/api/settings", `{"cache_seconds":60,"delay_millis":500}`, ""), "settings")
	expect(403, do("POST", "/api/password", `{"current":"nope","new":"long enough 1"}`, ""), "password with wrong current")
	expect(200, do("POST", "/api/password", `{"current":"`+password+`","new":"long enough 1"}`, ""), "password")
	expect(200, do("GET", "/api/state", "", ""), "still logged in")

	again, generated, err := OpenConfig(strings.TrimSuffix(cfg.path, "config.json"), false)
	if err != nil || generated != "" {
		t.Fatal(generated, err)
	}
	if s := again.get(); !s.Enabled["olx.ro"] || s.DelayMillis != 500 || !again.checkPassword("long enough 1") {
		t.Errorf("settings were not saved: %+v", s)
	}
	expect(200, do("POST", "/api/logout", "{}", ""), "logout")
	expect(401, do("GET", "/api/state", "", ""), "state after logout")
	for range 10 {
		do("POST", "/api/login", `{"password":"nope"}`, "")
	}
	expect(429, do("POST", "/api/login", `{"password":"long enough 1"}`, ""), "login while throttled")
}
