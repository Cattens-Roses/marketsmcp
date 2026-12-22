package app

import (
	"os"
	"path/filepath"
	"testing"
)

// Upgrading must switch on new default sites without undoing the user's choices.
func TestOldConfigGainsNewMarketplaces(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	old := `{"password_hash":"x","mcp_token":"t","enabled":{"olx.pl":false,"olx.ro":true}}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	c, password, err := OpenConfig(dir, false)
	if err != nil || password != "" {
		t.Fatal(password, err)
	}
	s := c.get()
	if s.Enabled["olx.pl"] || !s.Enabled["olx.ro"] || !s.Enabled["empik.com"] || !s.Enabled["aliexpress.com"] || s.Enabled["olx.pt"] || s.MCPToken != "t" {
		t.Errorf("%+v", s)
	}
}
