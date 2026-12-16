package nhentai

import (
	"os"
	"testing"
)

func requireLive(t *testing.T) {
	t.Helper()
	if os.Getenv("IZUMI_TEST_LIVE") != "1" {
		t.Skip("set IZUMI_TEST_LIVE=1 to run live nhentai tests")
	}
}

func TestNHentaiSearch(t *testing.T) {
	requireLive(t)
	client := NewNHentai(nil, "")
	items, err := client.SearchComic("fate", 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("items: %d", len(items))
}

func TestNHentaiGetComicItem(t *testing.T) {
	requireLive(t)
	client := NewNHentai(nil, "")
	item, err := client.GetComicItem("https://nhentai.net/g/58645/")
	if err != nil {
		t.Fatal(err)
	}
	if item.Name == "" || len(item.RelIDs) == 0 {
		t.Fatalf("unexpected item: %+v", item.ComicVo)
	}
}
