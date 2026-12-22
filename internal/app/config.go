package app

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"marketsmcp/internal/market"
)

type settings struct {
	PasswordSalt string          `json:"password_salt"`
	PasswordHash string          `json:"password_hash"`
	MCPToken     string          `json:"mcp_token"`
	Enabled      map[string]bool `json:"enabled"`
	options
}

// Config is the settings file, guarded for concurrent use.
type Config struct {
	mu   sync.RWMutex
	path string
	s    settings
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// OpenConfig loads the settings, creating them on first run. The returned
// password is non-empty only when one was just generated.
func OpenConfig(dir string, resetPassword bool) (*Config, string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, "", err
	}
	c := &Config{path: filepath.Join(dir, "config.json")}
	// Read over the defaults, so options added since the file was written get theirs.
	c.s = settings{Enabled: map[string]bool{}, options: defaultOptions()}
	raw, err := os.ReadFile(c.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		c.s.MCPToken = randomHex(24)
	case err != nil:
		return nil, "", err
	default:
		if err := json.Unmarshal(raw, &c.s); err != nil {
			return nil, "", fmt.Errorf("%s is not valid: %w", c.path, err)
		}
		if c.s.MCPToken == "" {
			return nil, "", fmt.Errorf("%s has no mcp_token", c.path)
		}
		if err := c.s.normalize(); err != nil {
			return nil, "", fmt.Errorf("%s has a wrong value: %w", c.path, err)
		}
		if c.s.Enabled == nil {
			c.s.Enabled = map[string]bool{}
		}
	}
	password, changed := "", raw == nil
	for _, p := range market.All() {
		// Also covers marketplaces added since the file was written.
		if _, known := c.s.Enabled[p.ID()]; !known {
			c.s.Enabled[p.ID()] = onByDefault(p)
			changed = true
		}
	}
	if c.s.PasswordHash == "" || resetPassword {
		password = randomHex(8)
		c.s.PasswordSalt = randomHex(16)
		c.s.PasswordHash = hashPassword(password, c.s.PasswordSalt)
		changed = true
	}
	if !changed {
		return c, "", nil
	}
	return c, password, c.save()
}

// onByDefault picks the sites that sell to Poland; the others are a click away
// in the panel.
func onByDefault(p market.Provider) bool {
	if strings.HasPrefix(p.ID(), "otomoto.pl") {
		return false // cars and parts would only add noise to other searches
	}
	return p.Country() == "PL" || p.ID() == "aliexpress.com"
}

func hashPassword(password, salt string) string {
	key, err := pbkdf2.Key(sha256.New, password, []byte(salt), 600_000, 32)
	if err != nil {
		panic(err)
	}
	return hex.EncodeToString(key)
}

// save writes through a temporary file so a crash cannot truncate the settings.
func (c *Config) save() error {
	b, err := json.MarshalIndent(c.s, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

func (c *Config) get() settings {
	c.mu.RLock()
	defer c.mu.RUnlock()
	s := c.s
	s.Enabled = maps.Clone(s.Enabled)
	s.ExcludeWords = slices.Clone(s.ExcludeWords)
	return s
}

func (c *Config) update(f func(*settings)) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	f(&c.s)
	return c.save()
}

func (c *Config) checkPassword(p string) bool {
	s := c.get()
	return same(hashPassword(p, s.PasswordSalt), s.PasswordHash)
}

func (c *Config) checkToken(t string) bool { return same(t, c.get().MCPToken) }

func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
