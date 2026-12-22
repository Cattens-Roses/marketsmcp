package market

import (
	"bytes"
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
)

type amazon struct{ id, name, country string }

func (a amazon) ID() string             { return a.id }
func (a amazon) Name() string           { return a.name }
func (a amazon) Country() string        { return a.country }
func (a amazon) Host() string           { return "www." + a.id }
func (a amazon) SupportsLocation() bool { return false }

// Challenged recognises the bot check Amazon shows now and then instead of the
// page. It is reported to the caller, never solved.
func (a amazon) Challenged(page []byte) bool {
	return bytes.Contains(page, []byte("bm-verify")) || bytes.Contains(page, []byte("/errors/validateCaptcha"))
}

func (a amazon) SearchURL(q Query) string {
	v := url.Values{"k": {q.Text}}
	if q.MinPrice != nil {
		v.Set("low-price", num(*q.MinPrice))
	}
	if q.MaxPrice != nil {
		v.Set("high-price", num(*q.MaxPrice))
	}
	switch q.Sort {
	case "date":
		v.Set("s", "date-desc-rank")
	case "price_asc":
		v.Set("s", "price-asc-rank")
	case "price_desc":
		v.Set("s", "price-desc-rank")
	}
	if q.Page > 1 {
		v.Set("page", strconv.Itoa(q.Page))
	}
	return "https://" + a.Host() + "/s?" + v.Encode()
}

var (
	amazonTotal = regexp.MustCompile(`"totalResultCount":(\d+)`)
	amazonASIN  = regexp.MustCompile(`^[A-Z0-9]{10}$`)
	amazonPath  = regexp.MustCompile(`^(?:/[^/]+)?/dp/([A-Z0-9]{10})(?:/|$)`)
	dollars     = regexp.MustCompile(`\d[\d,]*(?:\.\d{1,2})?`)
	isoCode     = regexp.MustCompile(`^[A-Z]{3}\b`)
)

// price reads "1 299,00 zł" on amazon.pl, and "$2,079.98" or "GBP 15.90" on
// amazon.com, which may convert prices to the visitor's currency.
func (a amazon) price(l *Listing, text string) {
	text = squash(text)
	if text == "" {
		return
	}
	if a.id != "amazon.com" {
		priced(l, text, "PLN")
		return
	}
	l.PriceText = text
	v, err := strconv.ParseFloat(strings.ReplaceAll(dollars.FindString(text), ",", ""), 64)
	if err != nil {
		return
	}
	l.Price, l.Currency = &v, isoCode.FindString(text)
	if strings.HasPrefix(text, "$") {
		l.Currency = "USD"
	}
}

func (a amazon) ParseSearch(page []byte, q Query) (*Result, error) {
	d, err := doc(page)
	if err != nil {
		return nil, err
	}
	m := amazonTotal.FindSubmatch(page)
	cards := d.Find(`[data-component-type="s-search-result"]`)
	if m == nil && cards.Length() == 0 {
		return nil, errFormat
	}
	r := &Result{}
	if m != nil {
		if r.Total, _ = strconv.Atoi(string(m[1])); r.Total == 0 {
			return r, nil // whatever is on the page is advertising
		}
	}
	noPrice := 0
	cards.Each(func(_ int, s *goquery.Selection) {
		asin := s.AttrOr("data-asin", "")
		title := text(s, "[data-cy=title-recipe] a h2")
		if title == "" {
			title = text(s, "h2")
		}
		if !amazonASIN.MatchString(asin) || title == "" {
			return
		}
		l := Listing{Title: title, URL: "https://" + a.Host() + "/dp/" + asin, Image: attr(s, "img.s-image", "src"), SellerType: "business",
			Promoted: s.Find(`a[href*="/sspa/"], .puis-sponsored-label-text`).Length() > 0}
		a.price(&l, s.Find(".a-price:not(.a-text-price) .a-offscreen").First().Text())
		if l.Price == nil {
			noPrice++
		}
		if stars := text(s, "[data-cy=reviews-block] .a-icon-alt"); stars != "" {
			l.Attributes = map[string]string{"rating": stars}
		}
		r.Listings = append(r.Listings, l)
	})
	if len(r.Listings) == 0 && q.Page <= 1 {
		return nil, errFormat
	}
	r.HasMore = d.Find("a.s-pagination-next").Length() > 0
	if noPrice > 0 {
		n := strconv.Itoa(noPrice) + " product(s) on this page show no price here, usually because they are not sold to this server's country."
		if q.MinPrice != nil || q.MaxPrice != nil {
			n += " They were left out because a price filter is set."
		}
		r.Notes = append(r.Notes, n)
	}
	return r, nil
}

func (a amazon) IsListing(path string) bool { return amazonPath.MatchString(path) }

func (a amazon) ParseListing(page []byte) (*Details, error) {
	doc, err := doc(page)
	if err != nil {
		return nil, err
	}
	d := &Details{}
	if d.Title = text(doc.Selection, "#productTitle"); d.Title == "" {
		return nil, errFormat
	}
	d.SellerType, d.Attributes = "business", map[string]string{}
	a.price(&d.Listing, doc.Find("#corePriceDisplay_desktop_feature_div .aok-offscreen, #corePrice_feature_div .a-price .a-offscreen").First().Text())
	d.Seller = text(doc.Selection, "#sellerProfileTriggerId")
	for name, sel := range map[string]string{"availability": "#availability .primary-availability-message", "reviews": "#acrCustomerReviewText"} {
		if v := text(doc.Selection, sel); v != "" {
			d.Attributes[name] = v
		}
	}
	if v := attr(doc.Selection, "#acrPopover", "title"); v != "" {
		d.Attributes["rating"] = v
	}
	doc.Find("#productOverview_feature_div tr").Each(func(_ int, s *goquery.Selection) {
		c := s.Find("td")
		value := c.Eq(1).Find(".a-truncate-full")
		if value.Length() == 0 {
			value = c.Eq(1)
		}
		if k, v := squash(c.Eq(0).Text()), squash(value.First().Text()); k != "" && v != "" {
			d.Attributes[k] = v
		}
	})
	var parts []string
	doc.Find("#feature-bullets li").Each(func(_ int, s *goquery.Selection) {
		if t := squash(s.Text()); t != "" {
			parts = append(parts, "- "+t)
		}
	})
	if t := innerText(doc.Find("#productDescription")); t != "" {
		parts = append(parts, t)
	}
	d.Description = strings.Join(parts, "\n")
	var gallery []struct{ HiRes, Large string }
	if _, rest, ok := bytes.Cut(page, []byte("'colorImages'")); ok {
		if i := bytes.IndexByte(rest, '['); i >= 0 && i < 100 {
			json.NewDecoder(bytes.NewReader(rest[i:])).Decode(&gallery)
		}
	}
	for _, g := range gallery {
		if g.HiRes == "" {
			g.HiRes = g.Large
		}
		d.Images = append(d.Images, g.HiRes)
	}
	d.Images = uniq(append(d.Images, attr(doc.Selection, "#landingImage", "src"))[:max(len(d.Images), 1)])
	if d.Price == nil {
		d.Notes = append(d.Notes, "No price is shown: the product is unavailable, needs a variant to be chosen, or is not sold to this server's country.")
	}
	return d, nil
}
