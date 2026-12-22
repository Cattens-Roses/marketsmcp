package market

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func provider(t *testing.T, id string) Provider {
	t.Helper()
	for _, p := range All() {
		if p.ID() == id {
			return p
		}
	}
	t.Fatalf("no provider %s", id)
	return nil
}

func ptr(f float64) *float64 { return &f }

func TestParsePrice(t *testing.T) {
	for in, want := range map[string]float64{"1 469,99 zł": 1469.99, "1.234 € VB": 1234, "2\u00a0399\u00a0zł": 2399, "160": 160, "17 850 lei": 17850} {
		if got := parsePrice(in); got == nil || *got != want {
			t.Errorf("parsePrice(%q) = %v, want %v", in, got, want)
		}
	}
	if got := parsePrice("Zamienię"); got != nil {
		t.Errorf("no digits should give no price, got %v", *got)
	}
}

func TestSearchURL(t *testing.T) {
	q := Query{Text: "Żółta łódź/2", Location: "Łódź", MinPrice: ptr(10), MaxPrice: ptr(99.5), Sort: "price_asc", Page: 2}
	for id, want := range map[string]string{
		"olx.pl":             "https://www.olx.pl/lodz/q-zolta-lodz2/?page=2&search%5Bfilter_float_price%3Afrom%5D=10&search%5Bfilter_float_price%3Ato%5D=99.5&search%5Border%5D=filter_float_price%3Aasc",
		"allegrolokalnie.pl": "https://allegrolokalnie.pl/oferty/q/%C5%BB%C3%B3%C5%82ta%20%C5%82%C3%B3d%C5%BA%2F2?page=2&price_from=10&price_to=99.5&sort=price-asc",
		"sprzedajemy.pl":     "https://sprzedajemy.pl/wszystkie-ogloszenia?inp_price%5Bfrom%5D=10&inp_price%5Bto%5D=99.5&inp_text%5Bv%5D=%C5%BB%C3%B3%C5%82ta+%C5%82%C3%B3d%C5%BA%2F2&offset=30&sort=inp_srt_price_a",
		"empik.com":          "https://www.empik.com/szukaj/produkt?q=%C5%BB%C3%B3%C5%82ta+%C5%82%C3%B3d%C5%BA%2F2&start=61",
		"amazon.pl":          "https://www.amazon.pl/s?high-price=99.5&k=%C5%BB%C3%B3%C5%82ta+%C5%82%C3%B3d%C5%BA%2F2&low-price=10&page=2&s=price-asc-rank",
		"aliexpress.com":     "https://www.aliexpress.com/w/wholesale-zolta-lodz2.html?SortType=price_asc&maxPrice=99.5&minPrice=10&page=2",
		"kleinanzeigen.de":   "https://www.kleinanzeigen.de/s-sortierung:preis/preis:10:100/seite:2/zolta-lodz2/k0",
	} {
		if got := provider(t, id).SearchURL(q); got != want {
			t.Errorf("%s\n got %s\nwant %s", id, got, want)
		}
	}
	if got := provider(t, "olx.ua").SearchURL(Query{Text: "ноутбук"}); !strings.HasSuffix(got, "/uk/list/q-%D0%BD%D0%BE%D1%83%D1%82%D0%B1%D1%83%D0%BA/") {
		t.Errorf("Cyrillic was lost: %s", got)
	}
}

func olxPage(state string) []byte {
	lit, _ := json.Marshal(state)
	return []byte(`<script>window.__PRERENDERED_STATE__= ` + string(lit) + `;</script>`)
}

func TestOLX(t *testing.T) {
	p := provider(t, "olx.pl")
	r, err := p.ParseSearch(olxPage(`{"listing":{"listing":{"totalElements":90,"totalPages":3,"ads":[
		{"title":"A \"quoted\" one","url":"https://www.olx.pl/d/oferta/a-ID1.html","isBusiness":true,"price":{"displayValue":"500 zł","regularPrice":{"value":500,"currencyCode":"PLN"}},"location":{"pathName":"Toruń"},"params":[{"name":"Stan","value":"Nowe"}],"photos":["https://x/1"]},
		{"title":"Swap","url":"https://www.olx.pl/d/oferta/b-ID2.html","price":{"displayValue":"Zamienię","regularPrice":null}},
		{"title":"Gift","url":"https://www.olx.pl/d/oferta/c-ID3.html","price":{"free":true,"displayValue":"Za darmo"}}]}}}`), Query{Page: 1})
	if err != nil {
		t.Fatal(err)
	}
	a := r.Listings[0]
	if a.Title != `A "quoted" one` || *a.Price != 500 || a.Currency != "PLN" || a.SellerType != "business" || a.Attributes["Stan"] != "Nowe" || !r.HasMore || r.Total != 90 {
		t.Errorf("wrong listing: %+v", a)
	}
	if r.Listings[1].Price != nil || r.Listings[2].Price == nil || *r.Listings[2].Price != 0 {
		t.Error("a swap has no price and a gift costs 0")
	}
	d, err := p.ParseListing(olxPage(`{"ad":{"ad":{"title":"T","description":"one<br />\n<br />\n<b>two</b> &amp; three","isActive":false}}}`))
	if err != nil || d.Description != "one\n\ntwo & three" || *d.Active {
		t.Errorf("%+v %v", d, err)
	}
}

const (
	allegroHTML = `<article class="mlc-itembox__container"><a href="/oferta/x-1" class="mlc-card mlc-itembox"><h3 class="mlc-itembox__title">Radio </h3>
		<li class="mlc-itembox__params__param">Marka: <span>Unitra</span></li><div class="mlc-itembox__price"><span class="ml-offer-price"><span>1 469</span><span>,99</span><span>&nbsp;zł</span></span></div>
		<li class="ml-badges__badge--c2c">x</li><div class="mlc-itembox__location"><address itemprop="address">Poznań</address></div></a></article>
		<article class="mlc-itembox__container"><a href="https://allegro.pl/ad" class="mlc-itembox">sponsored</a></article><input class="ml-pagination__input" min="1" max="30" value="1">`
	sprzedajemyHTML = `<input name="inp_text[v]"><article class="element"><h2 class="title"><a class="offerLink" href="/radio-lodz-2-ab-nr123">Radio</a></h2>
		<div class="pricing"><span class="price">555 zł</span></div><div class="seller-type-info seller-type-info--private"></div><time class="time" datetime="2026-12-15 22:02:50"></time>
		<a class="location"><strong class="city">Łódź</strong></a></article><a href="/wszystkie-ogloszenia?x=1&amp;offset=30">2</a>`
	kleinanzeigenHTML = `<h1><span id="srp-breadcrumb-summary">1 - 25 von 6.914 Ergebnissen für „radio“</span></h1><article data-adid="1" data-href="/s-anzeige/radio/1-2-3">
		<span>4</span><span>24105 Kiel</span><h3><a>Radio</a></h3><p>Tolles Radio, Neupreis war 900 € und es läuft noch sehr gut</p><p>1.200 € VB</p><a href="/pro/shop"><div>PRO</div></a><a href="/pro/shop"><span>Shop</span></a></article><a href="/s-seite:2/radio/k0">2</a>`
)

func TestHTMLProviders(t *testing.T) {
	for _, c := range []struct {
		id, html, url, loc, seller string
		price                      float64
		more                       bool
	}{
		{"allegrolokalnie.pl", allegroHTML, "https://allegrolokalnie.pl/oferta/x-1", "Poznań", "private", 1469.99, true},
		{"sprzedajemy.pl", sprzedajemyHTML, "https://sprzedajemy.pl/radio-lodz-2-ab-nr123", "Łódź", "private", 555, true},
		{"kleinanzeigen.de", kleinanzeigenHTML, "https://www.kleinanzeigen.de/s-anzeige/radio/1-2-3", "24105 Kiel", "business", 1200, true},
	} {
		r, err := provider(t, c.id).ParseSearch([]byte(c.html), Query{Page: 1})
		if err != nil || len(r.Listings) != 1 {
			t.Errorf("%s: %v, %+v", c.id, err, r)
			continue
		}
		l := r.Listings[0]
		if l.Title != "Radio" || l.URL != c.url || l.Location != c.loc || l.SellerType != c.seller || l.Price == nil || *l.Price != c.price || r.HasMore != c.more {
			t.Errorf("%s: more=%v %+v", c.id, r.HasMore, l)
		}
	}
}

const (
	aliHTML = `<script>window._dida_config_._init_data_= { data: {"data":{"root":{"fields":{"pageInfo":{"searchResultType":"few_result","totalResults":60,"finished":false},
		"mods":{"itemList":{"content":[{"productId":"100500","productType":"ad","image":{"imgUrl":"//x/y.jpg"},"title":{"displayTitle":"Hub"},"evaluation":{"starRating":4.8},
		"trade":{"tradeDesc":"3 sold"},"prices":{"salePrice":{"minPrice":1026.39,"currencyCode":"PLN","formattedPrice":"1 026,39 zł"}}}]}}}}}} }</script>`
	empikHTML = `<div class="search-list-item x" data-product-id="p1" data-product-name="Hub" data-product-price="150.99" data-merchant-name="Shop"><b data-sponsored-info="x"></b>
		<a class="seoTitle" href="/hub-usb,p1,elektronika-p?offerId=5&amp;sponsored=true">Hub</a></div><a href="/szukaj/produkt?start=61&q=hub ">2</a>`
	empikItem = `<script>window.__APOLLO_STATE__ = {"P:1":{"baseInformation":{"name":"Hub","creatorAttributes":{"brand":null}},"bestOffer":{"__ref":"O:1"},"descriptionData":{"description":"<p>a</p><p>b</p>"}},
		"ROOT_QUERY":{"getProduct({\"id\":\"p1\"})":{"__ref":"P:1"}},"O:1":{"originalPrice":"140.99","appliedDiscount":null}};</script>`
)

func TestShops(t *testing.T) {
	r, err := aliexpress{}.ParseSearch([]byte(aliHTML), Query{Page: 1})
	if err != nil || len(r.Listings) != 1 || !r.HasMore || len(r.Notes) != 2 {
		t.Fatalf("%+v %v", r, err)
	}
	if l := r.Listings[0]; l.URL != "https://www.aliexpress.com/item/100500.html" || *l.Price != 1026.39 || l.Currency != "PLN" || !l.Promoted || l.Attributes["rating"] != "4.8" || l.Image != "https://x/y.jpg" {
		t.Errorf("%+v", l)
	}
	r, err = empik{}.ParseSearch([]byte(empikHTML), Query{Page: 1})
	if err != nil || len(r.Listings) != 1 || !r.HasMore {
		t.Fatalf("%+v %v", r, err)
	}
	if l := r.Listings[0]; l.URL != "https://www.empik.com/hub-usb,p1,elektronika-p" || *l.Price != 150.99 || l.PriceText != "150,99 zł" || !l.Promoted || l.Seller != "Shop" {
		t.Errorf("%+v", l)
	}
	if r, err = (empik{}).ParseSearch([]byte(`<img src="search_no_results.svg">`), Query{Page: 1}); err != nil || len(r.Listings) != 0 {
		t.Errorf("empty Empik page: %+v %v", r, err)
	}
	d, err := empik{}.ParseListing([]byte(empikItem))
	if err != nil || d.Title != "Hub" || *d.Price != 140.99 || d.Description != "a\nb" || len(d.Notes) != 0 {
		t.Errorf("%+v %v", d, err)
	}
}

func TestAmazon(t *testing.T) {
	pl, com := amazon{"amazon.pl", "", "PL"}, amazon{"amazon.com", "", "US"}
	for _, c := range []struct {
		a              amazon
		text, currency string
		want           float64
	}{{pl, "1 299,00\u00a0zł", "PLN", 1299}, {com, "$2,079.98", "USD", 2079.98}, {com, "GBP 1,535.27", "GBP", 1535.27}} {
		var l Listing
		if c.a.price(&l, c.text); l.Price == nil || *l.Price != c.want || l.Currency != c.currency {
			t.Errorf("%q: %+v", c.text, l)
		}
	}
	card := `<div data-component-type="s-search-result" data-asin="B0ABCDEFGH"><a href="/sspa/click?x"></a><div data-cy="title-recipe"><h2>Brand</h2><a href="/x"><h2>Hub</h2></a></div>
		<span class="a-price a-text-price"><span class="a-offscreen">99,00 zł</span></span><span class="a-price"><span class="a-offscreen">50,03 zł</span></span></div>`
	r, err := pl.ParseSearch([]byte(`<script>{"totalResultCount":12}</script>`+card+`<a class="s-pagination-next" href="/">n</a>`), Query{Page: 1})
	if err != nil || len(r.Listings) != 1 || r.Total != 12 || !r.HasMore {
		t.Fatalf("%+v %v", r, err)
	}
	if l := r.Listings[0]; l.Title != "Hub" || l.URL != "https://www.amazon.pl/dp/B0ABCDEFGH" || *l.Price != 50.03 || !l.Promoted {
		t.Errorf("%+v", l)
	}
	if r, err = pl.ParseSearch([]byte(`<script>{"totalResultCount":0}</script>`+card), Query{Page: 1}); err != nil || len(r.Listings) != 0 {
		t.Errorf("advertising was returned as a match: %+v %v", r, err)
	}
	d, err := pl.ParseListing([]byte(`<span id="productTitle"> Hub </span><div id="corePrice_feature_div"><span class="a-price"><span class="a-offscreen">129,99zł</span></span></div>
		<div id="feature-bullets"><li>One</li></div><script>'colorImages': { 'initial': A.$.parseJSON('[{"hiRes":null,"large":"https://m/1.jpg"},{"hiRes":"https://m/2.jpg"}]')}</script>`))
	if err != nil || d.Title != "Hub" || *d.Price != 129.99 || d.Description != "- One" || len(d.Images) != 2 {
		t.Errorf("%+v %v", d, err)
	}
	if !pl.Challenged([]byte(`<meta content="5; URL='/s?k=x&bm-verify=AAQ'">`)) || pl.IsListing("/gp/cart") || !pl.IsListing("/Some-Hub/dp/B0ABCDEFGH/ref=x") {
		t.Error("challenge or path detection is wrong")
	}
}

func TestSameSite(t *testing.T) {
	for host, want := range map[string]bool{"www.a.com": true, "pl.a.com": true, "a.com": true, "evila.com": false, "a.com.evil.com": false, "127.0.0.1": false} {
		if sameSite(host, "www.a.com") != want {
			t.Errorf("sameSite(%s) should be %v", host, want)
		}
	}
}

// A redesign must surface as an error, never as "nothing found".
func TestChangedLayoutIsAnError(t *testing.T) {
	for _, p := range All() {
		if _, err := p.ParseSearch([]byte("<html><h1>Hi</h1></html>"), Query{Page: 1}); !errors.Is(err, errFormat) {
			t.Errorf("%s search: %v", p.ID(), err)
		}
		if _, err := p.ParseListing([]byte("<html></html>")); !errors.Is(err, errFormat) {
			t.Errorf("%s listing: %v", p.ID(), err)
		}
	}
}

func TestFinish(t *testing.T) {
	r := &Result{Listings: []Listing{{Title: "radio c", URL: "c", Price: ptr(30)}, {Title: "radio a", URL: "a", Price: ptr(10)}, {Title: "promoted", URL: "p", Price: ptr(999)},
		{Title: "swap", URL: "s"}, {Title: "radio a", URL: "a", Price: ptr(10)}, {Title: "radio b", URL: "b", Price: ptr(20)}}}
	finish(r, sprzedajemy{}, Query{Text: "radio", Location: "Łódź", MaxPrice: ptr(100), Sort: "price_asc", Page: 1, Limit: 2})
	if len(r.Listings) != 2 || r.Listings[0].URL != "a" || r.Listings[1].URL != "b" || r.OnPage != 3 || len(r.Notes) != 2 {
		t.Errorf("%+v", r)
	}
}

func TestOperatorFilters(t *testing.T) {
	r := &Result{Listings: []Listing{{Title: "Radio", URL: "a"}, {Title: "Etui na radio", URL: "b"}, {Title: "Radio ŁÓDŹ", URL: "c"}, {Title: "Radio ad", URL: "d", Promoted: true}}}
	finish(r, sprzedajemy{}, Query{Text: "radio", Page: 1, Limit: 10, HidePromoted: true, Exclude: []string{"etui", "lodz"}})
	if len(r.Listings) != 1 || r.OnPage != 1 || len(r.Notes) != 1 || !strings.HasPrefix(r.Notes[0], "3 listing(s)") {
		t.Errorf("%+v", r)
	}
}

// The URL is chosen by a model, so it must not be able to reach other hosts.
func TestGetListingRefusesOtherURLs(t *testing.T) {
	c := NewClient(func() Options { return Options{Timeout: time.Second} })
	for _, u := range []string{"http://www.olx.pl/d/oferta/a.html", "https://127.0.0.1/d/oferta/a.html", "https://www.olx.pl.evil.com/d/oferta/a.html",
		"https://www.olx.pl:8443/d/oferta/a.html", "https://x@www.olx.pl/d/oferta/a.html", "https://www.olx.pl/api/v1/offers/", "file:///d/oferta/a.html"} {
		if _, err := GetListing(context.Background(), c, provider(t, "olx.pl"), u); err == nil {
			t.Errorf("%s was accepted", u)
		}
	}
	if len(c.next) != 0 {
		t.Error("a refused URL still caused a request")
	}
}

// Run with MARKETSMCP_LIVE=1 to check that the real sites still parse.
func TestLive(t *testing.T) {
	if os.Getenv("MARKETSMCP_LIVE") == "" {
		t.Skip("set MARKETSMCP_LIVE=1 to contact the real sites")
	}
	c := NewClient(func() Options { return Options{Delay: time.Second, Timeout: 30 * time.Second} })
	for _, p := range All() {
		t.Run(p.ID(), func(t *testing.T) {
			t.Parallel()
			text := map[string]string{"otomoto.pl": "audi", "otomoto.pl/czesci": "lampa", "kamami.pl": "lampa", "thomann.pl": "shure sm58"}[p.ID()]
			if text == "" {
				text = "lenovo"
			}
			r, err := Search(context.Background(), c, p, Query{Text: text, MinPrice: ptr(50), MaxPrice: ptr(5000), Sort: "price_asc", Page: 1, Limit: 60})
			if err != nil {
				t.Fatal(err)
			}
			if len(r.Listings) < 5 {
				t.Fatalf("only %d listings", len(r.Listings))
			}
			d, err := GetListing(context.Background(), c, p, r.Listings[0].URL)
			if err != nil {
				t.Fatalf("%s: %v", r.Listings[0].URL, err)
			}
			if d.Title == "" || d.Description == "" && len(d.Notes) == 0 {
				t.Errorf("incomplete listing: %+v", d)
			}
			t.Logf("%d listings, more=%v, first: %s, %s, %s; %d photos", len(r.Listings), r.HasMore, d.Title, d.PriceText, d.Location, len(d.Images))
		})
	}
}
