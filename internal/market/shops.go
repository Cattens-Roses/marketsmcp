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

// jsonAfter decodes the JSON value that follows the given markers in a page.
func jsonAfter(page []byte, v any, markers ...string) error {
	for _, m := range markers {
		_, rest, ok := bytes.Cut(page, []byte(m))
		if !ok {
			return errFormat
		}
		page = rest
	}
	if json.NewDecoder(bytes.NewReader(page)).Decode(v) != nil {
		return errFormat
	}
	return nil
}

// ---- AliExpress ----

type aliexpress struct{}

func (aliexpress) ID() string             { return "aliexpress.com" }
func (aliexpress) Name() string           { return "AliExpress" }
func (aliexpress) Country() string        { return "CN" }
func (aliexpress) Host() string           { return "www.aliexpress.com" }
func (aliexpress) SupportsLocation() bool { return false }

func (p aliexpress) SearchURL(q Query) string {
	v := url.Values{}
	if q.MinPrice != nil {
		v.Set("minPrice", num(*q.MinPrice))
	}
	if q.MaxPrice != nil {
		v.Set("maxPrice", num(*q.MaxPrice))
	}
	switch q.Sort {
	case "price_asc", "price_desc":
		v.Set("SortType", q.Sort)
	}
	if q.Page > 1 {
		v.Set("page", strconv.Itoa(q.Page))
	}
	u := "https://" + p.Host() + "/w/wholesale-" + slug(q.Text) + ".html"
	if len(v) > 0 {
		u += "?" + v.Encode()
	}
	return u
}

func (p aliexpress) ParseSearch(page []byte, q Query) (*Result, error) {
	var s struct {
		Data struct {
			Root struct {
				Fields *struct {
					PageInfo struct {
						SearchResultType string
						TotalResults     int
						Finished         bool
					}
					Mods struct {
						ItemList struct {
							Content []struct {
								ProductID   string
								ProductType string
								Image       struct{ ImgURL string }
								Title       struct{ DisplayTitle string }
								Prices      struct {
									SalePrice struct {
										MinPrice       *float64
										CurrencyCode   string
										FormattedPrice string
									}
								}
								Evaluation *struct{ StarRating float64 }
								Trade      struct{ TradeDesc string }
							}
						}
					}
				}
			}
		}
	}
	if err := jsonAfter(page, &s, "_init_data_=", "data:"); err != nil {
		return nil, err
	}
	f := s.Data.Root.Fields
	if f == nil || f.PageInfo.SearchResultType == "" {
		return nil, errFormat
	}
	items := f.Mods.ItemList.Content
	if len(items) == 0 && f.PageInfo.TotalResults > 0 && q.Page <= 1 {
		return nil, errFormat
	}
	r := &Result{Total: f.PageInfo.TotalResults, HasMore: !f.PageInfo.Finished && len(items) > 0}
	for _, i := range items {
		if i.ProductID == "" {
			continue
		}
		pr := i.Prices.SalePrice
		l := Listing{Title: i.Title.DisplayTitle, URL: "https://" + p.Host() + "/item/" + i.ProductID + ".html",
			Price: pr.MinPrice, Currency: pr.CurrencyCode, PriceText: squash(pr.FormattedPrice),
			SellerType: "business", Promoted: i.ProductType == "ad", Attributes: map[string]string{}}
		if i.Image.ImgURL != "" {
			l.Image = "https:" + strings.TrimPrefix(i.Image.ImgURL, "https:")
		}
		if i.Evaluation != nil {
			l.Attributes["rating"] = num(i.Evaluation.StarRating)
		}
		if i.Trade.TradeDesc != "" {
			l.Attributes["sold"] = i.Trade.TradeDesc
		}
		r.Listings = append(r.Listings, l)
	}
	if f.PageInfo.SearchResultType == "few_result" {
		r.Notes = append(r.Notes, "AliExpress found few or no real matches and filled the page with suggestions.")
	}
	if len(items) > 0 {
		r.Notes = append(r.Notes, "Each price is the lowest among the product's variants, for the country AliExpress detects from this server's address.")
	}
	if q.Sort == "date" {
		r.Notes = append(r.Notes, "AliExpress cannot sort by date; results are in its default order.")
	}
	return r, nil
}

func (aliexpress) IsListing(path string) bool {
	id, ok := strings.CutSuffix(strings.TrimPrefix(path, "/item/"), ".html")
	_, err := strconv.ParseUint(id, 10, 64)
	return ok && err == nil && strings.HasPrefix(path, "/item/")
}

func (aliexpress) ParseListing(page []byte) (*Details, error) {
	doc, err := doc(page)
	if err != nil {
		return nil, err
	}
	d := &Details{}
	title := attr(doc.Selection, `meta[property="og:title"]`, "content")
	if i := strings.LastIndex(title, " - AliExpress"); i > 0 {
		title = title[:i]
	}
	if d.Title = squash(title); d.Title == "" {
		return nil, errFormat
	}
	d.SellerType = "business"
	if img := attr(doc.Selection, `meta[property="og:image"]`, "content"); img != "" {
		d.Images = []string{img}
	}
	d.Notes = []string{"AliExpress loads the price, variants and description with scripts, so only the title and main photo are available here. Use the price from search_listings."}
	return d, nil
}

// ---- Empik ----

type empik struct{}

func (empik) ID() string             { return "empik.com" }
func (empik) Name() string           { return "Empik" }
func (empik) Country() string        { return "PL" }
func (empik) Host() string           { return "www.empik.com" }
func (empik) SupportsLocation() bool { return false }

// SearchNotFoundIsPage reports that Empik sends its "no results" page as a 404.
func (empik) SearchNotFoundIsPage() bool { return true }

const empikPage = 60

// SearchURL leaves out sorting and price: Empik's robots.txt asks automated
// clients not to request those parameters.
func (p empik) SearchURL(q Query) string {
	v := url.Values{"q": {q.Text}}
	if q.Page > 1 {
		v.Set("start", strconv.Itoa((q.Page-1)*empikPage+1))
	}
	return "https://" + p.Host() + "/szukaj/produkt?" + v.Encode()
}

func (p empik) ParseSearch(page []byte, q Query) (*Result, error) {
	d, err := doc(page)
	if err != nil {
		return nil, err
	}
	r := &Result{}
	d.Find(".search-list-item[data-product-id]").Each(func(_ int, s *goquery.Selection) {
		href, err := url.Parse(attr(s, "a.seoTitle", "href"))
		if err != nil || !p.IsListing(href.Path) {
			return
		}
		l := Listing{Title: squash(s.AttrOr("data-product-name", "")), URL: "https://" + p.Host() + href.EscapedPath(),
			Seller: s.AttrOr("data-merchant-name", ""), SellerType: "business",
			Image: attr(s, "meta[itemprop=image]", "content"), Promoted: s.Find("[data-sponsored-info]").Length() > 0}
		if v, err := strconv.ParseFloat(s.AttrOr("data-product-price", ""), 64); err == nil {
			l.Price, l.Currency, l.PriceText = &v, "PLN", strings.Replace(strconv.FormatFloat(v, 'f', 2, 64), ".", ",", 1)+" zł"
		}
		if c := s.AttrOr("data-product-category", ""); c != "" {
			l.Attributes = map[string]string{"category": c}
		}
		r.Listings = append(r.Listings, l)
	})
	if len(r.Listings) == 0 && !bytes.Contains(page, []byte("search_no_results")) {
		return nil, errFormat
	}
	next := "start=" + strconv.Itoa(q.Page*empikPage+1) + "&"
	d.Find("a[href*='start=']").EachWithBreak(func(_ int, s *goquery.Selection) bool {
		r.HasMore = strings.Contains(s.AttrOr("href", "")+"&", next)
		return !r.HasMore
	})
	if q.MinPrice != nil || q.MaxPrice != nil || q.Sort != "relevance" && q.Sort != "" {
		r.Notes = append(r.Notes, "Empik does not let automated clients sort or filter, so price filters and price sorting cover this page only and sorting by date has no effect; check later pages for more matches.")
	}
	return r, nil
}

var empikPath = regexp.MustCompile(`^/[^/]+,p\d+,[a-z0-9-]+-p$`)

func (empik) IsListing(path string) bool { return empikPath.MatchString(path) }

func (p empik) ParseListing(page []byte) (*Details, error) {
	var state map[string]json.RawMessage
	if err := jsonAfter(page, &state, "__APOLLO_STATE__", "="); err != nil {
		return nil, err
	}
	var root map[string]json.RawMessage
	var ref struct {
		Ref string `json:"__ref"`
	}
	json.Unmarshal(state["ROOT_QUERY"], &root)
	for k, v := range root {
		if strings.HasPrefix(k, "getProduct(") {
			json.Unmarshal(v, &ref)
		}
	}
	var pr struct {
		BaseInformation struct {
			Name              string
			Rating            struct{ Score, Count float64 }
			CategoryInfo      struct{ Categories []struct{ Name string } }
			CreatorAttributes struct{ Brand string }
			Cover             struct{ Large string }
		}
		Gallery   struct{ Images []struct{ Large string } }
		BestOffer struct {
			Ref string `json:"__ref"`
		}
		DescriptionData struct{ Description string }
	}
	if json.Unmarshal(state[ref.Ref], &pr) != nil || pr.BaseInformation.Name == "" {
		return nil, errFormat
	}
	b := pr.BaseInformation
	d := &Details{Description: htmlText(pr.DescriptionData.Description)}
	d.Title, d.SellerType, d.Attributes = squash(b.Name), "business", map[string]string{}
	var cats []string
	for _, c := range b.CategoryInfo.Categories {
		cats = append(cats, c.Name)
	}
	for k, v := range map[string]string{"category": strings.Join(cats, "/"), "brand": b.CreatorAttributes.Brand} {
		if v != "" {
			d.Attributes[k] = v
		}
	}
	if b.Rating.Count > 0 {
		d.Attributes["rating"] = num(b.Rating.Score) + " (" + num(b.Rating.Count) + ")"
	}
	images := []string{b.Cover.Large}
	for _, i := range pr.Gallery.Images {
		images = append(images, i.Large)
	}
	d.Images = uniq(images)
	var offer struct {
		OriginalPrice   string
		AppliedDiscount json.RawMessage
	}
	json.Unmarshal(state[pr.BestOffer.Ref], &offer)
	if v, err := strconv.ParseFloat(offer.OriginalPrice, 64); err == nil {
		d.Price, d.Currency, d.PriceText = &v, "PLN", strings.Replace(offer.OriginalPrice, ".", ",", 1)+" zł"
		if len(offer.AppliedDiscount) > 0 && string(offer.AppliedDiscount) != "null" {
			d.Notes = append(d.Notes, "A discount is listed for this product, so the current price may be lower; search_listings shows it.")
		}
	} else {
		d.Notes = append(d.Notes, "No current offer: the product is probably unavailable.")
	}
	return d, nil
}
