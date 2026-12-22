package market

import (
	"bytes"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
)

func doc(page []byte) (*goquery.Document, error) {
	return goquery.NewDocumentFromReader(bytes.NewReader(page))
}

func text(s *goquery.Selection, sel string) string { return squash(s.Find(sel).First().Text()) }

func attr(s *goquery.Selection, sel, name string) string {
	return strings.TrimSpace(s.Find(sel).First().AttrOr(name, ""))
}

func innerText(s *goquery.Selection) string {
	h, _ := s.First().Html()
	return htmlText(h)
}

func priced(l *Listing, text, currency string) {
	l.PriceText = squash(text)
	if l.Price = parsePrice(text); l.Price != nil {
		l.Currency = currency
	}
}

func uniq(in []string) []string {
	seen, out := map[string]bool{}, []string{}
	for _, s := range in {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// ---- Allegro Lokalnie ----

type allegroLokalnie struct{}

var allegroCity = regexp.MustCompile(` w mieście (.+?)\. `)

func (allegroLokalnie) ID() string             { return "allegrolokalnie.pl" }
func (allegroLokalnie) Name() string           { return "Allegro Lokalnie" }
func (allegroLokalnie) Country() string        { return "PL" }
func (allegroLokalnie) Host() string           { return "allegrolokalnie.pl" }
func (allegroLokalnie) SupportsLocation() bool { return false }

func (p allegroLokalnie) SearchURL(q Query) string {
	v := url.Values{}
	if q.MinPrice != nil {
		v.Set("price_from", num(*q.MinPrice))
	}
	if q.MaxPrice != nil {
		v.Set("price_to", num(*q.MaxPrice))
	}
	switch q.Sort {
	case "date":
		v.Set("sort", "startingTime-desc")
	case "price_asc":
		v.Set("sort", "price-asc")
	case "price_desc":
		v.Set("sort", "price-desc")
	}
	if q.Page > 1 {
		v.Set("page", strconv.Itoa(q.Page))
	}
	u := "https://" + p.Host() + "/oferty/q/" + url.PathEscape(q.Text)
	if len(v) > 0 {
		u += "?" + v.Encode()
	}
	return u
}

func allegroSeller(s *goquery.Selection) string {
	switch {
	case s.Find(".ml-badges__badge--c2c").Length() > 0:
		return "private"
	case s.Find(".ml-badges__badge--b2c").Length() > 0:
		return "business"
	}
	return ""
}

func (p allegroLokalnie) ParseSearch(page []byte, q Query) (*Result, error) {
	d, err := doc(page)
	if err != nil {
		return nil, err
	}
	r := &Result{}
	d.Find(".mlc-itembox__container").Each(func(_ int, s *goquery.Selection) {
		href := attr(s, "a.mlc-itembox", "href")
		if !strings.HasPrefix(href, "/oferta/") {
			return // ads that lead to allegro.pl
		}
		l := Listing{Title: text(s, ".mlc-itembox__title"), URL: "https://" + p.Host() + href,
			Location: text(s, ".mlc-itembox__location [itemprop=address], .mlc-itembox__location address"),
			Image:    attr(s, "img[itemprop=image]", "src"), OfferType: text(s, ".mlc-itembox__offer-type"),
			SellerType: allegroSeller(s), Promoted: s.Find(".mlc-itembox__promoted-button").Length() > 0}
		if l.Location == "" {
			l.Location = text(s, ".mlc-itembox__location")
		}
		priced(&l, s.Find(".mlc-itembox__price .ml-offer-price").First().Text(), "PLN")
		s.Find(".mlc-itembox__params__param").Each(func(_ int, x *goquery.Selection) {
			if k, v, ok := strings.Cut(squash(x.Text()), ":"); ok {
				if l.Attributes == nil {
					l.Attributes = map[string]string{}
				}
				l.Attributes[k] = strings.TrimSpace(v)
			}
		})
		r.Listings = append(r.Listings, l)
	})
	if len(r.Listings) == 0 && q.Page <= 1 && d.Find(".mlc-no-offers-to-show").Length() == 0 {
		return nil, errFormat
	}
	pages, _ := strconv.Atoi(attr(d.Selection, ".ml-pagination__input", "max"))
	r.HasMore = q.Page < pages
	return r, nil
}

func (allegroLokalnie) IsListing(path string) bool { return strings.HasPrefix(path, "/oferta/") }

func (p allegroLokalnie) ParseListing(page []byte) (*Details, error) {
	doc, err := doc(page)
	if err != nil {
		return nil, err
	}
	d := &Details{}
	d.Title = attr(doc.Selection, `meta[itemprop=name]`, "content")
	if d.Title == "" {
		return nil, errFormat
	}
	priced(&d.Listing, doc.Find(".ml-offer-price").First().Text(), "PLN")
	if m := allegroCity.FindStringSubmatch(attr(doc.Selection, `meta[itemprop=description]`, "content")); m != nil {
		d.Location = m[1]
	}
	d.SellerType = allegroSeller(doc.Find(".mlc-offer-mobile-overview__badges"))
	d.Description = innerText(doc.Find(".mlc-offer__description"))
	doc.Find(`[itemprop=image] meta[itemprop=url]`).Each(func(_ int, s *goquery.Selection) {
		d.Images = append(d.Images, s.AttrOr("content", ""))
	})
	d.Images = uniq(d.Images)
	return d, nil
}

// ---- Sprzedajemy.pl ----

type sprzedajemy struct{}

func (sprzedajemy) ID() string             { return "sprzedajemy.pl" }
func (sprzedajemy) Name() string           { return "Sprzedajemy.pl" }
func (sprzedajemy) Country() string        { return "PL" }
func (sprzedajemy) Host() string           { return "sprzedajemy.pl" }
func (sprzedajemy) SupportsLocation() bool { return false }

func (p sprzedajemy) SearchURL(q Query) string {
	v := url.Values{"inp_text[v]": {q.Text}}
	if q.MinPrice != nil {
		v.Set("inp_price[from]", num(*q.MinPrice))
	}
	if q.MaxPrice != nil {
		v.Set("inp_price[to]", num(*q.MaxPrice))
	}
	switch q.Sort {
	case "date":
		v.Set("sort", "inp_srt_date_d")
	case "price_asc":
		v.Set("sort", "inp_srt_price_a")
	case "price_desc":
		v.Set("sort", "inp_srt_price_d")
	}
	if q.Page > 1 {
		v.Set("offset", strconv.Itoa((q.Page-1)*30))
	}
	return "https://" + p.Host() + "/wszystkie-ogloszenia?" + v.Encode()
}

func sprzedajemySeller(s *goquery.Selection) string {
	if s.Find(".seller-type-info--private").Length() > 0 {
		return "private"
	}
	if s.Find(".seller-type-info").Length() > 0 {
		return "business"
	}
	return ""
}

func (p sprzedajemy) ParseSearch(page []byte, q Query) (*Result, error) {
	d, err := doc(page)
	if err != nil {
		return nil, err
	}
	r := &Result{}
	d.Find("article.element").Each(func(_ int, s *goquery.Selection) {
		href := attr(s, "h2.title a.offerLink", "href")
		if !p.IsListing(href) {
			return
		}
		l := Listing{Title: text(s, "h2.title a.offerLink"), URL: "https://" + p.Host() + href,
			Location: text(s, ".location .city"), PostedAt: attr(s, "time.time", "datetime"),
			Image: attr(s, ".photo img", "src"), SellerType: sprzedajemySeller(s)}
		priced(&l, s.Find(".pricing .price").First().Text(), "PLN")
		r.Listings = append(r.Listings, l)
	})
	// An empty result has no list at all, so the search box proves the page is real.
	if len(r.Listings) == 0 && d.Find(`input[name="inp_text[v]"]`).Length() == 0 {
		return nil, errFormat
	}
	next := "offset=" + strconv.Itoa(q.Page*30)
	d.Find("a[href*='offset=']").EachWithBreak(func(_ int, s *goquery.Selection) bool {
		href := s.AttrOr("href", "") + "&"
		r.HasMore = strings.Contains(href, next+"&")
		return !r.HasMore
	})
	return r, nil
}

func (sprzedajemy) IsListing(path string) bool {
	i := strings.LastIndex(path, "-nr")
	if i < 1 || strings.Count(path, "/") != 1 {
		return false
	}
	_, err := strconv.ParseUint(path[i+3:], 10, 64)
	return err == nil
}

func (p sprzedajemy) ParseListing(page []byte) (*Details, error) {
	doc, err := doc(page)
	if err != nil {
		return nil, err
	}
	d := &Details{}
	d.Title = text(doc.Selection, "h1")
	desc := doc.Find(".offerDescription")
	if d.Title == "" || desc.Length() == 0 {
		return nil, errFormat
	}
	d.Description = innerText(desc)
	priced(&d.Listing, doc.Find(".offer-price-box strong.price").First().Text(), "PLN")
	d.SellerType = sprzedajemySeller(doc.Selection)
	d.Seller = text(doc.Selection, ".userInfo .username .name")
	d.Attributes = map[string]string{}
	doc.Find(".attribute-list .item").Each(func(_ int, s *goquery.Selection) {
		if k, v := text(s, "span"), text(s, "strong"); k != "" && v != "" {
			d.Attributes[k] = v
		}
	})
	d.Images = ldImages(doc)
	return d, nil
}

// ---- Kleinanzeigen ----

type kleinanzeigen struct{}

func (kleinanzeigen) ID() string             { return "kleinanzeigen.de" }
func (kleinanzeigen) Name() string           { return "Kleinanzeigen" }
func (kleinanzeigen) Country() string        { return "DE" }
func (kleinanzeigen) Host() string           { return "www.kleinanzeigen.de" }
func (kleinanzeigen) SupportsLocation() bool { return false }

func (p kleinanzeigen) SearchURL(q Query) string {
	u := "https://" + p.Host() + "/s-"
	if q.Sort == "price_asc" {
		u += "sortierung:preis/"
	}
	if q.MinPrice != nil || q.MaxPrice != nil {
		// Whole euros only; finish() applies the exact bounds.
		lo, hi := "", ""
		if q.MinPrice != nil {
			lo = strconv.Itoa(int(*q.MinPrice))
		}
		if q.MaxPrice != nil {
			hi = strconv.Itoa(int(*q.MaxPrice + 0.999))
		}
		u += "preis:" + lo + ":" + hi + "/"
	}
	if q.Page > 1 {
		u += "seite:" + strconv.Itoa(q.Page) + "/"
	}
	return u + slug(q.Text) + "/k0"
}

func (p kleinanzeigen) ParseSearch(page []byte, q Query) (*Result, error) {
	d, err := doc(page)
	if err != nil {
		return nil, err
	}
	r := &Result{}
	d.Find("article[data-adid]").Each(func(_ int, s *goquery.Selection) {
		href := s.AttrOr("data-href", "")
		if !p.IsListing(href) {
			return
		}
		l := Listing{Title: text(s, "h3"), URL: "https://" + p.Host() + href, Image: attr(s, "[data-image-container] img", "src")}
		// The utility classes carry no meaning, so fields are found by shape.
		s.Find("p").EachWithBreak(func(_ int, x *goquery.Selection) bool {
			t := squash(x.Text())
			if len(t) < 40 && (strings.Contains(t, "€") || t == "VB" || t == "Zu verschenken") {
				priced(&l, t, "EUR")
				if t == "Zu verschenken" {
					l.Price, l.Currency = new(float64), "EUR"
				}
				return false
			}
			return true
		})
		s.Find("span").EachWithBreak(func(_ int, x *goquery.Selection) bool {
			t := squash(x.Text())
			if len(t) > 6 && len(strings.TrimLeft(t[:5], "0123456789")) == 0 && t[5] == ' ' {
				l.Location = t
				return false
			}
			return true
		})
		if s.Find(`a[href^="/pro/"]`).Length() > 0 {
			l.SellerType = "business"
			l.Seller = squash(s.Find(`a[href^="/pro/"]`).Last().Text())
		}
		r.Listings = append(r.Listings, l)
	})
	if len(r.Listings) == 0 && d.Find("#srp-breadcrumb-summary, #site-search-query").Length() == 0 {
		return nil, errFormat
	}
	if _, after, ok := strings.Cut(text(d.Selection, "#srp-breadcrumb-summary"), " von "); ok {
		if t := parsePrice(after); t != nil {
			r.Total = int(*t)
		}
	}
	r.HasMore = d.Find(`a[href*="seite:`+strconv.Itoa(q.Page+1)+`/"]`).Length() > 0
	if q.Sort == "price_desc" {
		r.Notes = append(r.Notes, "Kleinanzeigen cannot sort by highest price, so only this page was sorted; use min_price to reach expensive listings.")
	}
	return r, nil
}

func (kleinanzeigen) IsListing(path string) bool { return strings.HasPrefix(path, "/s-anzeige/") }

func (p kleinanzeigen) ParseListing(page []byte) (*Details, error) {
	doc, err := doc(page)
	if err != nil {
		return nil, err
	}
	d := &Details{}
	title := doc.Find("#viewad-title").First().Clone()
	title.Find("span").Remove() // hidden "reserved"/"sold" labels
	if d.Title = squash(title.Text()); d.Title == "" {
		return nil, errFormat
	}
	priced(&d.Listing, doc.Find("#viewad-price").First().Text(), "EUR")
	d.Location = text(doc.Selection, "#viewad-locality")
	d.PostedAt = text(doc.Selection, "#viewad-extra-info span")
	d.Seller = text(doc.Selection, ".userprofile-vip")
	d.Description = innerText(doc.Find("#viewad-description-text"))
	d.Attributes = map[string]string{}
	doc.Find(".addetailslist--detail").Each(func(_ int, s *goquery.Selection) {
		v := text(s, ".addetailslist--detail--value")
		if k := strings.TrimSpace(strings.TrimSuffix(squash(s.Text()), v)); k != "" && v != "" {
			d.Attributes[k] = v
		}
	})
	doc.Find("img[data-imgsrc]").Each(func(_ int, s *goquery.Selection) {
		d.Images = append(d.Images, s.AttrOr("data-imgsrc", ""))
	})
	d.Images = uniq(d.Images)
	return d, nil
}
