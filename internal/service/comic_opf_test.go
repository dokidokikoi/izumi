package service

import (
	"archive/zip"
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"izumi/config"
	"izumi/db"
	"izumi/internal/opf"
	"izumi/model"

	meta "github.com/dokidokikoi/go-common/meta/option"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestApplyComicOPF(t *testing.T) {
	c := &model.Comic{Name: "local", Path: "/library/local.cbz"}
	pkg := &opf.Package{
		UniqueIdentifier: "uuid_id",
		Metadata: opf.Metadata{
			Identifiers: []opf.Identifier{
				{ID: "calibre_id", Scheme: "calibre", Value: "46882"},
				{ID: "uuid_id", Scheme: "uuid", Value: "uuid-from-opf"},
				{ID: "ehentai_id", Scheme: "EHENTAI", Value: "695827_f5e806a4bc_1"},
				{ID: "nhentai_id", Scheme: "nhentai", Value: "123"},
				{ID: "hitomi_id", Scheme: "hitomi", Value: "456"},
				{ID: "dlsite_id", Scheme: "dlsite", Value: "RJ123456"},
			},
			Titles:   []string{"OPF Title", "JP Title"},
			Creators: []opf.Person{{Value: "Artist One"}},
			Subjects: []string{
				"female:big_breasts",
				"parody:touhou",
				"group:circle",
				"plain subject",
				"language:chinese",
			},
			Publishers:   []string{"Circle"},
			Descriptions: []opf.Description{{Value: "  story text  "}},
			Languages:    []string{"zh"},
			Dates:        []string{"0101-01-01T00:00:00+00:00"},
			Metas: []opf.Meta{
				{Name: "calibre:rating", Content: "9"},
				{Name: "calibre:timestamp", Content: "2024-06-02T11:13:05.420659+00:00"},
			},
		},
	}

	tags := applyComicOPF(c, pkg)

	if c.UUID != "uuid-from-opf" {
		t.Fatalf("uuid = %q", c.UUID)
	}
	if c.Name != "local" {
		t.Fatalf("local name changed: %q", c.Name)
	}
	if len(c.Alias) != 2 || c.Alias[0] != "OPF Title" || c.Alias[1] != "JP Title" {
		t.Fatalf("alias = %v", c.Alias)
	}
	if len(c.RelIDs) != 4 {
		t.Fatalf("rel ids = %v", c.RelIDs)
	}
	if c.RelIDs[0] != "ehentai:695827_f5e806a4bc_1" {
		t.Fatalf("rel ids = %v", c.RelIDs)
	}
	if len(c.Links) != 4 {
		t.Fatalf("links = %+v", c.Links)
	}
	linkByURL := map[string]model.Link{}
	for _, l := range c.Links {
		linkByURL[l.Url] = l
	}
	for _, want := range []string{
		"https://e-hentai.org/g/695827/f5e806a4bc/",
		"https://nhentai.net/g/123/",
		"https://hitomi.la/galleries/456.html",
		"https://www.dlsite.com/maniax/work/=/product_id/RJ123456.html",
	} {
		if _, ok := linkByURL[want]; !ok {
			t.Errorf("missing link %q in %+v", want, c.Links)
		}
	}
	if c.Story != "story text" || c.Language != "zh" || c.Rating != 9 {
		t.Fatalf("story/language/rating = %q/%q/%v", c.Story, c.Language, c.Rating)
	}
	if !c.IssueDate.IsZero() {
		t.Fatalf("placeholder date should be zero: %v", c.IssueDate)
	}
	if !c.Scraped || c.ScrapedAt == nil {
		t.Fatal("comic should be marked scraped")
	}
	wantTime := time.Date(2024, 6, 2, 11, 13, 5, 420659000, time.UTC)
	if !c.ScrapedAt.Equal(wantTime) {
		t.Fatalf("scraped at = %v, want %v", c.ScrapedAt, wantTime)
	}
	if c.Series != "touhou" {
		t.Fatalf("series = %q", c.Series)
	}

	tagKeys := map[string]string{}
	for _, tag := range tags {
		tagKeys[tag.NS+":"+tag.Key] = tag.Name
	}
	for _, want := range []string{"female:big_breasts", "parody:touhou", "other:plain_subject", "artist:artist_one", "group:circle"} {
		if _, ok := tagKeys[want]; !ok {
			t.Errorf("missing tag %q in %+v", want, tagKeys)
		}
	}
	if tagKeys["group:circle"] != "Circle" {
		t.Errorf("publisher should restore group name: %+v", tagKeys)
	}
	if _, ok := tagKeys["language:chinese"]; ok {
		t.Errorf("language tag should be dropped: %+v", tagKeys)
	}
}

func writeTestArchive(t *testing.T, path string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("1.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(pngBuf.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func newComicScanTestStore(t *testing.T) db.IStore {
	t.Helper()
	gormDB, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "comic.db")), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := gormDB.AutoMigrate(
		&model.Tag{},
		&model.ComicTag{},
		&model.DecidedTag{},
	); err != nil {
		t.Fatal(err)
	}
	// SQLite 不支持 Postgres 的 GIN 索引，直接建表以兼容 model.Comic 的字段。
	if err := gormDB.Exec(`CREATE TABLE comics (
		id integer PRIMARY KEY AUTOINCREMENT,
		uuid char(36),
		rel_ids text,
		path text,
		path_hash char(32),
		library_path text,
		file_name varchar(512),
		format varchar(16),
		size integer,
		page_count integer,
		mod_time datetime,
		name varchar(512),
		alias text,
		cover varchar(512),
		type varchar(64),
		language varchar(32),
		series varchar(512),
		issue_date datetime,
		story text,
		uploader varchar(255),
		rating real,
		favorites integer,
		links jsonb,
		other_info text,
		scraped_at datetime,
		scraped numeric DEFAULT false,
		last_read_page integer DEFAULT 0,
		last_read_at datetime,
		created_at datetime,
		updated_at datetime
	)`).Error; err != nil {
		t.Fatal(err)
	}
	return db.NewStoreWithDB(gormDB)
}

func TestScanLoadsOPFOnlyForNewRecords(t *testing.T) {
	oldDataDir := config.DataDir
	config.DataDir = t.TempDir()
	t.Cleanup(func() { config.DataDir = oldDataDir })

	dir := t.TempDir()
	archive := filepath.Join(dir, "book.cbz")
	writeTestArchive(t, archive)
	opfPath := filepath.Join(dir, "book.opf")
	writeOPF := func(title string) {
		pkg := &opf.Package{
			UniqueIdentifier: "uuid_id",
			Metadata: opf.Metadata{
				Identifiers: []opf.Identifier{
					{ID: "uuid_id", Scheme: "uuid", Value: "uuid-scan"},
					{ID: "ehentai_id", Scheme: "ehentai", Value: "695827_f5e806a4bc"},
				},
				Titles:       []string{title},
				Creators:     []opf.Person{{Value: "Artist One"}},
				Subjects:     []string{"female:big_breasts"},
				Descriptions: []opf.Description{{Value: "story text"}},
				Languages:    []string{"zh"},
				Metas:        []opf.Meta{{Name: "calibre:rating", Content: "8"}},
			},
		}
		if err := opf.WriteOPF(opfPath, pkg); err != nil {
			t.Fatal(err)
		}
	}
	writeOPF("First Title")

	ctx := context.Background()
	store := newComicScanTestStore(t)
	srv := NewComic(store)

	res, err := srv.Scan(ctx, []ComicArchive{{Path: archive, LibraryPath: dir}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Created != 1 || res.Failed != 0 {
		t.Fatalf("scan result = %+v", res)
	}

	c, err := store.Comic().Get(ctx, &model.Comic{PathHash: comicPathHash(archive)}, &meta.GetOption{Preload: []string{"Tags"}})
	if err != nil {
		t.Fatal(err)
	}
	if !c.Scraped || c.ScrapedAt == nil {
		t.Fatal("new comic with OPF should be scraped")
	}
	if c.UUID != "uuid-scan" {
		t.Fatalf("uuid = %q", c.UUID)
	}
	if len(c.Alias) != 1 || c.Alias[0] != "First Title" {
		t.Fatalf("alias = %v", c.Alias)
	}
	if len(c.RelIDs) != 1 || c.RelIDs[0] != "ehentai:695827_f5e806a4bc" {
		t.Fatalf("rel ids = %v", c.RelIDs)
	}
	if len(c.Links) != 1 || c.Links[0].Url != "https://e-hentai.org/g/695827/f5e806a4bc/" {
		t.Fatalf("links = %+v", c.Links)
	}
	if c.Story != "story text" || c.Language != "zh" || c.Rating != 8 {
		t.Fatalf("metadata = %+v", c)
	}
	if len(c.Tags) != 2 {
		t.Fatalf("tags = %+v", c.Tags)
	}

	// 数据库中已有记录时，即使 OPF 变化也不再重新加载。
	writeOPF("Second Title")
	if _, err := srv.Scan(ctx, []ComicArchive{{Path: archive, LibraryPath: dir}}, nil); err != nil {
		t.Fatal(err)
	}
	c2, err := store.Comic().Get(ctx, &model.Comic{ID: c.ID}, &meta.GetOption{Preload: []string{"Tags"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(c2.Alias) != 1 || c2.Alias[0] != "First Title" {
		t.Fatalf("existing db record should not be reloaded from opf: alias = %v", c2.Alias)
	}
}
