// Package app joins the marketplaces to the MCP server and the web panel.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"marketsmcp/internal/market"
)

const (
	maxCache = 300
	maxCalls = 100
)

type providerStats struct {
	Requests  int       `json:"requests"`
	Errors    int       `json:"errors"`
	LastError string    `json:"last_error,omitempty"`
	LastOK    time.Time `json:"last_ok,omitzero"`
	LastMS    int64     `json:"last_ms"`
}

type call struct {
	Time   time.Time `json:"time"`
	Source string    `json:"source"`
	Tool   string    `json:"tool"`
	Args   string    `json:"args"`
	MS     int64     `json:"ms"`
	Error  string    `json:"error,omitempty"`
}

type cached struct {
	value   any
	expires time.Time
}

type Service struct {
	cfg       *Config
	client    *market.Client
	providers []market.Provider
	started   time.Time
	log       *logger
	updates   updates

	mu    sync.Mutex
	stats map[string]*providerStats
	calls []call // newest last
	cache map[string]cached
}

func NewService(cfg *Config) *Service {
	s := &Service{
		cfg:       cfg,
		client:    market.NewClient(cfg.network),
		log:       newLogger(cfg),
		providers: market.All(),
		started:   time.Now(),
		updates:   updates{api: releasesAPI},
		stats:     map[string]*providerStats{},
		cache:     map[string]cached{},
	}
	s.log.add(entry{Level: "info", Event: "start", Detail: Version})
	return s
}

func (c *Config) network() market.Options {
	o := c.get().options
	proxy, _ := parseProxy(o.Proxy) // checked when it was set
	return market.Options{Delay: time.Duration(o.DelayMillis) * time.Millisecond, Timeout: time.Duration(o.TimeoutSeconds) * time.Second, Proxy: proxy}
}

type MarketplaceInfo struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	Country           string `json:"country"`
	SupportsLocation  bool   `json:"supports_location" jsonschema:"whether the location filter works here"`
	EnabledByOperator bool   `json:"enabled" jsonschema:"disabled marketplaces can only be turned on by the operator in the web panel"`
}

type ListOut struct {
	Marketplaces []MarketplaceInfo `json:"marketplaces"`
}

func (s *Service) list() ListOut {
	on := s.cfg.get().Enabled
	out := ListOut{}
	for _, p := range s.providers {
		out.Marketplaces = append(out.Marketplaces, MarketplaceInfo{p.ID(), p.Name(), p.Country(), p.SupportsLocation(), on[p.ID()]})
	}
	return out
}

type SearchIn struct {
	Query        string   `json:"query" jsonschema:"what to look for, in the language of the marketplace; short product names work best"`
	Marketplaces []string `json:"marketplaces,omitempty" jsonschema:"marketplace ids from list_marketplaces; omit to search every enabled one"`
	Location     string   `json:"location,omitempty" jsonschema:"city name in the local language, e.g. Warszawa; only OLX sites support it"`
	MinPrice     *float64 `json:"min_price,omitempty" jsonschema:"in the marketplace's own currency"`
	MaxPrice     *float64 `json:"max_price,omitempty" jsonschema:"in the marketplace's own currency"`
	Sort         string   `json:"sort,omitempty" jsonschema:"relevance (default), date, price_asc or price_desc"`
	Page         int      `json:"page,omitempty" jsonschema:"page number, from 1"`
	Limit        int      `json:"limit,omitempty" jsonschema:"most listings to return per marketplace, 1-60; omit for the operator's default"`
}

type SearchOut struct {
	Results []*market.Result `json:"results" jsonschema:"one entry per marketplace"`
}

func (s *Service) search(ctx context.Context, in SearchIn) (*SearchOut, error) {
	o := s.cfg.get().options
	q := market.Query{HidePromoted: o.HidePromoted, Exclude: o.ExcludeWords, Text: strings.TrimSpace(in.Query), Location: strings.TrimSpace(in.Location),
		MinPrice: in.MinPrice, MaxPrice: in.MaxPrice, Sort: in.Sort, Page: in.Page, Limit: in.Limit}
	if q.Sort == "" {
		q.Sort = "relevance"
	}
	if q.Page == 0 {
		q.Page = 1
	}
	if q.Limit == 0 {
		q.Limit = o.DefaultLimit
	}
	switch {
	case !strings.ContainsFunc(q.Text, isWordRune):
		return nil, errors.New("query must contain letters or digits")
	case len([]rune(q.Text)) > 100 || len([]rune(q.Location)) > 100:
		return nil, errors.New("query and location may have at most 100 characters")
	case !slices.Contains([]string{"relevance", "date", "price_asc", "price_desc"}, q.Sort):
		return nil, errors.New("sort must be relevance, date, price_asc or price_desc")
	case q.Page < 1 || q.Page > 100:
		return nil, errors.New("page must be between 1 and 100")
	case q.Limit < 1 || q.Limit > 60:
		return nil, errors.New("limit must be between 1 and 60")
	case q.MinPrice != nil && *q.MinPrice < 0 || q.MaxPrice != nil && *q.MaxPrice < 0:
		return nil, errors.New("prices cannot be negative")
	case q.MinPrice != nil && q.MaxPrice != nil && *q.MinPrice > *q.MaxPrice:
		return nil, errors.New("min_price is greater than max_price")
	}
	chosen, err := s.choose(in.Marketplaces)
	if err != nil {
		return nil, err
	}

	out := &SearchOut{Results: make([]*market.Result, len(chosen))}
	var wg sync.WaitGroup
	for i, p := range chosen {
		wg.Go(func() {
			key, _ := json.Marshal([]any{p.ID(), q})
			v, err := s.through(p, string(key), q.Text, func() (any, error) { return market.Search(ctx, s.client, p, q) })
			if err != nil {
				// One failing site must not hide the results of the others.
				out.Results[i] = &market.Result{Marketplace: p.ID(), Listings: []market.Listing{}, Page: q.Page, Error: err.Error()}
				return
			}
			out.Results[i] = v.(*market.Result)
		})
	}
	wg.Wait()
	var failed []string
	for _, r := range out.Results {
		if r.Error != "" {
			failed = append(failed, r.Error)
		}
	}
	if len(failed) == len(out.Results) {
		return nil, errors.New(strings.Join(failed, "; "))
	}
	return out, nil
}

func isWordRune(r rune) bool {
	return r >= '0' && r <= '9' || strings.ToLower(string(r)) != strings.ToUpper(string(r))
}

func (s *Service) choose(ids []string) ([]market.Provider, error) {
	on := s.cfg.get().Enabled
	var out []market.Provider
	if len(ids) == 0 {
		for _, p := range s.providers {
			if on[p.ID()] {
				out = append(out, p)
			}
		}
		if len(out) == 0 {
			return nil, errors.New("every marketplace is disabled; the operator can enable them in the web panel")
		}
		return out, nil
	}
	for _, id := range ids {
		i := slices.IndexFunc(s.providers, func(p market.Provider) bool { return strings.EqualFold(p.ID(), strings.TrimSpace(id)) })
		if i < 0 {
			return nil, fmt.Errorf("unknown marketplace %q; call list_marketplaces for the valid ids", id)
		}
		if p := s.providers[i]; !on[p.ID()] {
			return nil, fmt.Errorf("%s is disabled; the operator can enable it in the web panel", p.ID())
		} else if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out, nil
}

type GetIn struct {
	URL string `json:"url" jsonschema:"listing URL exactly as returned by search_listings"`
}

func (s *Service) details(ctx context.Context, in GetIn) (*market.Details, error) {
	u, err := market.ParseListingURL(in.URL)
	if err != nil {
		return nil, err
	}
	known := false
	for _, p := range s.providers {
		if !market.MatchesHost(p, u) {
			continue
		}
		known = true
		if !p.IsListing(u.Path) {
			continue // Otomoto has two marketplaces on one host
		}
		if !s.cfg.get().Enabled[p.ID()] {
			return nil, fmt.Errorf("%s is disabled; the operator can enable it in the web panel", p.ID())
		}
		v, err := s.through(p, "get "+u.Host+u.EscapedPath(), u.Path, func() (any, error) { return market.GetListing(ctx, s.client, p, in.URL) })
		if err != nil {
			return nil, err
		}
		return v.(*market.Details), nil
	}
	if known {
		return nil, fmt.Errorf("%s is not a listing URL", in.URL)
	}
	return nil, fmt.Errorf("%s does not belong to a supported marketplace", u.Hostname())
}

// through serves from cache or runs fetch, recording the marketplace's health.
// Cached values are shared between callers and must not be modified.
func (s *Service) through(p market.Provider, key, detail string, fetch func() (any, error)) (any, error) {
	s.mu.Lock()
	if c, ok := s.cache[key]; ok && time.Now().Before(c.expires) {
		s.mu.Unlock()
		s.log.add(entry{Level: "debug", Event: "cache", Target: p.ID(), Detail: detail})
		return c.value, nil
	}
	s.mu.Unlock()

	start := time.Now()
	v, err := fetch()
	if !errors.Is(err, context.Canceled) {
		e := entry{Time: start, Level: "debug", Event: "fetch", Target: p.ID(), Detail: detail, MS: time.Since(start).Milliseconds()}
		if err != nil {
			e.Level, e.Error = "warn", err.Error()
		}
		s.log.add(e)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.stats[p.ID()]
	if st == nil {
		st = &providerStats{}
		s.stats[p.ID()] = st
	}
	if errors.Is(err, context.Canceled) {
		return nil, err // the caller left; says nothing about the site
	}
	st.Requests++
	st.LastMS = time.Since(start).Milliseconds()
	if err != nil {
		st.Errors++
		st.LastError = err.Error()
		return nil, err
	}
	st.LastError, st.LastOK = "", time.Now()
	if ttl := s.cfg.get().CacheSeconds; ttl > 0 {
		if len(s.cache) >= maxCache {
			s.evict()
		}
		s.cache[key] = cached{v, time.Now().Add(time.Duration(ttl) * time.Second)}
	}
	return v, nil
}

// evict drops expired entries, or the one closest to expiry when none are.
func (s *Service) evict() {
	now, oldest := time.Now(), ""
	for k, c := range s.cache {
		if now.After(c.expires) {
			delete(s.cache, k)
		} else if oldest == "" || c.expires.Before(s.cache[oldest].expires) {
			oldest = k
		}
	}
	if len(s.cache) >= maxCache {
		delete(s.cache, oldest)
	}
}

func (s *Service) clearCache() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.cache)
}

func (s *Service) record(source, tool string, args any, start time.Time, err error) {
	raw, _ := json.Marshal(args)
	c := call{Time: start, Source: source, Tool: tool, Args: string(raw), MS: time.Since(start).Milliseconds()}
	if err != nil {
		c.Error = err.Error()
	}
	level := "info"
	if err != nil {
		level = "error"
	}
	s.log.add(entry{Time: start, Level: level, Event: "tool", Source: source, Target: tool, Detail: c.Args, MS: c.MS, Error: c.Error})
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, c)
	if len(s.calls) > maxCalls {
		s.calls = slices.Clone(s.calls[len(s.calls)-maxCalls:])
	}
}
