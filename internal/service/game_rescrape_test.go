package service

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"izumi/db"
	"izumi/internal/handler"
	"izumi/model"
	"izumi/scraper"
	"izumi/scraper/event"

	"github.com/lib/pq"
	"gorm.io/datatypes"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type testGame struct {
	ID         uint
	RelIDs     pq.StringArray `gorm:"type:text[]"`
	Name       string
	Alias      pq.StringArray `gorm:"type:text[]"`
	Cover      string
	Images     pq.StringArray `gorm:"type:text[]"`
	CategoryID uint
	Price      string
	IssueDate  time.Time
	Story      string
	Links      datatypes.JSONSlice[model.Link] `gorm:"type:json"`
	OtherInfo  string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func (testGame) TableName() string {
	return "games"
}

type fakeGameScraper struct {
	item *scraper.GameItem
	err  error
}

func (f *fakeGameScraper) GetGameItem(_ string) (*scraper.GameItem, error) {
	return f.item, f.err
}
func (f *fakeGameScraper) SearchGame(_ string, _ int) ([]*scraper.SearchItem, error) {
	return nil, nil
}
func (f *fakeGameScraper) GetName() string             { return "vndb" }
func (f *fakeGameScraper) SetHeader(map[string]string) {}
func (f *fakeGameScraper) SetProxy(string)             {}

func newGameTestStore(t *testing.T) db.IStore {
	t.Helper()
	gormDB, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "game.db")), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := gormDB.AutoMigrate(
		&testGame{},
		&model.GameInstance{},
		&model.Category{},
		&model.Brand{},
		&model.Series{},
		&model.Tag{},
		&model.GameTag{},
		&model.GameBrands{},
		&model.GameSeries{},
		&model.GameCharacter{},
		&model.GameStaff{},
	); err != nil {
		t.Fatal(err)
	}
	// 测试不涉及角色/人员创建，使用最小表结构即可满足空查询。
	if err := gormDB.Exec("CREATE TABLE characters (id integer primary key, weight integer default 0)").Error; err != nil {
		t.Fatal(err)
	}
	if err := gormDB.Exec("CREATE TABLE people (id integer primary key)").Error; err != nil {
		t.Fatal(err)
	}
	return db.NewStoreWithDB(gormDB)
}

func TestGameRescrapeFromLinks(t *testing.T) {
	store := newGameTestStore(t)
	ctx := context.Background()

	oldCat := &model.Category{Name: "旧分类"}
	if err := store.Category().Create(ctx, oldCat, nil); err != nil {
		t.Fatal(err)
	}
	game := &model.Game{
		Name:       "旧游戏",
		RelIDs:     pq.StringArray{"vndb:v1", "custom:old"},
		Alias:      pq.StringArray{"旧别名"},
		Links:      datatypes.JSONSlice[model.Link]{{Name: "旧官网", Url: "https://example.com/old", Type: model.LinkTypeOfficial}},
		CategoryID: oldCat.ID,
		OtherInfo:  "旧的其他信息",
	}
	if err := store.Game().Create(ctx, game, nil); err != nil {
		t.Fatal(err)
	}
	ins := &model.GameInstance{GameID: game.ID, Version: "v1", Path: "/games/test"}
	if err := store.GameInstance().Create(ctx, ins, nil); err != nil {
		t.Fatal(err)
	}

	oldScraper, hadOld := event.GameScraperMap["vndb"]
	event.GameScraperMap["vndb"] = &fakeGameScraper{item: &scraper.GameItem{
		GameVo: handler.GameVo{
			RelIDs:    []string{"vndb:v1"},
			Name:      "新游戏",
			Alias:     []string{"新别名"},
			Story:     "新的简介",
			Price:     "100",
			IssueDate: time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC),
			OtherInfo: "新的其他信息",
			Category:  &model.Category{Name: "新分类"},
			Links:     []model.Link{{Name: "vndb", Url: "https://vndb.org/v1", Type: model.LinkTypeSource}},
		},
		ScraperName: "vndb",
	}}
	defer func() {
		if hadOld {
			event.GameScraperMap["vndb"] = oldScraper
		} else {
			delete(event.GameScraperMap, "vndb")
		}
	}()

	vo, err := NewGame(store).Rescrape(ctx, game.ID, handler.GameRescrapeReq{
		GameID: game.ID,
		Links:  []model.Link{{Name: "vndb", Url: "https://vndb.org/v1", Type: model.LinkTypeSource}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if vo.ID != game.ID {
		t.Errorf("game id = %d, want %d", vo.ID, game.ID)
	}
	if vo.Name != "新游戏" || vo.Story != "新的简介" || vo.OtherInfo != "新的其他信息" {
		t.Errorf("unexpected updated game: %+v", vo)
	}
	if vo.Price != "100" || vo.IssueDate.Year() != 2024 {
		t.Errorf("price/date not updated: price=%q date=%v", vo.Price, vo.IssueDate)
	}
	if vo.Category == nil || vo.Category.Name != "新分类" {
		t.Errorf("category = %+v, want 新分类", vo.Category)
	}
	// 保留原有别名/相关链接/关联 ID，并合并新值
	if len(vo.Alias) != 2 {
		t.Errorf("alias = %v, want old + new", vo.Alias)
	}
	urls := map[string]bool{}
	for _, l := range vo.Links {
		urls[l.Url] = true
	}
	if !urls["https://example.com/old"] || !urls["https://vndb.org/v1"] {
		t.Errorf("links = %+v, want old + new", vo.Links)
	}
	relIDs := map[string]bool{}
	for _, id := range vo.RelIDs {
		relIDs[id] = true
	}
	if !relIDs["custom:old"] || !relIDs["vndb:v1"] {
		t.Errorf("rel_ids = %v", vo.RelIDs)
	}
	// 游戏版本实例应保持不变
	instances, err := store.GameInstance().List(ctx, &model.GameInstance{GameID: game.ID}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(instances) != 1 || instances[0].Path != "/games/test" {
		t.Errorf("instances = %+v", instances)
	}
	// 所有刮削源失败时返回错误
	event.GameScraperMap["vndb"] = &fakeGameScraper{err: errors.New("boom")}
	if _, err := NewGame(store).Rescrape(ctx, game.ID, handler.GameRescrapeReq{
		GameID: game.ID,
		Links:  []model.Link{{Name: "vndb", Url: "https://vndb.org/v1"}},
	}); err == nil {
		t.Fatal("expected rescrape error when all scrapers fail")
	}
}

func TestGameRescrapeWithoutScrapableLinks(t *testing.T) {
	store := newGameTestStore(t)
	ctx := context.Background()
	game := &model.Game{Name: "无来源", Links: datatypes.JSONSlice[model.Link]{{Name: "官网", Url: "https://example.com"}}}
	if err := store.Game().Create(ctx, game, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := NewGame(store).Rescrape(ctx, game.ID, handler.GameRescrapeReq{GameID: game.ID}); err == nil {
		t.Fatal("expected error when no scrapable links")
	}
}
