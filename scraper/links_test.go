package scraper

import "testing"

func TestResolveGameURL(t *testing.T) {
	cases := []struct {
		raw      string
		name     string
		wantURL  string
		wantOK   bool
	}{
		{"https://bangumi.tv/subject/12345", "bangumi", "https://api.bgm.tv/v0/subjects/12345", true},
		{"https://bgm.tv/subject/12345/", "bangumi", "https://api.bgm.tv/v0/subjects/12345", true},
		{"https://vndb.org/v123", "vndb", "v123", true},
		{"https://vndb.org/v123/chars", "vndb", "v123", true},
		{"https://www.dlsite.com/maniax/work/=/product_id/RJ123456.html", "dlsite", "https://www.dlsite.com/maniax/work/=/product_id/RJ123456.html", true},
		{"https://www.dlsite.com/maniax/dlaf/=/t/s/link/work/aid/foo/id/123.html?product_id=RE789", "dlsite", "https://www.dlsite.com/maniax/work/=/product_id/RE789.html", true},
		{"https://www.getchu.com/soft.phtml?id=123456", "getchu", "https://www.getchu.com/soft.phtml?id=123456", true},
		{"https://ggbases.dlgal.com/view.so?id=120270", "ggbases", "https://ggbases.dlgal.com/view.so?id=120270", true},
		{"https://2dfan.com/subjects/9876", "2dfan", "https://2dfan.com/subjects/9876", true},
		{"https://2dfan.com/downloads/123", "2dfan", "https://2dfan.com/downloads/123", true},
		{"https://example.com/abc", "", "", false},
		{"", "", "", false},
	}
	for _, tc := range cases {
		got, ok := ResolveGameURL(tc.raw)
		if ok != tc.wantOK {
			t.Errorf("ResolveGameURL(%q) ok=%v, want %v", tc.raw, ok, tc.wantOK)
			continue
		}
		if !ok {
			continue
		}
		if got.Name != tc.name || got.URL != tc.wantURL {
			t.Errorf("ResolveGameURL(%q) = %+v, want name=%s url=%s", tc.raw, got, tc.name, tc.wantURL)
		}
	}
}

func TestResolveGameURLsDedupe(t *testing.T) {
	urls := []string{
		"https://vndb.org/v123",
		"https://vndb.org/v123/",
		"https://example.com/x",
		"https://www.getchu.com/soft.phtml?id=1",
	}
	targets := ResolveGameURLs(urls)
	if len(targets) != 2 {
		t.Fatalf("got %d targets: %+v", len(targets), targets)
	}
	if targets[0].Name != "vndb" || targets[1].Name != "getchu" {
		t.Fatalf("unexpected targets: %+v", targets)
	}
}
