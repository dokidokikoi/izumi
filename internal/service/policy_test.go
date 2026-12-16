package service

import (
	"testing"

	"izumi/model"
)

func TestMergeScraperPolicyDefaults(t *testing.T) {
	sp := model.ScraperPolicy{
		"hitomi": {Header: map[string]string{"X-Test": "1"}, Proxy: "socks5://localhost:1080"},
	}
	if !mergeScraperPolicyDefaults(&sp) {
		t.Fatal("expected changes when defaults are missing")
	}
	if got := sp["hitomi"].Header["X-Test"]; got != "1" {
		t.Fatalf("existing hitomi header overwritten: %v", sp["hitomi"].Header)
	}
	if got := sp["hitomi"].Proxy; got != "socks5://localhost:1080" {
		t.Fatalf("existing hitomi proxy overwritten: %q", got)
	}
	for _, name := range []string{"nhentai", "ehentai", "dlsite"} {
		if _, ok := sp[name]; !ok {
			t.Errorf("default source %q not added", name)
		}
	}
	if mergeScraperPolicyDefaults(&sp) {
		t.Fatal("second merge should be a no-op")
	}
}
