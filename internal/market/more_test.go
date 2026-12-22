package market

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

func nextPage(v any) []byte {
	b, _ := json.Marshal(map[string]any{"props": map[string]any{"pageProps": v}})
	return []byte(`<script id="__NEXT_DATA__" type="application/json">` + string(b) + `</script>`)
}

type obj = map[string]any

func TestMoreSearchURLs(t *testing.T) {
	q := Query{Text: "Żółta lampa/2", MinPrice: ptr(10), MaxPrice: ptr(99.5), Sort: "price_asc", Page: 2}
	for id, want := range map[string]string{
		"otomoto.pl":        "https://www.otomoto.pl/osobowe/q-zolta-lampa2?page=2&search%5Bfilter_float_price%3Afrom%5D=10&search%5Bfilter_float_price%3Ato%5D=99.5&search%5Border%5D=filter_float_price%3Aasc",
		"otomoto.pl/czesci": "https://www.otomoto.pl/czesci/q-zolta-lampa2?page=2&search%5Bfilter_float_price%3Afrom%5D=10&search%5Bfilter_float_price%3Ato%5D=99.5&search%5Border%5D=filter_float_price%3Aasc",
		"marktplaats.nl":    "https://www.marktplaats.nl/q/%C5%BB%C3%B3%C5%82ta+lampa+2/p/2/",
		"proshop.pl":        "https://www.proshop.pl/?s=%C5%BB%C3%B3%C5%82ta+lampa%2F2&pn=2",
		"kamami.pl":         "https://kamami.pl/szukaj?page=2&s=%C5%BB%C3%B3%C5%82ta+lampa%2F2",
		"thomann.pl":        "https://www.thomann.pl/search_dir.html?pg=2&sw=%C5%BB%C3%B3%C5%82ta+lampa%2F2",
	} {
		if got := provider(t, id).SearchURL(q); got != want {
			t.Errorf("%s\n got %s\nwant %s", id, got, want)
		}
	}
}

func TestOtomotoMake(t *testing.T) {
	for in, want := range map[string]string{"Audi A4": "audi/q-a4", "czarna alfa romeo 147": "alfa-romeo/q-czarna-147", "VW golf gti": "volkswagen/q-golf-gti", "Mercedes": "mercedes-benz",
		"mercedes-benz w124": "mercedes-benz/q-w124", "Škoda Octavia": "skoda/q-octavia", "citroën c4": "citroen/q-c4", "golf gti": "q-golf-gti", "manual kombi": "q-manual-kombi"} {
		got, _ := url.PathUnescape(strings.TrimPrefix(provider(t, "otomoto.pl").SearchURL(Query{Text: in}), "https://www.otomoto.pl/osobowe/"))
		if got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

func TestOtomoto(t *testing.T) {
	p := provider(t, "otomoto.pl")
	search := func(total int, edges ...any) []byte {
		data, _ := json.Marshal(obj{"advertSearch": obj{"totalCount": total, "pageInfo": obj{"pageSize": 32, "currentOffset": 0}, "edges": append([]any{}, edges...)}})
		return nextPage(obj{"urqlState": obj{"1": obj{"data": `{"advertSearch":{"totalCount":9}}`}, "2": obj{"data": string(data)}}})
	}
	edge := obj{"vas": obj{"isPromoted": true}, "node": obj{"title": "Audi A4", "url": "https://www.otomoto.pl/osobowe/oferta/audi-a4-ID1.html", "price": obj{"amount": obj{"value": "10300", "currencyCode": "PLN"}},
		"location": obj{"city": obj{"name": "Wieluń"}, "region": obj{"name": "Łódzkie"}}, "parameters": []any{obj{"key": "year", "displayValue": "2006"}}, "seller": obj{"__typename": "PrivateSeller"}}}
	r, err := p.ParseSearch(search(40, edge), Query{Page: 1})
	if err != nil || len(r.Listings) != 1 || r.Total != 40 || !r.HasMore {
		t.Fatal(r, err)
	}
	if l := r.Listings[0]; *l.Price != 10300 || l.PriceText != "10300,00 zł" || l.Location != "Wieluń, Łódzkie" || !l.Promoted || l.SellerType != "private" || l.Attributes["year"] != "2006" {
		t.Errorf("%+v", l)
	}
	if r, err = p.ParseSearch(search(0), Query{Page: 1}); err != nil || len(r.Listings) != 0 || r.HasMore {
		t.Error("empty:", r, err)
	}
	if _, err = p.ParseSearch(nextPage(obj{"urqlState": obj{}}), Query{Page: 1}); err == nil {
		t.Error("a changed layout passed as no results")
	}
	d, err := p.ParseListing(nextPage(obj{"advert": obj{"status": "ACTIVE", "title": "Audi A4", "description": "<p>one</p><p>two</p>", "price": obj{"value": "10300", "currency": "PLN"},
		"seller": obj{"type": "PROFESSIONAL", "name": "X", "location": obj{"city": "Wieluń", "region": "Łódzkie"}}, "details": []any{obj{"label": "Marka", "value": "Audi"}}, "images": obj{"photos": []any{obj{"url": "https://i/1"}}}}}))
	if err != nil || d.Description != "one\ntwo" || *d.Price != 10300 || d.SellerType != "business" || d.Attributes["Marka"] != "Audi" || !*d.Active || len(d.Images) != 1 {
		t.Errorf("%+v %v", d, err)
	}
	if p.IsListing("/czesci/oferta/x-ID1.html") || !provider(t, "otomoto.pl/czesci").IsListing("/czesci/oferta/x-ID1.html") {
		t.Error("cars and parts are mixed up")
	}
}

func TestMarktplaats(t *testing.T) {
	p := provider(t, "marktplaats.nl")
	ad := func(kind string, cents int, path string) obj {
		return obj{"title": "Laptop", "vipUrl": path, "priceInfo": obj{"priceCents": cents, "priceType": kind}, "priorityProduct": "DAGTOPPER", "location": obj{"cityName": "Leuven", "countryName": "België"}}
	}
	r, err := p.ParseSearch(nextPage(obj{"searchRequestAndResponse": obj{"totalResultCount": 90, "maxAllowedPageNumber": 3, "listings": []any{
		ad("MIN_BID", 15050, "/v/c/w/m1-laptop"), ad("SEE_DESCRIPTION", 0, "/v/c/w/a2-laptop"), ad("FIXED", 1, "https://elsewhere.example/x")}}}), Query{Page: 1, MaxPrice: ptr(5)})
	if err != nil || len(r.Listings) != 2 || !r.HasMore || len(r.Notes) != 1 {
		t.Fatal(r, err)
	}
	if a, b := r.Listings[0], r.Listings[1]; *a.Price != 150.5 || a.PriceText != "150,50 €" || a.Attributes["price_type"] != "min_bid" || !a.Promoted || a.URL != "https://www.marktplaats.nl/v/c/w/m1-laptop" || b.Price != nil {
		t.Errorf("%+v\n%+v", a, b)
	}
	if r, err = p.ParseSearch(nextPage(obj{"searchRequestAndResponse": obj{"totalResultCount": 0, "listings": []any{}}}), Query{Page: 1}); err != nil || len(r.Listings) != 0 {
		t.Error("empty:", r, err)
	}
	if _, err = p.ParseSearch(nextPage(obj{}), Query{Page: 1}); err == nil {
		t.Error("a changed layout passed as no results")
	}
	d, err := p.ParseListing([]byte(`<script type="application/ld+json">{"@type":"Product","name":"Laptop","description":"a","image":["https://i/1","https://i/2"],"offers":{"price":"150","priceCurrency":"EUR","availability":"https://schema.org/InStock","seller":{"@type":"Person","name":"R"}}}</script>`))
	if err != nil || *d.Price != 150 || d.SellerType != "private" || d.Attributes["availability"] != "InStock" || len(d.Images) != 2 {
		t.Errorf("%+v %v", d, err)
	}
}

func TestProshopKamamiThomann(t *testing.T) {
	for _, c := range []struct {
		id, page, empty, url, price string
	}{
		{"proshop.pl", `<li class="site-productlist-item"><a class="site-product-link" href="/Monitor/Legion/3394319"><h2 product-display-name>Lamp</h2></a><span class="site-currency-lg">1.949,00 zł</span></li><a href="/?s=x&amp;pn=2">2</a>`,
			`<h1>Nie znaleziono wynik&#243;w</h1>`, "https://www.proshop.pl/Monitor/Legion/3394319", "1.949,00 zł"},
		{"kamami.pl", `<link rel="next" href="?page=2"><div id="js-product-list"><article class="product-miniature"><div class="product-title"><a href="https://kamami.pl/lupy/561150-lampa.html">Lamp</a></div><span class="price">1949,00 zł</span></article>
			<article class="product-miniature"><div class="product-title"><a href="https://kamami.pl/wycofane-z-oferty/1-lampa.html">Gone</a></div></article></div>`,
			`<div id="js-product-list"><section class="page-not-found"></section></div>`, "https://kamami.pl/lupy/561150-lampa.html", "1949,00 zł"},
		{"thomann.pl", `<div class="fx-content-search">thomann</div><script>tho.bootstrapModule('search.index', [{"articleListsSettings":{"articles":[{"relativeLink":"lamp.htm?type=quickSearch","manufacturer":"","model":"Lamp","price":{"primary":{"rawPrice":"1949.0000","currency":{"key":"PLN"}}}}]},"pagingSettings":{"currentPage":1,"lastPage":2}}])</script>`,
			`thomann <script>tho.bootstrapModule('search.noResults', [])</script>`, "https://www.thomann.pl/lamp.htm", "1949,00 zł"},
	} {
		p := provider(t, c.id)
		r, err := p.ParseSearch([]byte(c.page), Query{Page: 1})
		if err != nil || len(r.Listings) != 1 || !r.HasMore {
			t.Errorf("%s: %+v %v", c.id, r, err)
			continue
		}
		if l := r.Listings[0]; l.Title != "Lamp" || l.URL != c.url || l.Price == nil || *l.Price != 1949 || l.PriceText != c.price || l.Currency != "PLN" {
			t.Errorf("%s: %+v", c.id, l)
		}
		if r, err := p.ParseSearch([]byte(c.empty), Query{Page: 1}); err != nil || len(r.Listings) != 0 || r.HasMore {
			t.Errorf("%s empty: %+v %v", c.id, r, err)
		}
		if _, err := p.ParseSearch([]byte(`<html>something else`), Query{Page: 1}); err == nil {
			t.Errorf("%s: a changed layout passed as no results", c.id)
		}
	}
	if _, err := (thomann{}).ParseSearch([]byte(`<title>Gitary - thomann</title>`), Query{Page: 1}); err == nil || !strings.Contains(err.Error(), "so general") {
		t.Error("category page:", err)
	}
	d, err := thomann{}.ParseListing([]byte(`<h1 itemprop="name"> Shure SM58S </h1><meta itemprop="price" content="525"><meta itemprop="priceCurrency" content="PLN"><div itemprop="description"><p>a</p><p>b</p></div>`))
	if err != nil || d.Title != "Shure SM58S" || *d.Price != 525 || d.Description != "a\nb" {
		t.Errorf("%+v %v", d, err)
	}
}
