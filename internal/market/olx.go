package market

import (
	"bytes"
	"encoding/json"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// The URL scheme and slug rules follow olx-mcp by Łukasz Margiela (MIT, see
// THIRD_PARTY_NOTICES.md). That project reads the rendered DOM through
// Chromium; this one reads the state object embedded in the same page.

type olx struct{ id, name, country, all, prefix string }

func (o olx) ID() string             { return o.id }
func (o olx) Name() string           { return o.name }
func (o olx) Country() string        { return o.country }
func (o olx) Host() string           { return "www." + o.id }
func (o olx) SupportsLocation() bool { return true }

var foldTable = strings.NewReplacer(
	"ą", "a", "ć", "c", "ę", "e", "ł", "l", "ń", "n", "ó", "o", "ś", "s", "ź", "z", "ż", "z",
	"ă", "a", "â", "a", "î", "i", "ș", "s", "ş", "s", "ț", "t", "ţ", "t",
	"á", "a", "à", "a", "ã", "a", "ç", "c", "é", "e", "ê", "e", "í", "i", "ô", "o", "õ", "o", "ú", "u", "š", "s", "ë", "e",
)

func fold(s string) string { return foldTable.Replace(strings.ToLower(s)) }

// slug keeps letters of any script: dropping Cyrillic would leave an empty
// query, which OLX answers with its unfiltered list of all ads.
func slug(s string) string {
	words := strings.FieldsFunc(fold(s), func(r rune) bool { return unicode.IsSpace(r) || r == '-' })
	out := words[:0]
	for _, w := range words {
		w = strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) {
				return r
			}
			return -1
		}, w)
		if w != "" {
			out = append(out, w)
		}
	}
	return url.PathEscape(strings.Join(out, "-"))
}

func (o olx) SearchURL(q Query) string {
	path := o.all
	if loc := slug(q.Location); loc != "" {
		path = o.prefix + loc + "/"
	}
	path += "q-" + slug(q.Text) + "/"
	v := url.Values{}
	if q.MinPrice != nil {
		v.Set("search[filter_float_price:from]", num(*q.MinPrice))
	}
	if q.MaxPrice != nil {
		v.Set("search[filter_float_price:to]", num(*q.MaxPrice))
	}
	switch q.Sort {
	case "date":
		v.Set("search[order]", "created_at:desc")
	case "price_asc":
		v.Set("search[order]", "filter_float_price:asc")
	case "price_desc":
		v.Set("search[order]", "filter_float_price:desc")
	}
	if q.Page > 1 {
		v.Set("page", strconv.Itoa(q.Page))
	}
	u := "https://" + o.Host() + path
	if len(v) > 0 {
		u += "?" + v.Encode()
	}
	return u
}

type olxAd struct {
	Title       string
	Description string
	URL         string
	IsBusiness  bool
	IsPromoted  bool
	IsActive    *bool
	CreatedTime string
	Params      []struct{ Name, Value string }
	Price       *struct {
		Free         bool
		DisplayValue string
		RegularPrice *struct {
			Value        *float64
			CurrencyCode string
		}
	}
	Photos   []string
	Location struct{ PathName string }
	User     struct{ Name string }
}

func (a olxAd) listing() Listing {
	l := Listing{Title: a.Title, URL: a.URL, Location: a.Location.PathName, PostedAt: a.CreatedTime,
		Seller: a.User.Name, SellerType: "private", Promoted: a.IsPromoted}
	if a.IsBusiness {
		l.SellerType = "business"
	}
	if p := a.Price; p != nil {
		l.PriceText = p.DisplayValue
		if p.RegularPrice != nil {
			l.Price, l.Currency = p.RegularPrice.Value, p.RegularPrice.CurrencyCode
		}
		if p.Free {
			l.Price = new(float64)
		}
	}
	if len(a.Photos) > 0 {
		l.Image = a.Photos[0]
	}
	for _, p := range a.Params {
		if p.Name != "" && p.Value != "" {
			if l.Attributes == nil {
				l.Attributes = map[string]string{}
			}
			l.Attributes[p.Name] = p.Value
		}
	}
	return l
}

type olxState struct {
	Listing *struct {
		Listing *struct {
			TotalElements int
			TotalPages    int
			Ads           []olxAd
		}
	}
	Ad *struct{ Ad *olxAd }
}

// olxParse decodes window.__PRERENDERED_STATE__, a JSON document wrapped in a
// JavaScript string literal.
func olxParse(page []byte) (*olxState, error) {
	_, rest, ok := bytes.Cut(page, []byte("__PRERENDERED_STATE__"))
	if !ok {
		return nil, errFormat
	}
	i := bytes.IndexByte(rest, '"')
	if i < 0 || i > 16 {
		return nil, errFormat
	}
	var inner string
	if json.NewDecoder(bytes.NewReader(rest[i:])).Decode(&inner) != nil {
		return nil, errFormat
	}
	var s olxState
	if json.Unmarshal([]byte(inner), &s) != nil {
		return nil, errFormat
	}
	return &s, nil
}

func (o olx) ParseSearch(page []byte, q Query) (*Result, error) {
	s, err := olxParse(page)
	if err != nil {
		return nil, err
	}
	if s.Listing == nil || s.Listing.Listing == nil {
		return nil, errFormat
	}
	l := s.Listing.Listing
	if l.TotalElements > 0 && len(l.Ads) == 0 && q.Page <= 1 {
		return nil, errFormat
	}
	r := &Result{Total: l.TotalElements, HasMore: q.Page < l.TotalPages}
	for _, a := range l.Ads {
		r.Listings = append(r.Listings, a.listing())
	}
	return r, nil
}

func (o olx) IsListing(path string) bool {
	return (strings.Contains(path, "/oferta/") || strings.Contains(path, "/ad/") ||
		strings.Contains(path, "/anuncio/") || strings.Contains(path, "/obyavlenie/")) && strings.HasSuffix(path, ".html")
}

var brRe = regexp.MustCompile(`(?i)<br\s*/?>|</p>|</li>`)
var tagRe = regexp.MustCompile(`<[^>]*>`)

func htmlText(s string) string {
	s = tagRe.ReplaceAllString(brRe.ReplaceAllString(strings.ReplaceAll(s, "\n", " "), "\n"), "")
	lines := strings.Split(html.UnescapeString(s), "\n")
	out := lines[:0]
	for _, l := range lines {
		l = squash(l)
		if l == "" && (len(out) == 0 || out[len(out)-1] == "") {
			continue
		}
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func (o olx) ParseListing(page []byte) (*Details, error) {
	s, err := olxParse(page)
	if err != nil {
		return nil, err
	}
	if s.Ad == nil || s.Ad.Ad == nil || s.Ad.Ad.Title == "" {
		return nil, errFormat
	}
	a := s.Ad.Ad
	return &Details{Listing: a.listing(), Description: htmlText(a.Description), Images: a.Photos, Active: a.IsActive}, nil
}
