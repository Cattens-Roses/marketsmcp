package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestOptionsAndLogs(t *testing.T) {
	t.Parallel()
	cfg, password, srv := start(t)
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar}
	do := func(method, path, body string, want int) string {
		t.Helper()
		r, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		res, err := browser.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != want {
			t.Errorf("%s %s: HTTP %d, want %d: %s", path, body, res.StatusCode, want, b)
		}
		return string(b)
	}
	do("GET", "/api/logs", "", 401)
	do("GET", "/api/logs/download", "", 401)
	do("POST", "/api/proxy/test", `{"proxy":""}`, 401)
	do("POST", "/api/login", `{"password":"nope"}`, 401)
	do("POST", "/api/login", `{"password":"`+password+`"}`, 200)

	do("POST", "/api/settings", `{"proxy":"http://bob:s3cret@10.0.0.1:3128","log_file":true,"exclude_words":[" etui ","","etui"]}`, 200)
	if s := cfg.get(); s.CacheSeconds != 300 || !s.LogFile || len(s.ExcludeWords) != 1 || s.ExcludeWords[0] != "etui" {
		t.Errorf("%+v", s.options)
	}
	if st := do("GET", "/api/state", "", 200); strings.Contains(st, "s3cret") || !strings.Contains(st, "bob:xxxxx@10.0.0.1") {
		t.Error("the proxy password is not masked in", st)
	}
	// Sending the masked address back keeps the password, but not for another host.
	do("POST", "/api/settings", `{"proxy":"http://bob:xxxxx@10.0.0.1:3128","timeout_seconds":20}`, 200)
	do("POST", "/api/settings", `{"proxy":"http://bob:xxxxx@evil.example:3128"}`, 400)
	if s := cfg.get(); s.Proxy != "http://bob:s3cret@10.0.0.1:3128" || s.TimeoutSeconds != 20 {
		t.Errorf("%+v", s.options)
	}
	for _, bad := range []string{`{"proxy":"ftp://x:1"}`, `{"proxy":"10.0.0.1:3128"}`, `{"timeout_seconds":0}`, `{"default_limit":61}`, `{"log_level":"loud"}`, `{"session_hours":0}`} {
		do("POST", "/api/settings", bad, 400)
	}

	connect(srv.URL, "wrong")
	connect(srv.URL, "wrong")
	log := do("GET", "/api/logs", "", 200)
	for _, want := range []string{"login_failed", `"login"`, "settings", "token_rejected"} {
		if !strings.Contains(log, want) {
			t.Errorf("no %s in %s", want, log)
		}
	}
	if strings.Count(log, "token_rejected") != 1 {
		t.Error("repeated wrong tokens flood the log")
	}
	file := filepath.Join(filepath.Dir(cfg.path), "marketsmcp.log")
	raw, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(raw), "token_rejected") {
		t.Fatal(string(raw), err)
	}
	if strings.Contains(string(raw)+log, "s3cret") || strings.Contains(string(raw)+log, cfg.get().MCPToken) {
		t.Error("a secret reached the log")
	}
	if n, _ := newLogger(cfg).recent(); len(n) == 0 {
		t.Error("the log file is not read back after a restart")
	}
	if do("GET", "/api/logs/download", "", 200) != string(raw) {
		t.Error("the download differs from the file")
	}
	do("POST", "/api/logs/clear", "{}", 200)
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Error("the log file was not removed", err)
	}
	do("POST", "/api/settings", `{"log_level":"off","proxy":""}`, 200)
	do("POST", "/api/logs/clear", "{}", 200)
	do("POST", "/api/marketplace", `{"id":"olx.ro","enabled":true}`, 200)
	if log := do("GET", "/api/logs", "", 200); !strings.Contains(log, `"entries":[]`) || cfg.get().Proxy != "" {
		t.Error("logged while off:", log)
	}
}

func TestProxyIsUsed(t *testing.T) {
	t.Parallel()
	asked := make(chan string, 10)
	proxy := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		asked <- r.Method + " " + r.Host + " " + r.Header.Get("Proxy-Authorization")
		rw.WriteHeader(http.StatusForbidden)
	}))
	defer proxy.Close()
	cfg, _, _ := start(t)
	svc := NewService(cfg)
	if err := cfg.update(func(s *settings) { s.Proxy = strings.Replace(proxy.URL, "http://", "http://bob:pw@", 1) }); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.search(t.Context(), SearchIn{Query: "x", Marketplaces: []string{"olx.pl"}}); err == nil {
		t.Fatal("the search bypassed the proxy")
	} else if strings.Contains(err.Error(), "pw") {
		t.Error("the error reveals the password:", err)
	}
	select {
	case got := <-asked:
		if got != "CONNECT www.olx.pl:443 Basic Ym9iOnB3" {
			t.Error(got)
		}
	default:
		t.Fatal("the proxy was not contacted")
	}
}

// Every language must have every text, with the same placeholders.
func TestTranslations(t *testing.T) {
	t.Parallel()
	load := func(name string) map[string]string {
		raw, err := webFiles.ReadFile("web/lang/" + name)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]string{}
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(name, err)
		}
		return m
	}
	en := load("en.json")
	files, _ := webFiles.ReadDir("web/lang")
	holes := regexp.MustCompile(`\{\d\}`)
	set := func(s string) map[string]bool {
		m := map[string]bool{}
		for _, h := range holes.FindAllString(s, -1) {
			m[h] = true
		}
		return m
	}
	for _, f := range files {
		m := load(f.Name())
		if len(m) != len(en) {
			t.Errorf("%s has %d texts, en.json has %d", f.Name(), len(m), len(en))
		}
		for k, v := range en {
			a, b := set(v), set(m[k])
			if m[k] == "" || len(a) != len(b) {
				t.Errorf("%s: %s is missing or has other placeholders", f.Name(), k)
			}
			for h := range a {
				if !b[h] {
					t.Errorf("%s: %s lacks %s", f.Name(), k, h)
				}
			}
		}
	}
	js, _ := webFiles.ReadFile("web/app.js")
	html, _ := webFiles.ReadFile("web/index.html")
	used := regexp.MustCompile(`\btr\('([\w.]+)'[,)]|,'([a-z]\.[a-z]+)'\]|data-(?:t|label)="([\w.]+)"`)
	for _, m := range used.FindAllStringSubmatch(string(js)+string(html), -1) {
		if k := m[1] + m[2] + m[3]; en[k] == "" {
			t.Errorf("the panel uses %q, which has no translation", k)
		}
	}
}
