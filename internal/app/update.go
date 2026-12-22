package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"sync"
	"time"

	"marketsmcp/internal/market"
)

const (
	repoURL     = "https://github.com/Cattens-Roses/marketsmcp"
	releasesAPI = "https://api.github.com/repos/Cattens-Roses/marketsmcp/releases/latest"
	updateTTL   = 6 * time.Hour
)

// updates remembers the newest release, so that opening the settings does not
// ask GitHub every time.
type updates struct {
	mu      sync.Mutex
	api     string
	latest  string
	checked time.Time
}

type updateInfo struct {
	Current string    `json:"current"`
	Latest  string    `json:"latest"`
	Status  string    `json:"status"` // "new", "ok", or "dev" for a build that is not a release
	URL     string    `json:"url"`
	Checked time.Time `json:"checked"`
}

var versionPattern = regexp.MustCompile(`^v?(\d{1,6})\.(\d{1,6})\.(\d{1,6})$`)

func parseVersion(s string) (v [3]int, ok bool) {
	m := versionPattern.FindStringSubmatch(s)
	if m == nil {
		return v, false
	}
	for i := range v {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	return v, true
}

func versionStatus(current, latest string) string {
	c, ok := parseVersion(current)
	if !ok {
		return "dev"
	}
	l, _ := parseVersion(latest)
	for i := range c {
		if c[i] != l[i] {
			if l[i] > c[i] {
				return "new"
			}
			break
		}
	}
	return "ok"
}

// checkUpdate asks GitHub for the newest release, through the configured proxy.
func (s *Service) checkUpdate(ctx context.Context, fresh bool) (*updateInfo, error) {
	u := &s.updates
	u.mu.Lock()
	defer u.mu.Unlock()
	if fresh || u.latest == "" || time.Since(u.checked) > updateTTL {
		tag, err := latestRelease(ctx, market.HTTPClient(s.cfg.network().Proxy), u.api)
		if err != nil {
			return nil, err
		}
		u.latest, u.checked = tag, time.Now()
	}
	return &updateInfo{Current: Version, Latest: u.latest, Status: versionStatus(Version, u.latest),
		URL: repoURL + "/releases/tag/" + u.latest, Checked: u.checked}, nil
}

func latestRelease(ctx context.Context, c *http.Client, api string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, api, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "marketsmcp")
	req.Header.Set("Accept", "application/vnd.github+json")
	res, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GitHub answered HTTP %d", res.StatusCode)
	}
	var r struct {
		Tag string `json:"tag_name"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&r); err != nil {
		return "", err
	}
	if _, ok := parseVersion(r.Tag); !ok { // also keeps odd text out of the link
		return "", errors.New("GitHub sent no usable version number")
	}
	return r.Tag, nil
}
