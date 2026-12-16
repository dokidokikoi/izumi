package service

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"izumi/internal/handler"
	"izumi/model"
	"izumi/scraper"

	"github.com/lib/pq"
)

func TestMergeComicPreservesLocalFileFields(t *testing.T) {
	existing := &model.Comic{
		ID:        1,
		UUID:      "uuid-1",
		Path:      "/library/a.cbz",
		PathHash:  "hash-1",
		FileName:  "a.cbz",
		Format:    "cbz",
		Size:      123456,
		PageCount: 10,
		ModTime:   time.Unix(100, 0),
		Name:      "Old Name",
		Alias:     pq.StringArray{"Old Alias"},
		Cover:     "local.jpg",
		Type:      "old type",
		Language:  "ja",
		Series:    "Old Series",
		IssueDate: time.Unix(50, 0),
		Story:     "old story",
		Uploader:  "old uploader",
		Rating:    10,
		Favorites: 100,
		RelIDs:    pq.StringArray{model.REL_ID_CUSTOM + ":abc"},
		Tags: []*model.Tag{
			{NS: model.NS_GROUP, Key: "group_key", Name: "Group Name"},
			{NS: model.NS_LANUGAGE, Key: "chinese", Name: "chinese"},
			{NS: model.NS_MALE, Key: "old_tag", Name: "Old Tag"},
		},
		Links:     []model.Link{{Name: "old", Url: "https://old.example/", Type: model.LinkTypeSource}},
		OtherInfo: `{"sources":{"old":{"id":1}},"source_cover":"https://old.example/cover.jpg","source_page_count":5}`,
	}
	items := []scraper.ComicItem{
		{
			ComicVo: handler.ComicVo{
				Name:      "New Title",
				Alias:     []string{"JP Title", "New Title"},
				RelIDs:    []string{"nhentai:123"},
				PageCount: 99,
				Cover:     "https://source.example/cover.jpg",
				Rating:    8,
				Favorites: 42,
				Tags: []*model.Tag{
					{NS: model.NS_ARTIST, Key: "artist_key", Name: "Artist Name"},
					{NS: model.NS_GROUP, Key: "group_key", Name: "Group Name"},
					{NS: model.NS_LANUGAGE, Key: "chinese", Name: "chinese"},
				},
				Links:     []model.Link{{Name: "nhentai", Url: "https://nhentai.net/g/123/", Type: model.LinkTypeSource}},
				OtherInfo: `{"id":123,"num_pages":99}`,
				IssueDate: time.Unix(200, 0),
			},
			ScraperName: "nhentai",
		},
		{
			ComicVo: handler.ComicVo{
				Name:      "Other Title",
				RelIDs:    []string{"hitomi:456"},
				PageCount: 20,
				Cover:     "https://source.example/cover2.jpg",
				Tags: []*model.Tag{
					{NS: model.NS_FEMALE, Key: "big_breasts", Name: "big breasts"},
					{NS: model.NS_GROUP, Key: "group_key", Name: "Group Name"},
				},
				Links:     []model.Link{{Name: "hitomi", Url: "https://hitomi.la/galleries/456.html", Type: model.LinkTypeSource}},
				OtherInfo: `{"id":456}`,
			},
			ScraperName: "hitomi",
		},
	}

	merged, tags := mergeComic(existing, items)

	if merged.Name != "a" {
		t.Fatalf("name = %q, want local file stem", merged.Name)
	}
	if merged.PageCount != 10 || merged.Size != 123456 || merged.Cover != "local.jpg" || merged.Path != existing.Path || merged.FileName != "a.cbz" {
		t.Fatalf("local file fields were overwritten: %+v", merged)
	}
	if !merged.Scraped || merged.ScrapedAt == nil {
		t.Fatal("comic should be marked scraped")
	}
	if merged.Rating != 8 || merged.Favorites != 42 {
		t.Fatalf("rating/favorites = %v/%d", merged.Rating, merged.Favorites)
	}
	if !merged.IssueDate.Equal(time.Unix(200, 0)) {
		t.Fatalf("issue date = %v", merged.IssueDate)
	}
	if len(merged.RelIDs) != 2 {
		t.Fatalf("rel ids = %v", merged.RelIDs)
	}
	for _, rel := range merged.RelIDs {
		if strings.HasPrefix(rel, model.REL_ID_CUSTOM+":") {
			t.Fatalf("custom rel id should be removed: %v", merged.RelIDs)
		}
	}
	aliasSet := map[string]bool{}
	for _, a := range merged.Alias {
		aliasSet[a] = true
	}
	for _, want := range []string{"New Title", "JP Title", "Other Title"} {
		if !aliasSet[want] {
			t.Errorf("alias missing %q: %v", want, merged.Alias)
		}
	}
	for _, old := range []string{"a", "Old Alias", "Old Name"} {
		if aliasSet[old] {
			t.Errorf("old alias/value %q should be replaced: %v", old, merged.Alias)
		}
	}
	if merged.Type != "" || merged.Language != "" || merged.Series != "" || merged.Story != "" || merged.Uploader != "" {
		t.Fatalf("scraped scalar fields should be overwritten/cleared: %+v", merged)
	}
	if len(tags) != 3 {
		t.Fatalf("tags = %+v", tags)
	}
	tagKeys := map[string]bool{}
	for _, tag := range tags {
		tagKeys[tag.NS+":"+tag.Key] = true
	}
	for _, want := range []string{"group:group_key", "artist:artist_key", "female:big_breasts"} {
		if !tagKeys[want] {
			t.Errorf("tag missing %q: %+v", want, tags)
		}
	}
	if tagKeys["male:old_tag"] {
		t.Errorf("old tag should be replaced: %+v", tags)
	}
	if len(merged.Links) != 2 {
		t.Fatalf("links = %+v", merged.Links)
	}
	for _, l := range merged.Links {
		if l.Url == "https://old.example/" {
			t.Errorf("old link should be replaced: %+v", merged.Links)
		}
	}
	var other map[string]any
	if err := json.Unmarshal([]byte(merged.OtherInfo), &other); err != nil {
		t.Fatal(err)
	}
	sources, ok := other["sources"].(map[string]any)
	if !ok || sources["nhentai"] == nil || sources["hitomi"] == nil {
		t.Fatalf("other info sources missing: %s", merged.OtherInfo)
	}
	if _, ok := sources["old"]; ok {
		t.Fatalf("old source other info should be replaced: %s", merged.OtherInfo)
	}
	if other["source_cover"] != "https://source.example/cover.jpg" {
		t.Fatalf("source cover = %v", other["source_cover"])
	}
	if other["source_page_count"] != float64(99) {
		t.Fatalf("source page count = %v", other["source_page_count"])
	}
}

func TestNormalizeComicTag(t *testing.T) {
	tag := normalizeComicTag(&model.Tag{Name: "Big Breasts"})
	if tag.NS != model.NS_OTHER || tag.Key != "big_breasts" {
		t.Fatalf("normalized tag = %+v", tag)
	}
	if tag = normalizeComicTag(nil); tag != nil {
		t.Fatal("nil tag should stay nil")
	}
	if tag = normalizeComicTag(&model.Tag{NS: model.NS_LANUGAGE, Key: "chinese", Name: "chinese"}); tag != nil {
		t.Fatal("language tag should be dropped")
	}
}

func TestComicOPFBookMatchesCalibreFormat(t *testing.T) {
	scrapedAt := time.Date(2026, 10, 30, 12, 0, 0, 123456000, time.UTC)
	c := &model.Comic{
		UUID:      "uuid-1",
		Path:      "/library/Adessa Adessa.cbz",
		Name:      "Adessa Adessa",
		Language:  "zh",
		Series:    "東方Project",
		Story:     "<p>hello &amp; world</p>",
		Rating:    9,
		ScrapedAt: &scrapedAt,
		IssueDate: time.Date(2024, 6, 2, 11, 13, 5, 0, time.UTC),
		RelIDs:    pq.StringArray{"ehentai:695827", "custom:abc"},
		Tags: []*model.Tag{
			{NS: model.NS_ARTIST, Key: "setoran", Name: "せとらん"},
			{NS: model.NS_GROUP, Key: "group", Name: "Circle"},
			{NS: model.NS_PARODY, Key: "touhou", Name: "東方Project"},
			{NS: model.NS_FEMALE, Key: "big_breasts", Name: "big breasts"},
			{NS: model.NS_LANUGAGE, Key: "chinese", Name: "chinese"},
		},
	}
	book := comicOPFBook(c, "cover.jpg")
	data, err := book.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	for _, want := range []string{
		`<dc:identifier opf:scheme="uuid" id="uuid_id">uuid-1</dc:identifier>`,
		`<dc:title>Adessa Adessa</dc:title>`,
		`<dc:creator opf:file-as="せとらん" opf:role="aut">せとらん</dc:creator>`,
		`<dc:date>2024-06-02T11:13:05+00:00</dc:date>`,
		`<dc:description>hello &amp; world</dc:description>`,
		`<dc:publisher>Circle</dc:publisher>`,
		`<dc:identifier opf:scheme="EHENTAI">695827</dc:identifier>`,
		`<dc:language>zh</dc:language>`,
		`<dc:subject>big breasts</dc:subject>`,
		`<dc:subject>東方Project</dc:subject>`,
		`<meta name="calibre:rating" content="9"/>`,
		`<meta name="calibre:timestamp" content="2026-10-30T12:00:00.123456+00:00"/>`,
		`<meta name="calibre:title_sort" content="Adessa Adessa"/>`,
		`<reference type="cover" title="封面" href="cover.jpg"/>`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("opf missing %q\n%s", want, s)
		}
	}
	for _, unwanted := range []string{`custom:abc`, `chinese`, `language:`, `<dc:source>`, `<manifest>`} {
		if strings.Contains(s, unwanted) {
			t.Errorf("opf should not contain %q\n%s", unwanted, s)
		}
	}
}

func TestParseComicDate(t *testing.T) {
	for _, raw := range []string{"2024-06-02", "2024-06-02T11:13:05Z", "2024-06-02T11:13:05+00:00"} {
		if _, err := parseComicDate(raw); err != nil {
			t.Errorf("parseComicDate(%q) error: %v", raw, err)
		}
	}
	if got, err := parseComicDate(""); err != nil || !got.IsZero() {
		t.Errorf("empty date = %v, %v", got, err)
	}
	if _, err := parseComicDate("not-a-date"); err == nil {
		t.Fatal("invalid date should fail")
	}
}
