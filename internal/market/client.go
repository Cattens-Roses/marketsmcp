package market

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// UserAgent identifies this software honestly instead of posing as a browser.
const UserAgent = "Mozilla/5.0 (compatible; marketsmcp/0.1)"

const maxPage = 24 << 20

type StatusError struct {
	Host string
	Code int
	Body []byte
}

func (e *StatusError) Error() string {
	switch e.Code {
	case 403, 429, 503:
		return fmt.Sprintf("%s refused the request (HTTP %d); it is blocking or rate limiting this server, so wait before trying again", e.Host, e.Code)
	}
	return fmt.Sprintf("%s answered HTTP %d", e.Host, e.Code)
}

// Options are read again for every request, so changes apply at once.
type Options struct {
	Delay   time.Duration
	Timeout time.Duration
	Proxy   *url.URL // nil means HTTPS_PROXY from the environment, or a direct connection
}

// Client spaces out requests to each host so an eager model cannot hammer it.
type Client struct {
	http    *http.Client
	options func() Options
	mu      sync.Mutex
	next    map[string]time.Time
}

func transport(proxy func() *url.URL) *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = func(r *http.Request) (*url.URL, error) {
		if p := proxy(); p != nil {
			return p, nil
		}
		return http.ProxyFromEnvironment(r)
	}
	return t
}

// HTTPClient is for single requests outside the marketplaces. A nil proxy means
// the same as in Options.
func HTTPClient(proxy *url.URL) *http.Client {
	t := transport(func() *url.URL { return proxy })
	t.DisableKeepAlives = true
	return &http.Client{Transport: t, Timeout: 15 * time.Second}
}

// CheckProxy reports whether a marketplace answers through the proxy. Any HTTP
// status will do: this tests the connection, not the page.
func CheckProxy(ctx context.Context, proxy *url.URL) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://www.olx.pl/robots.txt", nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", UserAgent)
	res, err := HTTPClient(proxy).Do(req)
	if err != nil {
		return err
	}
	return res.Body.Close()
}

func NewClient(options func() Options) *Client {
	return &Client{
		options: options,
		next:    map[string]time.Time{},
		http: &http.Client{
			Transport: transport(func() *url.URL { return options().Proxy }),
			CheckRedirect: func(r *http.Request, via []*http.Request) error {
				if len(via) > 5 {
					return errors.New("too many redirects")
				}
				if !sameSite(r.URL.Host, via[0].URL.Host) || r.URL.Scheme != "https" {
					return fmt.Errorf("the page redirects to another site (%s)", r.URL.Host)
				}
				return nil
			},
		},
	}
}

// sameSite accepts the host itself and its subdomains: AliExpress, for one,
// redirects www to a country subdomain.
func sameSite(host, first string) bool {
	site := strings.TrimPrefix(first, "www.")
	return host == site || strings.HasSuffix(host, "."+site)
}

func (c *Client) wait(ctx context.Context, host string) error {
	c.mu.Lock()
	now := time.Now()
	at := c.next[host]
	if at.Before(now) {
		at = now
	}
	c.next[host] = at.Add(c.options().Delay)
	c.mu.Unlock()
	t := time.NewTimer(time.Until(at))
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Client) Get(ctx context.Context, host, page string) ([]byte, error) {
	if err := c.wait(ctx, host); err != nil {
		return nil, err
	}
	timeout := c.options().Timeout
	limited, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	tooSlow := func(err error) error {
		if ctx.Err() == nil && limited.Err() != nil {
			return fmt.Errorf("%s did not answer within %d s", host, int(timeout.Seconds()))
		}
		return err
	}
	req, err := http.NewRequestWithContext(limited, http.MethodGet, page, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "text/html")
	res, err := c.http.Do(req)
	if err != nil {
		return nil, tooSlow(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxPage+1))
	if err != nil {
		return nil, tooSlow(err)
	}
	if len(body) > maxPage {
		return nil, fmt.Errorf("%s sent an unexpectedly large page", host)
	}
	if res.StatusCode != http.StatusOK {
		return nil, &StatusError{host, res.StatusCode, body}
	}
	return body, nil
}
