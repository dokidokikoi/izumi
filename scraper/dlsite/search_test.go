package dlsite

import (
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestBuildDlSiteSearchURLConcurrent(t *testing.T) {
	original := append([]string(nil), DlSiteSearchUrl...)
	defer func() {
		DlSiteSearchUrl = original
	}()

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			keyword := "keyword" + strings.Repeat("x", i)
			page := i + 1
			got := BuildDlSiteSearchURL(" "+keyword+" ", page)
			if !strings.Contains(got, "/keyword/"+keyword+"/") {
				t.Errorf("url missing keyword %q: %s", keyword, got)
			}
			if !strings.Contains(got, "/page/"+strconv.Itoa(page)+"/") {
				t.Errorf("url missing page %d: %s", page, got)
			}
		}(i)
	}
	wg.Wait()

	if len(DlSiteSearchUrl) != len(original) {
		t.Fatalf("DlSiteSearchUrl mutated: %v", DlSiteSearchUrl)
	}
	for i := range original {
		if DlSiteSearchUrl[i] != original[i] {
			t.Fatalf("DlSiteSearchUrl[%d] mutated = %q", i, DlSiteSearchUrl[i])
		}
	}
	if got := BuildDlSiteSearchURL("fate stay night", 2); !strings.Contains(got, "/keyword/fate+stay+night/") {
		t.Fatalf("spaces should be encoded as +: %s", got)
	}
}
