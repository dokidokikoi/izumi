package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"izumi/config"
	"izumi/model"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestScanDeletesComicsWithMissingPath(t *testing.T) {
	oldDataDir := config.DataDir
	config.DataDir = t.TempDir()
	t.Cleanup(func() { config.DataDir = oldDataDir })

	dir := t.TempDir()
	keepArchive := filepath.Join(dir, "keep.cbz")
	missingArchive := filepath.Join(dir, "missing.cbz")
	writeTestArchive(t, keepArchive)

	ctx := context.Background()
	store := newComicScanTestStore(t)
	srv := NewComic(store)

	seed := func(path string) *model.Comic {
		c := &model.Comic{
			UUID:        uuid.NewString(),
			Path:        path,
			PathHash:    comicPathHash(path),
			LibraryPath: dir,
			FileName:    filepath.Base(path),
			Format:      "cbz",
			Name:        filepath.Base(path),
		}
		if err := store.Comic().Create(ctx, c, nil); err != nil {
			t.Fatal(err)
		}
		return c
	}
	keep := seed(keepArchive)
	missing := seed(missingArchive)
	tag := &model.Tag{NS: model.NS_FEMALE, Key: "test_tag", Name: "test"}
	if err := store.Tag().Create(ctx, tag, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.ComicTag().Create(ctx, &model.ComicTag{ComicID: missing.ID, TagID: tag.ID}, nil); err != nil {
		t.Fatal(err)
	}

	res, err := srv.Scan(ctx, []ComicArchive{{Path: keepArchive, LibraryPath: dir}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted != 1 {
		t.Fatalf("deleted = %d, want 1 (result=%+v)", res.Deleted, res)
	}
	if _, err := store.Comic().Get(ctx, &model.Comic{ID: missing.ID}, nil); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("missing comic still exists: err=%v", err)
	}
	joins, err := store.ComicTag().List(ctx, &model.ComicTag{ComicID: missing.ID}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(joins) != 0 {
		t.Fatalf("comic tags not deleted: %+v", joins)
	}
	if _, err := store.Comic().Get(ctx, &model.Comic{ID: keep.ID}, nil); err != nil {
		t.Fatalf("existing comic should be kept: %v", err)
	}

	// 即使本次没有扫描到任何压缩包，也应清理路径已不存在的记录。
	if err := os.Remove(keepArchive); err != nil {
		t.Fatal(err)
	}
	res, err = srv.Scan(ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted != 1 {
		t.Fatalf("deleted = %d, want 1 (result=%+v)", res.Deleted, res)
	}
	if _, err := store.Comic().Get(ctx, &model.Comic{ID: keep.ID}, nil); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("removed comic still exists: err=%v", err)
	}
}
