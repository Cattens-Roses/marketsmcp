package app

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// options are the settings the panel can change freely.
type options struct {
	CacheSeconds   int      `json:"cache_seconds"`
	DelayMillis    int      `json:"delay_millis"`
	TimeoutSeconds int      `json:"timeout_seconds"`
	DefaultLimit   int      `json:"default_limit"`
	HidePromoted   bool     `json:"hide_promoted"`
	ExcludeWords   []string `json:"exclude_words"`
	Proxy          string   `json:"proxy"` // may hold a password; send only redacted() to the panel
	LogLevel       string   `json:"log_level"`
	LogFile        bool     `json:"log_file"`
	SessionHours   int      `json:"session_hours"`
}

func defaultOptions() options {
	return options{CacheSeconds: 300, DelayMillis: 1000, TimeoutSeconds: 30, DefaultLimit: 15, ExcludeWords: []string{}, LogLevel: "info", SessionHours: 168}
}

// normalize tidies the values and rejects the ones the server cannot work with.
func (o *options) normalize() error {
	for _, f := range []struct {
		name            string
		value, min, max int
	}{
		{"cache_seconds", o.CacheSeconds, 0, 86400},
		{"delay_millis", o.DelayMillis, 250, 60000},
		{"timeout_seconds", o.TimeoutSeconds, 5, 120},
		{"default_limit", o.DefaultLimit, 1, 60},
		{"session_hours", o.SessionHours, 1, 720},
	} {
		if f.value < f.min || f.value > f.max {
			return fmt.Errorf("%s: %d-%d", f.name, f.min, f.max)
		}
	}
	if !slices.Contains(logLevels, o.LogLevel) {
		return fmt.Errorf("log_level: %s", strings.Join(logLevels, ", "))
	}
	words := []string{}
	for _, w := range o.ExcludeWords {
		if w = strings.TrimSpace(w); w != "" && !slices.Contains(words, w) {
			words = append(words, w)
		}
		if len([]rune(w)) > 60 || len(words) > 50 {
			return errors.New("exclude_words: max 50 x 60")
		}
	}
	o.ExcludeWords = words
	o.Proxy = strings.TrimSpace(o.Proxy)
	_, err := parseProxy(o.Proxy)
	return err
}

// parseProxy never repeats the address in an error, as it may hold a password.
func parseProxy(raw string) (*url.URL, error) {
	if raw == "" {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || !slices.Contains([]string{"http", "https", "socks5", "socks5h"}, u.Scheme) ||
		strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("proxy: http://, https://, socks5:// + host:port")
	}
	return u, nil
}

func redacted(proxy string) string {
	u, err := parseProxy(proxy)
	if err != nil || u == nil {
		return ""
	}
	return u.Redacted()
}

// unredact restores the stored password when the panel sends the address back unchanged.
func unredact(sent, stored string) (string, error) {
	sent = strings.TrimSpace(sent)
	if sent != "" && sent == redacted(stored) {
		return stored, nil
	}
	if u, err := parseProxy(sent); err == nil && u != nil {
		if p, _ := u.User.Password(); p == "xxxxx" {
			return "", errors.New("proxy: password")
		}
	}
	return sent, nil
}
