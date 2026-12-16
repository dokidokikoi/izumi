package hitomi

import "testing"

func TestExtractID(t *testing.T) {
	cases := map[string]string{
		"https://hitomi.la/galleries/4328428.html":                       "4328428",
		"https://hitomi.la/doujinshi/title-한국어-4386110.html":             "4386110",
		"https://heliotrope.saebasol.org/api/hitomi/galleryinfo/4293335": "4293335",
		"https://hitomi.la/no-id":                                        "",
	}
	for in, want := range cases {
		if got := extractID(in); got != want {
			t.Errorf("extractID(%q)=%q want %q", in, got, want)
		}
	}
}

func TestGalleryWebURL(t *testing.T) {
	if got := galleryWebURL("/doujinshi/title-123.html", 123); got != "https://hitomi.la/doujinshi/title-123.html" {
		t.Errorf("relative url = %q", got)
	}
	if got := galleryWebURL("", 123); got != "https://hitomi.la/galleries/123.html" {
		t.Errorf("fallback url = %q", got)
	}
}

func TestParseDate(t *testing.T) {
	v := "2026-12-07"
	if got := parseDate(&v, "2006-01-02"); got.IsZero() || got.Format("2006-01-02") != v {
		t.Errorf("parseDate = %v", got)
	}
	if got := parseDate(nil, "2006-01-02"); !got.IsZero() {
		t.Errorf("nil date = %v", got)
	}
}
