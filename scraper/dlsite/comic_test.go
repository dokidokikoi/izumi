package dlsite

import (
	"strings"
	"testing"
)

func TestBuildDlSiteComicSearchURL(t *testing.T) {
	u := buildDlSiteComicSearchURL("fate stay night", 2)
	for _, want := range []string{
		"work_type_category%5B0%5D/comic",
		"keyword/fate+stay+night",
		"/page/2/",
	} {
		if !strings.Contains(u, want) {
			t.Errorf("url missing %q: %s", want, u)
		}
	}
}

func TestDlSitePageCountFromStory(t *testing.T) {
	cases := map[string]int{
		"本文31ページ":      31,
		"页数：42页":       42,
		"no page info": 0,
	}
	for in, want := range cases {
		if got := dlSitePageCountFromStory(in); got != want {
			t.Errorf("dlSitePageCountFromStory(%q)=%d want %d", in, got, want)
		}
	}
}

func TestMapDlSiteWorkType(t *testing.T) {
	cases := map[string]string{
		"漫画":   "manga",
		"MNG":  "manga",
		"同人誌":  "manga",
		"イラスト": "illustration",
	}
	for in, want := range cases {
		if got := mapDlSiteWorkType(in); got != want {
			t.Errorf("mapDlSiteWorkType(%q)=%q want %q", in, got, want)
		}
	}
}
