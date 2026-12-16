package dlsite

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"izumi/config"
)

func TestGetGameItemConcurrent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/embed"):
			_, _ = w.Write([]byte(`response({"works":[]})`))
		case strings.Contains(r.URL.Path, "/product/info/ajax"):
			_, _ = w.Write([]byte(`{}`))
		default:
			_, _ = w.Write([]byte(`<html><body><h1 id="work_name">Test Game</h1></body></html>`))
		}
	}))
	defer srv.Close()

	oldPriceURL, oldVideoAPI := DlSitePriceUrl, DlSiteVideoApi
	DlSitePriceUrl = srv.URL + "/product/info/ajax?product_id=%s"
	DlSiteVideoApi = srv.URL + "/embed?workno=%s&_=%d"
	defer func() {
		DlSitePriceUrl, DlSiteVideoApi = oldPriceURL, oldVideoAPI
	}()

	ds := NewDlSite(map[string]string{"User-Agent": config.DefaultUserAgent}, "")
	uri := srv.URL + "/product_id/VJ01001190.html"

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			item, err := ds.GetGameItem(uri)
			if err != nil {
				t.Errorf("GetGameItem error: %v", err)
				return
			}
			if item.Name != "Test Game" {
				t.Errorf("item.Name = %q", item.Name)
			}
			if len(item.RelIDs) != 1 || item.RelIDs[0] != "dlsite:VJ01001190" {
				t.Errorf("item.RelIDs = %v", item.RelIDs)
			}
			if len(item.Links) != 1 {
				t.Errorf("item.Links = %+v", item.Links)
			}
		}()
	}
	wg.Wait()
}
