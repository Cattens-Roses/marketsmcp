// Package market searches classified-ad sites and shops and normalises their listings.
package market

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

type Query struct {
	Text     string
	Location string
	MinPrice *float64
	MaxPrice *float64
	Sort     string // relevance, date, price_asc, price_desc
	Page     int
	Limit    int

	HidePromoted bool
	Exclude      []string // listings with one of these in the title are dropped
}

type Listing struct {
	Title      string            `json:"title"`
	URL        string            `json:"url"`
	Price      *float64          `json:"price,omitempty" jsonschema:"numeric price; absent when the ad has none"`
	Currency   string            `json:"currency,omitempty"`
	PriceText  string            `json:"price_text,omitempty" jsonschema:"price exactly as the site shows it"`
	Location   string            `json:"location,omitempty"`
	PostedAt   string            `json:"posted_at,omitempty"`
	Seller     string            `json:"seller,omitempty"`
	SellerType string            `json:"seller_type,omitempty" jsonschema:"private or business"`
	OfferType  string            `json:"offer_type,omitempty"`
	Promoted   bool              `json:"promoted,omitempty" jsonschema:"paid placement"`
	Image      string            `json:"image,omitempty"`
	Attributes map[string]string `json:"attributes,omitempty"`
}

type Details struct {
	Listing
	Marketplace string   `json:"marketplace"`
	Description string   `json:"description,omitempty"`
	Images      []string `json:"images,omitempty"`
	Active      *bool    `json:"active,omitempty"`
	Notes       []string `json:"notes,omitempty"`
}

type Result struct {
	Marketplace string    `json:"marketplace"`
	Listings    []Listing `json:"listings"`
	OnPage      int       `json:"on_page" jsonschema:"matching listings on this page, before limit was applied"`
	Total       int       `json:"total,omitempty" jsonschema:"total reported by the site, when it reports one"`
	Page        int       `json:"page"`
	HasMore     bool      `json:"has_more"`
	Notes       []string  `json:"notes,omitempty"`
	Error       string    `json:"error,omitempty"`
}

// Provider knows one site's URLs and markup. It does no I/O itself, so every
// parser can be tested against a saved page.
type Provider interface {
	ID() string
	Name() string
	Country() string
	Host() string
	SupportsLocation() bool
	SearchURL(Query) string
	ParseSearch(page []byte, q Query) (*Result, error)
	IsListing(path string) bool
	ParseListing(page []byte) (*Details, error)
}

var errFormat = errors.New("the page did not have the expected structure; the site has probably changed its layout and this provider needs an update")

func All() []Provider {
	return []Provider{
		olx{"olx.pl", "OLX Poland", "PL", "/oferty/", "/"},
		allegroLokalnie{},
		sprzedajemy{},
		empik{},
		amazon{"amazon.pl", "Amazon Poland", "PL"},
		proshop{},
		kamami{},
		aliexpress{},
		otomoto{"otomoto.pl", "Otomoto", "osobowe"},
		otomoto{"otomoto.pl/czesci", "Otomoto Części", "czesci"},
		thomann{},
		kleinanzeigen{},
		amazon{"amazon.com", "Amazon US", "US"},
		marktplaats{"marktplaats.nl", "Marktplaats", "NL"},
		marktplaats{"2dehands.be", "2dehands", "BE"},
		olx{"olx.pt", "OLX Portugal", "PT", "/ads/", "/"},
		olx{"olx.ro", "OLX Romania", "RO", "/ads/", "/"},
		olx{"olx.bg", "OLX Bulgaria", "BG", "/ads/", "/"},
		olx{"olx.ua", "OLX Ukraine", "UA", "/uk/list/", "/uk/"},
	}
}

// fetch gets a page and refuses to pass off a bot check as content.
func fetch(ctx context.Context, c *Client, p Provider, url string) ([]byte, error) {
	page, err := c.Get(ctx, p.Host(), url)
	if err != nil {
		return nil, err
	}
	if g, ok := p.(interface{ Challenged([]byte) bool }); ok && g.Challenged(page) {
		return nil, fmt.Errorf("%s answered with a bot check instead of the page. It does this from time to time; try again later or use another marketplace", p.Name())
	}
	return page, nil
}

// Search fetches and parses one page, then applies the parts of the query that
// sites honour only loosely (promoted ads ignore price filters and ordering).
func Search(ctx context.Context, c *Client, p Provider, q Query) (*Result, error) {
	page, err := fetch(ctx, c, p, p.SearchURL(q))
	var se *StatusError
	if errors.As(err, &se) && se.Code == 404 {
		if n, ok := p.(interface{ SearchNotFoundIsPage() bool }); ok && n.SearchNotFoundIsPage() {
			page, err = se.Body, nil
		}
	}
	if err != nil {
		if se != nil && se.Code == 404 && q.Location != "" && p.SupportsLocation() {
			return nil, fmt.Errorf("%s does not know the location %q; use a city name in the local language", p.Name(), q.Location)
		}
		return nil, err
	}
	r, err := p.ParseSearch(page, q)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p.Name(), err)
	}
	finish(r, p, q)
	return r, nil
}

func finish(r *Result, p Provider, q Query) {
	r.Marketplace, r.Page = p.ID(), q.Page
	seen, hidden := map[string]bool{}, 0
	kept := []Listing{}
	for _, l := range r.Listings {
		if seen[l.URL] || !inRange(l.Price, q) {
			continue
		}
		seen[l.URL] = true
		if q.HidePromoted && l.Promoted || excluded(l.Title, q.Exclude) {
			hidden++
			continue
		}
		kept = append(kept, l)
	}
	if q.Sort == "price_asc" || q.Sort == "price_desc" {
		sort.SliceStable(kept, func(i, j int) bool {
			a, b := kept[i].Price, kept[j].Price
			if a == nil || b == nil {
				return a != nil
			}
			if q.Sort == "price_asc" {
				return *a < *b
			}
			return *a > *b
		})
	}
	r.OnPage = len(kept)
	if q.Location != "" && !p.SupportsLocation() {
		r.Notes = append(r.Notes, "This marketplace cannot be filtered by location here; results cover the whole country.")
	}
	if len(kept) > 0 && !anyMatch(kept, q.Text) {
		r.Notes = append(r.Notes, "No title contains any word of the query. The site is probably showing loosely related ads because it found no real match.")
	}
	if hidden > 0 {
		r.Notes = append(r.Notes, fmt.Sprintf("%d listing(s) on this page were hidden by the operator's settings (sponsored ads or excluded words).", hidden))
	}
	if q.Limit > 0 && len(kept) > q.Limit {
		r.Notes = append(r.Notes, fmt.Sprintf("Showing %d of %d listings on this page; raise limit to see the rest before moving to the next page.", q.Limit, len(kept)))
		kept = kept[:q.Limit]
	}
	r.Listings = kept
}

func excluded(title string, words []string) bool {
	title = fold(title)
	return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(title, fold(w)) })
}

func inRange(price *float64, q Query) bool {
	if q.MinPrice == nil && q.MaxPrice == nil {
		return true
	}
	return price != nil &&
		(q.MinPrice == nil || *price >= *q.MinPrice) &&
		(q.MaxPrice == nil || *price <= *q.MaxPrice)
}

func anyMatch(ls []Listing, text string) bool {
	words := strings.FieldsFunc(fold(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	if len(words) == 0 {
		return true
	}
	for _, l := range ls {
		title := fold(l.Title)
		for _, w := range words {
			if strings.Contains(title, w) {
				return true
			}
		}
	}
	return false
}

// GetListing loads a single ad. The URL comes from a model, so only listing
// paths on a known marketplace host are ever fetched.
func GetListing(ctx context.Context, c *Client, p Provider, raw string) (*Details, error) {
	u, err := ParseListingURL(raw)
	if err != nil {
		return nil, err
	}
	if !MatchesHost(p, u) || !p.IsListing(u.Path) {
		return nil, fmt.Errorf("%s is not a %s listing URL", raw, p.Name())
	}
	clean := url.URL{Scheme: "https", Host: p.Host(), Path: u.Path, RawPath: u.RawPath}
	page, err := fetch(ctx, c, p, clean.String())
	if err != nil {
		var se *StatusError
		if errors.As(err, &se) && (se.Code == 404 || se.Code == 410) {
			return nil, errors.New("this listing no longer exists")
		}
		return nil, err
	}
	d, err := p.ParseListing(page)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p.Name(), err)
	}
	d.Marketplace, d.URL = p.ID(), clean.String()
	return d, nil
}

func ParseListingURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return nil, errors.New("url must be a full https:// listing URL, as returned by search_listings")
	}
	return u, nil
}

func MatchesHost(p Provider, u *url.URL) bool {
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") == strings.TrimPrefix(p.Host(), "www.")
}

var priceRe = regexp.MustCompile(`\d[\d.\s\x{00a0}\x{202f}]*(?:,\d{1,2})?`)

// parsePrice reads continental formatting: "1 469,99 zł", "1.234 € VB".
func parsePrice(s string) *float64 {
	m := priceRe.FindString(s)
	if m == "" {
		return nil
	}
	m = strings.Map(func(r rune) rune {
		if r == '.' || unicode.IsSpace(r) {
			return -1
		}
		if r == ',' {
			return '.'
		}
		return r
	}, m)
	v, err := strconv.ParseFloat(m, 64)
	if err != nil {
		return nil
	}
	return &v
}

func squash(s string) string { return strings.Join(strings.Fields(s), " ") }

func num(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
