package ehentai

import (
	"os"
	"testing"
)

func requireLive(t *testing.T) {
	t.Helper()
	if os.Getenv("IZUMI_TEST_LIVE") != "1" {
		t.Skip("set IZUMI_TEST_LIVE=1 to run live e-hentai tests")
	}
}

func TestEHentaiSearch(t *testing.T) {
	requireLive(t)
	client := NewEHentai(nil, "")
	items, err := client.SearchComic("fate", 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("items: %d", len(items))
}

func TestEHentaiGetComicItem(t *testing.T) {
	requireLive(t)
	client := NewEHentai(nil, "")
	item, err := client.GetComicItem("https://e-hentai.org/g/1124192/d53e3a31be/")
	if err != nil {
		t.Fatal(err)
	}
	if item.Name == "" || len(item.RelIDs) == 0 {
		t.Fatalf("unexpected item: %+v", item.ComicVo)
	}
}
