package app

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestVersionStatus(t *testing.T) {
	for _, c := range [][3]string{
		{"0.0.1", "v0.0.1", "ok"}, {"0.0.1", "v0.0.2", "new"}, {"0.9.0", "v0.10.0", "new"}, {"0.10.0", "v0.9.9", "ok"},
		{"1.0.0", "v0.9.9", "ok"}, {"dev", "v0.0.1", "dev"},
	} {
		if got := versionStatus(c[0], c[1]); got != c[2] {
			t.Errorf("%s against %s: %s, want %s", c[0], c[1], got, c[2])
		}
	}
}

func TestCheckUpdate(t *testing.T) {
	asked, code, body := 0, 200, `{"tag_name":"v1.2.3"}`
	gh := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		asked++
		rw.WriteHeader(code)
		rw.Write([]byte(body))
	}))
	defer gh.Close()
	cfg, _, _ := start(t)
	s := NewService(cfg)
	s.updates.api = gh.URL
	for _, fresh := range []bool{false, false, true} {
		u, err := s.checkUpdate(t.Context(), fresh)
		if err != nil || u.Latest != "v1.2.3" || u.Status != "dev" || u.URL != repoURL+"/releases/tag/v1.2.3" {
			t.Fatal(u, err)
		}
	}
	if asked != 2 {
		t.Errorf("asked GitHub %d times, want 2", asked)
	}
	code = 404
	if _, err := s.checkUpdate(t.Context(), true); err == nil {
		t.Error("HTTP 404 passed for a release")
	}
	code, body = 200, `{"tag_name":"../evil"}`
	if _, err := s.checkUpdate(t.Context(), true); err == nil {
		t.Error("an odd tag was accepted")
	}
}
