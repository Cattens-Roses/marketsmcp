package market

import (
	"encoding/json"

	"github.com/PuerkitoBio/goquery"
)

// ldImages reads the gallery from a page's schema.org Product block.
func ldImages(d *goquery.Document) []string {
	var out []string
	d.Find(`script[type="application/ld+json"]`).Each(func(_ int, s *goquery.Selection) {
		var v struct {
			Type  any `json:"@type"`
			Image any `json:"image"`
		}
		if json.Unmarshal([]byte(s.Text()), &v) != nil || v.Type != "Product" {
			return
		}
		switch x := v.Image.(type) {
		case string:
			out = append(out, x)
		case []any:
			for _, i := range x {
				if u, ok := i.(string); ok {
					out = append(out, u)
				}
			}
		}
	})
	return uniq(out)
}
