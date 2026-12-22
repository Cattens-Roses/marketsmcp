package market

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
)

// pageOnly warns that finish() can only filter and sort what is on this page.
func pageOnly(r *Result, name string, q Query) {
	if q.MinPrice != nil || q.MaxPrice != nil || q.Sort != "relevance" && q.Sort != "" {
		r.Notes = append(r.Notes, name+": price filters and price sorting cover this page only and sorting by date has no effect; check later pages for more matches.")
	}
}

func amount(l *Listing, v float64, currency string) {
	unit := map[string]string{"PLN": "zł", "EUR": "€"}[currency]
	if unit == "" {
		unit = currency
	}
	l.Price, l.Currency, l.PriceText = &v, currency, strings.Replace(strconv.FormatFloat(v, 'f', 2, 64), ".", ",", 1)+" "+unit
}

// nextData decodes the state Next.js embeds in a page.
func nextData(page []byte, v any) error { return jsonAfter(page, v, `id="__NEXT_DATA__"`, ">") }

// ldProduct reads a product page from its schema.org Product block.
func ldProduct(d *goquery.Document) (*Details, error) {
	var out *Details
	d.Find(`script[type="application/ld+json"]`).EachWithBreak(func(_ int, s *goquery.Selection) bool {
		var v struct {
			Type        any `json:"@type"`
			Name        string
			Description string
			Category    string
			Brand       struct{ Name string }
			Offers      struct {
				Price         any
				PriceCurrency string
				Availability  string
				Seller        struct {
					Type string `json:"@type"`
					Name string
				}
			}
		}
		// A field of an unexpected type fails the decode but leaves the others filled in.
		json.Unmarshal([]byte(s.Text()), &v)
		if v.Type != "Product" || v.Name == "" {
			return true
		}
		out = &Details{Description: htmlText(v.Description), Images: ldImages(d)}
		out.Title, out.Seller, out.Attributes = squash(v.Name), v.Offers.Seller.Name, map[string]string{}
		switch v.Offers.Seller.Type {
		case "Person":
			out.SellerType = "private"
		case "Organization":
			out.SellerType = "business"
		}
		if p, err := strconv.ParseFloat(fmt.Sprint(v.Offers.Price), 64); err == nil && p > 0 {
			amount(&out.Listing, p, v.Offers.PriceCurrency)
		}
		for k, a := range map[string]string{"brand": v.Brand.Name, "category": v.Category, "availability": v.Offers.Availability[strings.LastIndex(v.Offers.Availability, "/")+1:]} {
			if a != "" {
				out.Attributes[k] = a
			}
		}
		return false
	})
	if out == nil {
		return nil, errFormat
	}
	return out, nil
}

// ---- Otomoto: cars and car parts are separate marketplaces on one host ----

type otomoto struct{ id, name, section string }

func (o otomoto) ID() string           { return o.id }
func (o otomoto) Name() string         { return o.name }
func (otomoto) Country() string        { return "PL" }
func (otomoto) Host() string           { return "www.otomoto.pl" }
func (otomoto) SupportsLocation() bool { return false }

// carMakes are the makes Otomoto accepts in a path.
var carMakes = strings.Fields(`abarth acura aito aiways aixam alfa-romeo alpina alpine arcfox ariel artega asia aston-martin audi austin
autobianchi avatr baic bajaj baw bentley bentu bestune biro blaval bmw brilliance bugatti buick byd cadillac
casalini caterham cenntro changan chatenet chery chery-fulwin chevrolet chrysler citroen cupra dacia daewoo
daihatsu deepal delorean denza dfm dfsk dkw dodge dongfeng doosan dr-motor ds-automobiles e-go eagle elaris
eletroride exeed exlantix faw fendt ferrari fiat fisker ford forthing foton gac gaz geely genesis gmc gwm
haval hiphi honda hongqi hummer hyundai iamelectric ich-x ineos infiniti isuzu iveco jac jaecoo jaguar jeep
jetour jinpeng kia ktm lada lamborghini lancia land-rover leapmotor levc lexus li-auto ligier lincoln lixiang
lotus lti lucid luqi lynk-and-co maextro man maserati maximus maxus maybach mazda mclaren melex mercedes-benz
mercury mg microcar mini mitsubishi morgan nio nissan nysa oldsmobile omoda opel peugeot piaggio plymouth
polestar polonez pontiac porsche ram renault rivian rolls-royce rover rox saab sarini saturn seat seres shelby
shuanghuan simca skoda skywell skyworth smart sportequipe ssangyong stelato subaru suzuki swapa swm syrena
tarpan tata tazzari tesla toyota trabant triumph tuatara uaz vanderhall vauxhall velex volkswagen volvo voyah
warszawa wartburg wey wolga xiaomi xpeng zaporozec zastawa zeekr zefir zhidou zuk`)

// splitMake takes the make out of a slug. Otomoto matches the words of a query
// loosely ("audi or a4") unless the make is given in the path. It ignores a make
// it does not know, so only listed ones may go there.
func splitMake(words string) (make, rest string) {
	padded, at, found := "-"+words+"-", -1, ""
	try := func(word, slug string) {
		i := strings.Index(padded, "-"+word+"-")
		if i >= 0 && (at < 0 || i < at || i == at && len(word) > len(found)) {
			at, found, make = i, word, slug
		}
	}
	for _, m := range carMakes {
		try(m, m)
	}
	try("vw", "volkswagen")
	try("mercedes", "mercedes-benz")
	if at < 0 {
		return "", words
	}
	return make, strings.Trim(padded[:at]+"-"+padded[at+len(found)+2:], "-")
}

func (o otomoto) SearchURL(q Query) string {
	v := url.Values{}
	if q.MinPrice != nil {
		v.Set("search[filter_float_price:from]", num(*q.MinPrice))
	}
	if q.MaxPrice != nil {
		v.Set("search[filter_float_price:to]", num(*q.MaxPrice))
	}
	if s := map[string]string{"date": "created_at_first:desc", "price_asc": "filter_float_price:asc", "price_desc": "filter_float_price:desc"}[q.Sort]; s != "" {
		v.Set("search[order]", s)
	}
	if q.Page > 1 {
		v.Set("page", strconv.Itoa(q.Page))
	}
	u, words := "https://"+o.Host()+"/"+o.section, slug(q.Text)
	if o.section == "osobowe" {
		var make string
		if make, words = splitMake(words); make != "" {
			u += "/" + make
		}
	}
	if words != "" {
		u += "/q-" + url.PathEscape(words)
	}
	if len(v) > 0 {
		u += "?" + v.Encode()
	}
	return u
}

type otomotoSearch struct {
	TotalCount int
	PageInfo   struct{ PageSize, CurrentOffset int }
	Edges      *[]struct {
		Vas  struct{ IsPromoted bool }
		Node struct {
			Title, URL, CreatedAt, ShortDescription string
			Location                                struct{ City, Region struct{ Name string } }
			Thumbnail                               struct{ X2 string }
			Price                                   struct {
				Amount struct{ Value, CurrencyCode string }
			}
			Parameters []struct{ Key, DisplayValue string }
			SellerLink struct{ Name string }
			Seller     struct {
				Type string `json:"__typename"`
			}
		}
	}
}

func (o otomoto) ParseSearch(page []byte, q Query) (*Result, error) {
	var state struct {
		Props struct {
			PageProps struct {
				UrqlState map[string]struct{ Data string }
			}
		}
	}
	if err := nextData(page, &state); err != nil {
		return nil, err
	}
	var s otomotoSearch
	for _, e := range state.Props.PageProps.UrqlState {
		var v struct{ AdvertSearch otomotoSearch }
		if json.Unmarshal([]byte(e.Data), &v) == nil && v.AdvertSearch.Edges != nil {
			s = v.AdvertSearch
		}
	}
	if s.Edges == nil {
		return nil, errFormat
	}
	r := &Result{Total: s.TotalCount, HasMore: s.PageInfo.CurrentOffset+s.PageInfo.PageSize < s.TotalCount}
	for _, e := range *s.Edges {
		n := e.Node
		u, err := url.Parse(n.URL)
		if err != nil || !o.IsListing(u.Path) {
			continue
		}
		l := Listing{Title: squash(n.Title), URL: n.URL, Location: joined(n.Location.City.Name, n.Location.Region.Name), PostedAt: n.CreatedAt,
			Seller: n.SellerLink.Name, SellerType: otomotoSeller(n.Seller.Type), Image: n.Thumbnail.X2, Promoted: e.Vas.IsPromoted, Attributes: map[string]string{}}
		if v, err := strconv.ParseFloat(n.Price.Amount.Value, 64); err == nil {
			amount(&l, v, n.Price.Amount.CurrencyCode)
		}
		for _, p := range n.Parameters {
			if p.DisplayValue != "" {
				l.Attributes[p.Key] = p.DisplayValue
			}
		}
		if d := squash(n.ShortDescription); d != "" {
			l.Attributes["summary"] = d
		}
		r.Listings = append(r.Listings, l)
	}
	if len(*s.Edges) > 0 && len(r.Listings) == 0 {
		return nil, errFormat
	}
	if make, rest := splitMake(slug(q.Text)); o.section == "osobowe" && make == "" && strings.Contains(rest, "-") && len(r.Listings) > 0 {
		r.Notes = append(r.Notes, "Otomoto may match only some of the words when the query has no car make; add one, for example \"volkswagen golf gti\".")
	}
	return r, nil
}

func joined(parts ...string) string { return strings.Join(uniq(parts), ", ") }

func otomotoSeller(kind string) string {
	switch {
	case strings.HasPrefix(strings.ToLower(kind), "private"):
		return "private"
	case strings.HasPrefix(strings.ToLower(kind), "professional"):
		return "business"
	}
	return ""
}

func (o otomoto) IsListing(path string) bool {
	return strings.HasPrefix(path, "/"+o.section+"/oferta/") && strings.HasSuffix(path, ".html")
}

func (o otomoto) ParseListing(page []byte) (*Details, error) {
	var state struct {
		Props struct {
			PageProps struct {
				Advert struct {
					Status, Title, Description, CreatedAt string
					Price                                 struct{ Value, Currency string }
					Images                                struct{ Photos []struct{ URL string } }
					Seller                                struct {
						Type, Name string
						Location   struct{ City, Region string }
					}
					Details []struct{ Label, Value string }
				}
			}
		}
	}
	if err := nextData(page, &state); err != nil {
		return nil, err
	}
	a := state.Props.PageProps.Advert
	if a.Title == "" {
		return nil, errFormat
	}
	active := a.Status == "ACTIVE"
	d := &Details{Description: htmlText(strings.ReplaceAll(a.Description, "\n", "<br>")), Active: &active}
	d.Title, d.PostedAt, d.Seller, d.SellerType = squash(a.Title), a.CreatedAt, a.Seller.Name, otomotoSeller(a.Seller.Type)
	d.Location, d.Attributes = joined(a.Seller.Location.City, a.Seller.Location.Region), map[string]string{}
	if v, err := strconv.ParseFloat(a.Price.Value, 64); err == nil {
		amount(&d.Listing, v, a.Price.Currency)
	}
	for _, x := range a.Details {
		if x.Value != "" && squash(x.Value) != d.Title {
			d.Attributes[x.Label] = squash(x.Value)
		}
	}
	if d.Description == "" {
		d.Notes = append(d.Notes, "The seller gave no description.")
	}
	for _, p := range a.Images.Photos {
		d.Images = append(d.Images, p.URL)
	}
	return d, nil
}

// ---- Marktplaats and 2dehands, one platform ----

type marktplaats struct{ id, name, country string }

func (m marktplaats) ID() string           { return m.id }
func (m marktplaats) Name() string         { return m.name }
func (m marktplaats) Country() string      { return m.country }
func (m marktplaats) Host() string         { return "www." + m.id }
func (marktplaats) SupportsLocation() bool { return false }

// SearchURL has no price or order: the site applies those in the browser, through
// an API that its robots.txt closes to automated clients.
func (m marktplaats) SearchURL(q Query) string {
	u := "https://" + m.Host() + "/q/" + strings.ReplaceAll(url.PathEscape(squash(strings.ReplaceAll(q.Text, "/", " "))), "%20", "+") + "/"
	if q.Page > 1 {
		u += "p/" + strconv.Itoa(q.Page) + "/"
	}
	return u
}

func (m marktplaats) ParseSearch(page []byte, q Query) (*Result, error) {
	var state struct {
		Props struct {
			PageProps struct {
				SearchRequestAndResponse struct {
					TotalResultCount     *int
					MaxAllowedPageNumber int
					Listings             []struct {
						Title, Description, Date, PriorityProduct, VipURL string
						PriceInfo                                         struct {
							PriceCents float64
							PriceType  string
						}
						Location           struct{ CityName, CountryName string }
						Pictures           []struct{ LargeURL string }
						SellerInformation  struct{ SellerName string }
						ExtendedAttributes []struct{ Key, Value string }
						Reserved           bool
					}
				}
			}
		}
	}
	if err := nextData(page, &state); err != nil {
		return nil, err
	}
	s := state.Props.PageProps.SearchRequestAndResponse
	if s.TotalResultCount == nil {
		return nil, errFormat
	}
	r := &Result{Total: *s.TotalResultCount, HasMore: q.Page < s.MaxAllowedPageNumber}
	for _, a := range s.Listings {
		if !m.IsListing(a.VipURL) {
			continue // links to other sites
		}
		l := Listing{Title: squash(a.Title), URL: "https://" + m.Host() + a.VipURL, Location: joined(a.Location.CityName, a.Location.CountryName), PostedAt: a.Date,
			Seller: a.SellerInformation.SellerName, Promoted: a.PriorityProduct != "NONE" && a.PriorityProduct != "", Attributes: map[string]string{}}
		if len(a.Pictures) > 0 {
			l.Image = a.Pictures[0].LargeURL
		}
		if (a.PriceInfo.PriceType == "FIXED" || a.PriceInfo.PriceType == "MIN_BID") && a.PriceInfo.PriceCents > 0 {
			amount(&l, a.PriceInfo.PriceCents/100, "EUR")
		}
		if t := a.PriceInfo.PriceType; t != "FIXED" && t != "" {
			l.Attributes["price_type"] = strings.ToLower(t) // min_bid: the price is where bidding starts
		}
		if a.Reserved {
			l.Attributes["reserved"] = "yes"
		}
		for _, x := range a.ExtendedAttributes {
			l.Attributes[x.Key] = x.Value
		}
		if t := squash(a.Description); t != "" && t != l.Title {
			l.Attributes["summary"] = t
		}
		r.Listings = append(r.Listings, l)
	}
	if len(s.Listings) > 0 && len(r.Listings) == 0 {
		return nil, errFormat
	}
	pageOnly(r, m.name, q)
	return r, nil
}

var marktplaatsPath = regexp.MustCompile(`^/v/[^/]+/[^/]+/[am]\d+-[^/]+$`)

func (marktplaats) IsListing(path string) bool { return marktplaatsPath.MatchString(path) }

func (marktplaats) ParseListing(page []byte) (*Details, error) {
	d, err := doc(page)
	if err != nil {
		return nil, err
	}
	return ldProduct(d)
}

// ---- Proshop ----

type proshop struct{}

func (proshop) ID() string             { return "proshop.pl" }
func (proshop) Name() string           { return "Proshop" }
func (proshop) Country() string        { return "PL" }
func (proshop) Host() string           { return "www.proshop.pl" }
func (proshop) SupportsLocation() bool { return false }

// SearchNotFoundIsPage reports that Proshop sends its "no results" page as a 404.
func (proshop) SearchNotFoundIsPage() bool { return true }

// SearchURL uses the two parameters robots.txt allows. s must come first.
func (p proshop) SearchURL(q Query) string {
	u := "https://" + p.Host() + "/?s=" + url.QueryEscape(q.Text)
	if q.Page > 1 {
		u += "&pn=" + strconv.Itoa(q.Page)
	}
	return u
}

func (p proshop) ParseSearch(page []byte, q Query) (*Result, error) {
	d, err := doc(page)
	if err != nil {
		return nil, err
	}
	r := &Result{}
	d.Find("li.site-productlist-item").Each(func(_ int, s *goquery.Selection) {
		path := attr(s, "a.site-product-link", "href")
		if !p.IsListing(path) {
			return
		}
		l := Listing{Title: text(s, "[product-display-name]"), URL: "https://" + p.Host() + path, Seller: "Proshop", SellerType: "business"}
		priced(&l, text(s, ".site-currency-lg"), "PLN")
		if src := attr(s, "a.show img", "src"); strings.HasPrefix(src, "/") {
			l.Image = "https://" + p.Host() + src
		}
		if a := text(s, ".site-stock-text"); a != "" {
			l.Attributes = map[string]string{"availability": a}
		}
		r.Listings = append(r.Listings, l)
	})
	if len(r.Listings) == 0 && !strings.Contains(d.Find("h1").Text(), "Nie znaleziono") {
		return nil, errFormat
	}
	next := "pn=" + strconv.Itoa(q.Page+1)
	d.Find("a[href*='pn=']").EachWithBreak(func(_ int, s *goquery.Selection) bool {
		r.HasMore = strings.HasSuffix(s.AttrOr("href", ""), next)
		return !r.HasMore
	})
	pageOnly(r, p.Name(), q)
	return r, nil
}

var proshopPath = regexp.MustCompile(`^/[^/]+/[^/]+/\d+$`)

func (proshop) IsListing(path string) bool { return proshopPath.MatchString(path) }

func (p proshop) ParseListing(page []byte) (*Details, error) {
	d, err := doc(page)
	if err != nil {
		return nil, err
	}
	out, err := ldProduct(d)
	if err != nil {
		return nil, err
	}
	if full := innerText(d.Find("#descriptionItemsAccordion")); full != "" {
		out.Description = full
	}
	for i, img := range out.Images {
		out.Images[i] = strings.Replace(img, "https:/Images/", "https://"+p.Host()+"/Images/", 1) // the site's own typo
	}
	return out, nil
}

// ---- Kamami ----

type kamami struct{}

func (kamami) ID() string             { return "kamami.pl" }
func (kamami) Name() string           { return "Kamami" }
func (kamami) Country() string        { return "PL" }
func (kamami) Host() string           { return "kamami.pl" }
func (kamami) SupportsLocation() bool { return false }

// SearchURL leaves out order, which robots.txt disallows.
func (p kamami) SearchURL(q Query) string {
	v := url.Values{"s": {q.Text}}
	if q.Page > 1 {
		v.Set("page", strconv.Itoa(q.Page))
	}
	return "https://" + p.Host() + "/szukaj?" + v.Encode()
}

func (p kamami) ParseSearch(page []byte, q Query) (*Result, error) {
	d, err := doc(page)
	if err != nil {
		return nil, err
	}
	r := &Result{}
	cards := d.Find("#js-product-list article.product-miniature")
	cards.Each(func(_ int, s *goquery.Selection) {
		a := s.Find(".product-title a").First()
		u, err := url.Parse(a.AttrOr("href", ""))
		if err != nil || !p.IsListing(u.Path) || strings.HasPrefix(u.Path, "/wycofane-z-oferty/") { // withdrawn products
			return
		}
		l := Listing{Title: squash(a.Text()), URL: "https://" + p.Host() + u.EscapedPath(), Seller: "Kamami", SellerType: "business", Image: attr(s, ".product-image img", "src")}
		priced(&l, text(s, ".price"), "PLN")
		if t := text(s, ".description_short"); t != "" {
			l.Attributes = map[string]string{"summary": t}
		}
		r.Listings = append(r.Listings, l)
	})
	if cards.Length() == 0 && d.Find("#js-product-list .page-not-found").Length() == 0 {
		return nil, errFormat
	}
	r.HasMore = d.Find("link[rel=next]").Length() > 0
	pageOnly(r, p.Name(), q)
	return r, nil
}

var kamamiPath = regexp.MustCompile(`^/[^/]+/\d+-[^/]+\.html$`)

func (kamami) IsListing(path string) bool { return kamamiPath.MatchString(path) }

func (kamami) ParseListing(page []byte) (*Details, error) {
	d, err := doc(page)
	if err != nil {
		return nil, err
	}
	out, err := ldProduct(d)
	if err != nil {
		return nil, err
	}
	if full := innerText(d.Find("#description .product-description")); full != "" {
		out.Description = full
	}
	return out, nil
}

// ---- Thomann ----

type thomann struct{}

func (thomann) ID() string             { return "thomann.pl" }
func (thomann) Name() string           { return "Thomann" }
func (thomann) Country() string        { return "DE" }
func (thomann) Host() string           { return "www.thomann.pl" }
func (thomann) SupportsLocation() bool { return false }

// SearchURL leaves out filters, which robots.txt disallows.
func (p thomann) SearchURL(q Query) string {
	v := url.Values{"sw": {q.Text}}
	if q.Page > 1 {
		v.Set("pg", strconv.Itoa(q.Page))
	}
	return "https://" + p.Host() + "/search_dir.html?" + v.Encode()
}

func (p thomann) ParseSearch(page []byte, q Query) (*Result, error) {
	var state []struct {
		ArticleListsSettings struct {
			Articles []struct {
				RelativeLink, Manufacturer, Model string
				Price                             struct {
					Primary struct {
						RawPrice string
						Currency struct{ Key string }
					}
				}
				Availability struct{ TextShort string }
				Rating       struct{ Rating, Count float64 }
				Texts        struct{ SubTitle string }
				MainImage    struct{ FileName string }
			}
		}
		PagingSettings struct{ CurrentPage, LastPage int }
	}
	r := &Result{}
	if jsonAfter(page, &state, "bootstrapModule('search.index',") != nil || len(state) == 0 {
		switch {
		case bytes.Contains(page, []byte("bootstrapModule('search.noResults'")):
			return r, nil
		case bytes.Contains(page, []byte("fx-content-search")), !bytes.Contains(page, []byte("thomann")):
			return nil, errFormat
		}
		return nil, errThomannCategory
	}
	for _, a := range state[0].ArticleListsSettings.Articles {
		path, _, _ := strings.Cut("/"+strings.TrimPrefix(a.RelativeLink, "/"), "?")
		if !p.IsListing(path) {
			continue
		}
		l := Listing{Title: squash(a.Manufacturer + " " + a.Model), URL: "https://" + p.Host() + path, Seller: "Thomann", SellerType: "business", Attributes: map[string]string{}}
		if v, err := strconv.ParseFloat(a.Price.Primary.RawPrice, 64); err == nil {
			amount(&l, v, a.Price.Primary.Currency.Key)
		}
		if a.MainImage.FileName != "" {
			l.Image = "https://thumbs.static-thomann.de/thumb/thumb220x220/pics/prod/" + a.MainImage.FileName
		}
		if a.Rating.Count > 0 {
			l.Attributes["rating"] = strconv.FormatFloat(a.Rating.Rating/2, 'f', 1, 64) + "/5 (" + num(a.Rating.Count) + ")"
		}
		for k, t := range map[string]string{"availability": a.Availability.TextShort, "summary": a.Texts.SubTitle} {
			if t != "" {
				l.Attributes[k] = squash(t)
			}
		}
		r.Listings = append(r.Listings, l)
	}
	if len(r.Listings) == 0 {
		return nil, errFormat
	}
	r.HasMore = state[0].PagingSettings.CurrentPage < state[0].PagingSettings.LastPage
	pageOnly(r, p.Name(), q)
	return r, nil
}

var errThomannCategory = errors.New("the query is so general that the shop opened a category page instead of results; use a more specific one, such as a brand and model")

var thomannPath = regexp.MustCompile(`^/[a-z0-9_-]+\.htm$`)

func (thomann) IsListing(path string) bool { return thomannPath.MatchString(path) }

func (thomann) ParseListing(page []byte) (*Details, error) {
	d, err := doc(page)
	if err != nil {
		return nil, err
	}
	out := &Details{Description: innerText(d.Find("[itemprop=description]"))}
	out.Title, out.Seller, out.SellerType = text(d.Selection, "h1[itemprop=name]"), "Thomann", "business"
	if out.Title == "" {
		return nil, errFormat
	}
	if v, err := strconv.ParseFloat(attr(d.Selection, "meta[itemprop=price]", "content"), 64); err == nil {
		amount(&out.Listing, v, attr(d.Selection, "meta[itemprop=priceCurrency]", "content"))
	}
	if img := attr(d.Selection, "meta[property='og:image']", "content"); img != "" {
		out.Images = []string{img}
	}
	return out, nil
}
