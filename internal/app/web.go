package app

import (
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"marketsmcp/internal/market"
)

//go:embed web
var webFiles embed.FS

const (
	cookieName = "marketsmcp_session"
)

type web struct {
	*Service
	mu       sync.Mutex
	sessions map[string]time.Time
	failures []time.Time
	rejected time.Time // when a wrong MCP token was last logged
}

// Handler serves the panel at /, its API under /api/ and MCP at /mcp.
func (s *Service) Handler() http.Handler {
	w := &web{Service: s, sessions: map[string]time.Time{}}
	mux := http.NewServeMux()

	srv := s.MCPServer("http")
	mux.Handle("/mcp", w.bearer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{
		Stateless: true,
		// The SDK rejects proxied requests to protect servers without a login.
		// Every request here needs the token, which a rebinding page cannot have.
		DisableLocalhostProtection: true,
	})))

	mux.HandleFunc("GET /healthz", func(rw http.ResponseWriter, _ *http.Request) { rw.Write([]byte("ok\n")) })
	files, _ := fs.Sub(webFiles, "web")
	mux.Handle("/", http.FileServerFS(files))

	api := http.NewServeMux()
	api.HandleFunc("POST /api/login", w.login)
	private := func(pattern string, h http.HandlerFunc) {
		api.HandleFunc(pattern, func(rw http.ResponseWriter, r *http.Request) {
			if !w.loggedIn(r) {
				fail(rw, http.StatusUnauthorized, "login", "log in first")
				return
			}
			h(rw, r)
		})
	}
	private("POST /api/logout", w.logout)
	private("GET /api/state", w.state)
	private("POST /api/marketplace", w.setMarketplace)
	private("POST /api/settings", w.setSettings)
	private("POST /api/token/rotate", w.rotate)
	private("POST /api/password", w.setPassword)
	private("POST /api/cache/clear", func(rw http.ResponseWriter, _ *http.Request) { s.clearCache(); reply(rw, struct{}{}) })
	private("POST /api/search", w.trySearch)
	private("POST /api/proxy/test", w.testProxy)
	private("POST /api/update", w.update)
	private("GET /api/logs", w.logs)
	private("GET /api/logs/download", w.downloadLogs)
	private("POST /api/logs/clear", w.clearLogs)
	mux.Handle("/api/", http.NewCrossOriginProtection().Handler(api))

	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		h := rw.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' https://fonts.googleapis.com; font-src https://fonts.gstatic.com; connect-src 'self'; img-src 'self' data:; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		mux.ServeHTTP(rw, r)
	})
}

func (w *web) bearer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		if !strings.EqualFold(scheme, "Bearer") || !w.cfg.checkToken(strings.TrimSpace(token)) {
			w.logRejected(r)
			rw.Header().Set("WWW-Authenticate", "Bearer")
			fail(rw, http.StatusUnauthorized, "token", "missing or wrong bearer token; copy it from the web panel")
			return
		}
		next.ServeHTTP(rw, r)
	})
}

// logRejected notes at most one wrong token per ten seconds, so that a client
// stuck in a retry loop cannot push everything else out of the log.
func (w *web) logRejected(r *http.Request) {
	w.mu.Lock()
	skip := time.Since(w.rejected) < 10*time.Second
	if !skip {
		w.rejected = time.Now()
	}
	w.mu.Unlock()
	if !skip {
		w.audit(r, "warn", "token_rejected", "", "")
	}
}

// audit logs a panel or access event with the address it came from.
func (w *web) audit(r *http.Request, level, event, target, detail string) {
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	w.log.add(entry{Level: level, Event: event, Source: ip, Target: target, Detail: detail})
}

func reply(rw http.ResponseWriter, v any) {
	rw.Header().Set("Content-Type", "application/json")
	rw.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(rw).Encode(v)
}

// fail answers with an English message and a reason code the panel translates.
func fail(rw http.ResponseWriter, code int, reason, msg string) {
	rw.Header().Set("Content-Type", "application/json")
	rw.WriteHeader(code)
	json.NewEncoder(rw).Encode(map[string]string{"error": msg, "code": reason})
}

func read[T any](rw http.ResponseWriter, r *http.Request) (T, bool) {
	var v T
	ok := readInto(rw, r, &v)
	return v, ok
}

// readInto leaves the fields that the request does not mention as they are.
func readInto(rw http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 64<<10))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		fail(rw, http.StatusBadRequest, "request", err.Error())
		return false
	}
	return true
}

// saved replies with success, or reports that the settings file is not writable.
func saved(rw http.ResponseWriter, err error) {
	if err != nil {
		fail(rw, http.StatusInternalServerError, "save", err.Error())
		return
	}
	reply(rw, struct{}{})
}

func (w *web) loggedIn(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	exp, ok := w.sessions[c.Value]
	return ok && time.Now().Before(exp)
}

func (w *web) startSession(rw http.ResponseWriter, r *http.Request) {
	id, ttl := randomHex(32), time.Duration(w.cfg.get().SessionHours)*time.Hour
	w.mu.Lock()
	for k, exp := range w.sessions {
		if time.Now().After(exp) {
			delete(w.sessions, k)
		}
	}
	w.sessions[id] = time.Now().Add(ttl)
	w.mu.Unlock()
	http.SetCookie(rw, &http.Cookie{Name: cookieName, Value: id, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", MaxAge: int(ttl.Seconds())})
}

// attempt allows ten wrong passwords a minute across all clients.
func (w *web) attempt() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.failures = slices.DeleteFunc(w.failures, func(t time.Time) bool { return time.Since(t) > time.Minute })
	if len(w.failures) >= 10 {
		return false
	}
	w.failures = append(w.failures, time.Now()) // taken back on success
	return true
}

func (w *web) login(rw http.ResponseWriter, r *http.Request) {
	in, ok := read[struct{ Password string }](rw, r)
	if !ok {
		return
	}
	if !w.attempt() {
		fail(rw, http.StatusTooManyRequests, "throttled", "too many wrong passwords; wait a minute")
		return
	}
	if !w.cfg.checkPassword(in.Password) {
		w.audit(r, "warn", "login_failed", "", "")
		fail(rw, http.StatusUnauthorized, "password", "wrong password")
		return
	}
	w.mu.Lock()
	w.failures = nil
	w.mu.Unlock()
	w.audit(r, "info", "login", "", "")
	w.startSession(rw, r)
	reply(rw, struct{}{})
}

func (w *web) logout(rw http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		w.mu.Lock()
		delete(w.sessions, c.Value)
		w.mu.Unlock()
	}
	http.SetCookie(rw, &http.Cookie{Name: cookieName, Path: "/", MaxAge: -1})
	reply(rw, struct{}{})
}

type providerState struct {
	MarketplaceInfo
	providerStats
}

func (w *web) state(rw http.ResponseWriter, _ *http.Request) {
	cfg := w.cfg.get()
	cfg.Proxy = redacted(cfg.Proxy)
	infos := w.list().Marketplaces
	w.Service.mu.Lock()
	ps := []providerState{}
	for _, i := range infos {
		p := providerState{MarketplaceInfo: i}
		if st := w.stats[i.ID]; st != nil {
			p.providerStats = *st
		}
		ps = append(ps, p)
	}
	calls := slices.Clone(w.calls)
	cacheSize := len(w.cache)
	w.Service.mu.Unlock()
	slices.Reverse(calls)
	if calls == nil {
		calls = []call{}
	}
	reply(rw, map[string]any{
		"version": Version, "started": w.started, "marketplaces": ps, "calls": calls,
		"token": cfg.MCPToken, "options": cfg.options, "cache_entries": cacheSize,
	})
}

func (w *web) setMarketplace(rw http.ResponseWriter, r *http.Request) {
	in, ok := read[struct {
		ID      string
		Enabled bool
	}](rw, r)
	if !ok {
		return
	}
	if !slices.ContainsFunc(w.list().Marketplaces, func(m MarketplaceInfo) bool { return m.ID == in.ID }) {
		fail(rw, http.StatusBadRequest, "request", "unknown marketplace")
		return
	}
	err := w.cfg.update(func(s *settings) { s.Enabled[in.ID] = in.Enabled })
	if err == nil {
		event := "market_off"
		if in.Enabled {
			event = "market_on"
		}
		w.audit(r, "info", event, in.ID, "")
	}
	saved(rw, err)
}

// setSettings changes only the options present in the request.
func (w *web) setSettings(rw http.ResponseWriter, r *http.Request) {
	old := w.cfg.get().options
	in := old
	in.Proxy, in.ExcludeWords = redacted(old.Proxy), slices.Clone(old.ExcludeWords)
	if !readInto(rw, r, &in) {
		return
	}
	var err error
	if in.Proxy, err = unredact(in.Proxy, old.Proxy); err == nil {
		err = in.normalize()
	}
	if err != nil {
		fail(rw, http.StatusBadRequest, "invalid", err.Error())
		return
	}
	if in.LogLevel == "off" { // the last thing a log being switched off should say
		w.audit(r, "info", "settings", "", "")
	}
	err = w.cfg.update(func(s *settings) { s.options = in })
	if err == nil && in.LogLevel != "off" {
		w.audit(r, "info", "settings", "", "")
	}
	saved(rw, err)
}

// testProxy tries an address before it is saved, against a site this server uses anyway.
func (w *web) testProxy(rw http.ResponseWriter, r *http.Request) {
	in, ok := read[struct{ Proxy string }](rw, r)
	if !ok {
		return
	}
	raw, err := unredact(in.Proxy, w.cfg.get().Proxy)
	proxy, perr := parseProxy(raw)
	if err = errors.Join(err, perr); err != nil {
		fail(rw, http.StatusBadRequest, "invalid", err.Error())
		return
	}
	start := time.Now()
	if err := market.CheckProxy(r.Context(), proxy); err != nil {
		fail(rw, http.StatusBadGateway, "proxy", err.Error())
		return
	}
	reply(rw, map[string]int64{"ms": time.Since(start).Milliseconds()})
}

// update tells whether a newer release exists.
func (w *web) update(rw http.ResponseWriter, r *http.Request) {
	in, ok := read[struct{ Fresh bool }](rw, r)
	if !ok {
		return
	}
	u, err := w.checkUpdate(r.Context(), in.Fresh)
	if err != nil {
		fail(rw, http.StatusBadGateway, "update", err.Error())
		return
	}
	reply(rw, u)
}

func (w *web) logs(rw http.ResponseWriter, _ *http.Request) {
	entries, fileErr := w.log.recent()
	reply(rw, map[string]any{"entries": entries, "file_error": fileErr})
}

func (w *web) downloadLogs(rw http.ResponseWriter, _ *http.Request) {
	rw.Header().Set("Content-Type", "application/x-ndjson")
	rw.Header().Set("Content-Disposition", `attachment; filename="marketsmcp-log.jsonl"`)
	rw.Header().Set("Cache-Control", "no-store")
	rw.Write(w.log.export())
}

func (w *web) clearLogs(rw http.ResponseWriter, _ *http.Request) { saved(rw, w.log.clear()) }

func (w *web) rotate(rw http.ResponseWriter, r *http.Request) {
	err := w.cfg.update(func(s *settings) { s.MCPToken = randomHex(24) })
	if err == nil {
		w.audit(r, "info", "token", "", "")
	}
	saved(rw, err)
}

func (w *web) setPassword(rw http.ResponseWriter, r *http.Request) {
	in, ok := read[struct{ Current, New string }](rw, r)
	if !ok {
		return
	}
	if !w.attempt() {
		fail(rw, http.StatusTooManyRequests, "throttled", "too many wrong passwords; wait a minute")
		return
	}
	if !w.cfg.checkPassword(in.Current) {
		fail(rw, http.StatusForbidden, "current", "the current password is wrong")
		return
	}
	if len(in.New) < 10 {
		fail(rw, http.StatusBadRequest, "short", "the new password needs at least 10 characters")
		return
	}
	salt := randomHex(16)
	hash := hashPassword(in.New, salt)
	if err := w.cfg.update(func(s *settings) { s.PasswordSalt, s.PasswordHash = salt, hash }); err != nil {
		saved(rw, err)
		return
	}
	w.mu.Lock()
	clear(w.sessions) // other browsers must log in again
	w.failures = nil
	w.mu.Unlock()
	w.audit(r, "info", "password", "", "")
	w.startSession(rw, r)
	reply(rw, struct{}{})
}

func (w *web) trySearch(rw http.ResponseWriter, r *http.Request) {
	in, ok := read[SearchIn](rw, r)
	if !ok {
		return
	}
	start := time.Now()
	out, err := w.search(r.Context(), in)
	w.record("panel", "search_listings", in, start, err)
	if err != nil {
		fail(rw, http.StatusBadGateway, "", err.Error())
		return
	}
	reply(rw, out)
}
