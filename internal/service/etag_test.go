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

func newTagTestStore(t *testing.T) db.IStore {
	t.Helper()
	gormDB, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "tags.db")), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := gormDB.AutoMigrate(
		&model.Tag{},
		&model.Etag{},
		&model.DecidedTag{},
		&model.GameTag{},
		&model.ASMRTag{},
		&model.ComicTag{},
		&model.CharacterTag{},
		&model.PersonTag{},
	); err != nil {
		t.Fatal(err)
	}
	return db.NewStoreWithDB(gormDB)
}

func TestDecideMergesExistingCanonicalTag(t *testing.T) {
	store := newTagTestStore(t)
	ctx := context.Background()

	et := &model.Etag{NS: "female", Key: "big_breasts", Name: "巨乳", Intro: "intro"}
	if err := store.Etag().Create(ctx, et, nil); err != nil {
		t.Fatal(err)
	}
	canonical := &model.Tag{NS: "female", Key: "big_breasts", Name: "big breasts"}
	if err := store.Tag().Create(ctx, canonical, nil); err != nil {
		t.Fatal(err)
	}
	target := &model.Tag{NS: "reclass", Key: "raw big", Name: "raw big"}
	if err := store.Tag().Create(ctx, target, nil); err != nil {
		t.Fatal(err)
	}

	for i, raw := range []string{"raw big", "raw big 2"} {
		if err := store.DecidedTag().Create(ctx, &model.DecidedTag{ID: int64(i + 1), Tag: raw, TagID: target.ID}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.DecidedTag().Create(ctx, &model.DecidedTag{ID: 3, Tag: "canonical raw", TagID: canonical.ID}, nil); err != nil {
		t.Fatal(err)
	}

	if err := store.GameTag().Create(ctx, &model.GameTag{GameID: 1, TagID: target.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.GameTag().Create(ctx, &model.GameTag{GameID: 2, TagID: target.ID}, nil); err != nil {
		t.Fatal(err)
	}
	// game 2 同时持有目标标签与规范标签，合并时不能产生重复联合主键。
	if err := store.GameTag().Create(ctx, &model.GameTag{GameID: 2, TagID: canonical.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.ComicTag().Create(ctx, &model.ComicTag{ComicID: 1, TagID: target.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.ComicTag().Create(ctx, &model.ComicTag{ComicID: 1, TagID: canonical.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.AsmrTag().Create(ctx, &model.ASMRTag{ASMRID: 1, TagID: canonical.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.CharacterTag().Create(ctx, &model.CharacterTag{CharacterID: 1, TagID: canonical.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.PersonTag().Create(ctx, &model.PersonTag{PersonID: 1, TagID: canonical.ID}, nil); err != nil {
		t.Fatal(err)
	}

	got, err := NewEtag(store).Decide(ctx, target.ID, "raw big", "female", "big_breasts")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != target.ID {
		t.Fatalf("kept tag id = %d, want %d", got.ID, target.ID)
	}
	if got.NS != "female" || got.Key != "big_breasts" || got.Name != "巨乳" || got.Intro != "intro" {
		t.Fatalf("decided tag = %+v", got)
	}

	tags, err := store.Tag().List(ctx, &model.Tag{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 1 || tags[0].ID != target.ID {
		t.Fatalf("tags = %+v, want only target tag %d", tags, target.ID)
	}

	decided, err := store.DecidedTag().List(ctx, &model.DecidedTag{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(decided) != 3 {
		t.Fatalf("decided tags = %+v", decided)
	}
	for _, d := range decided {
		if d.TagID != target.ID {
			t.Errorf("decided tag %q points to %d, want %d", d.Tag, d.TagID, target.ID)
		}
	}

	assertTagRefs := func(name string, count int64, tagID uint) {
		t.Helper()
		switch name {
		case "game":
			n, err := store.GameTag().Count(ctx, &model.GameTag{TagID: tagID}, nil)
			if err != nil || n != count {
				t.Errorf("game_tag count for tag %d = %d, %v; want %d", tagID, n, err, count)
			}
		case "comic":
			n, err := store.ComicTag().Count(ctx, &model.ComicTag{TagID: tagID}, nil)
			if err != nil || n != count {
				t.Errorf("comic_tag count for tag %d = %d, %v; want %d", tagID, n, err, count)
			}
		}
	}
	assertTagRefs("game", 2, target.ID)
	assertTagRefs("game", 0, canonical.ID)
	assertTagRefs("comic", 1, target.ID)
	assertTagRefs("comic", 0, canonical.ID)

	if n, err := store.AsmrTag().Count(ctx, &model.ASMRTag{TagID: target.ID}, nil); err != nil || n != 1 {
		t.Errorf("asmr_tag count = %d, %v", n, err)
	}
	if n, err := store.CharacterTag().Count(ctx, &model.CharacterTag{TagID: target.ID}, nil); err != nil || n != 1 {
		t.Errorf("character_tag count = %d, %v", n, err)
	}
	if n, err := store.PersonTag().Count(ctx, &model.PersonTag{TagID: target.ID}, nil); err != nil || n != 1 {
		t.Errorf("person_tag count = %d, %v", n, err)
	}
}

func TestDecideUpdatesTagInPlaceWhenCanonicalMissing(t *testing.T) {
	store := newTagTestStore(t)
	ctx := context.Background()

	if err := store.Etag().Create(ctx, &model.Etag{NS: "male", Key: "glasses", Name: "眼镜"}, nil); err != nil {
		t.Fatal(err)
	}
	target := &model.Tag{NS: "reclass", Key: "raw", Name: "raw"}
	if err := store.Tag().Create(ctx, target, nil); err != nil {
		t.Fatal(err)
	}
	got, err := NewEtag(store).Decide(ctx, target.ID, "", "male", "glasses")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != target.ID || got.NS != "male" || got.Key != "glasses" || got.Name != "眼镜" {
		t.Fatalf("decided tag = %+v", got)
	}
	if n, err := store.Tag().Count(ctx, &model.Tag{}, nil); err != nil || n != 1 {
		t.Fatalf("tag count = %d, %v", n, err)
	}
}

func TestCreateLReusesExistingTags(t *testing.T) {
	store := newTagTestStore(t)
	ctx := context.Background()

	existing := &model.Tag{NS: "female", Key: "big_breasts", Name: "巨乳"}
	if err := store.Tag().Create(ctx, existing, nil); err != nil {
		t.Fatal(err)
	}
	byKey := &model.Tag{NS: "female", Key: "big_breasts", Name: "Big Breasts"}
	if err := NewTag(store).CreateL(ctx, byKey); err != nil {
		t.Fatal(err)
	}
	if byKey.ID != existing.ID {
		t.Fatalf("CreateL created/reused wrong tag: %+v, want id %d", byKey, existing.ID)
	}

	reclass := &model.Tag{NS: model.NS_RECLASS, Key: "foo", Name: "Foo"}
	if err := store.Tag().Create(ctx, reclass, nil); err != nil {
		t.Fatal(err)
	}
	raw := &model.Tag{Name: "Foo"}
	if err := NewTag(store).CreateL(ctx, raw); err != nil {
		t.Fatal(err)
	}
	if raw.ID != reclass.ID {
		t.Fatalf("CreateL reclass tag id = %d, want %d", raw.ID, reclass.ID)
	}
	dtag, err := store.DecidedTag().Get(ctx, &model.DecidedTag{Tag: "Foo"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if dtag.TagID != reclass.ID {
		t.Fatalf("decided tag points to %d, want %d", dtag.TagID, reclass.ID)
	}
	if n, err := store.Tag().Count(ctx, &model.Tag{}, nil); err != nil || n != 2 {
		t.Fatalf("tag count = %d, %v; want 2", n, err)
	}
}
