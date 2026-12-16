package scraper

import "testing"

func TestTagKey(t *testing.T) {
	cases := map[string]string{
		"Big Breasts":      "big_breasts",
		" big__breasts ":   "big_breasts",
		"female:Big":       "female:big",
		"Artist_Name":      "artist_name",
		"fate-grand-order": "fate_grand_order",
		"":                 "",
	}
	for in, want := range cases {
		if got := TagKey(in); got != want {
			t.Errorf("TagKey(%q)=%q want %q", in, got, want)
		}
	}
}

func TestLanguageCode(t *testing.T) {
	cases := map[string]string{
		"Japanese":             "ja",
		"日本語":                  "ja",
		"English":              "en",
		"Chinese (Simplified)": "zh-cn",
		"chinese traditional":  "zh-tw",
		"Korean":               "ko",
		"Spanish":              "es",
		"":                     "",
	}
	for in, want := range cases {
		if got := LanguageCode(in); got != want {
			t.Errorf("LanguageCode(%q)=%q want %q", in, got, want)
		}
	}
}
