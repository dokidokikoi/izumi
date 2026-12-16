package service

import (
	"context"
	"path/filepath"
	"testing"

	"izumi/db"
	"izumi/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func newTagListTestStore(t *testing.T) db.IStore {
	t.Helper()
	gormDB, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "tag_list.db")), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := gormDB.AutoMigrate(
		&model.Tag{},
		&model.GameTag{},
		&model.ASMRTag{},
		&model.ComicTag{},
	); err != nil {
		t.Fatal(err)
	}
	return db.NewStoreWithDB(gormDB)
}

func TestListByMediaExtractsTagsFromAssociationTables(t *testing.T) {
	store := newTagListTestStore(t)
	ctx := context.Background()

	gameTag := &model.Tag{NS: "female", Key: "game_tag", Name: "Game Tag"}
	asmrTag := &model.Tag{NS: "female", Key: "asmr_tag", Name: "Asmr Tag"}
	comicTag := &model.Tag{NS: "female", Key: "comic_tag", Name: "Comic Tag"}
	unusedTag := &model.Tag{NS: "female", Key: "unused", Name: "Unused"}
	for _, tag := range []*model.Tag{gameTag, asmrTag, comicTag, unusedTag} {
		if err := store.Tag().Create(ctx, tag, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.GameTag().Create(ctx, &model.GameTag{GameID: 1, TagID: gameTag.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.GameTag().Create(ctx, &model.GameTag{GameID: 2, TagID: gameTag.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.AsmrTag().Create(ctx, &model.ASMRTag{ASMRID: 1, TagID: asmrTag.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.ComicTag().Create(ctx, &model.ComicTag{ComicID: 1, TagID: comicTag.ID}, nil); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		media string
		want  string
	}{
		{"game", gameTag.Name},
		{"asmr", asmrTag.Name},
		{"comic", comicTag.Name},
	}
	tagSvc := NewTag(store)
	for _, tc := range cases {
		list, total, err := tagSvc.ListByMedia(ctx, tc.media, "", "", 1, 100)
		if err != nil {
			t.Fatalf("ListByMedia(%s) error: %v", tc.media, err)
		}
		if total != 1 || len(list) != 1 {
			t.Fatalf("ListByMedia(%s) = %d/%d, want 1/1: %+v", tc.media, len(list), total, list)
		}
		if list[0].Name != tc.want {
			t.Fatalf("ListByMedia(%s) got %q, want %q", tc.media, list[0].Name, tc.want)
		}
	}

	if _, _, err := tagSvc.ListByMedia(ctx, "unknown", "", "", 1, 100); err == nil {
		t.Fatal("invalid media type should error")
	}
}
