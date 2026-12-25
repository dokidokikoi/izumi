package game

import (
	"context"
	"izumi/db"
	"izumi/model"

	meta "github.com/dokidokikoi/go-common/meta/option"
	"github.com/dokidokikoi/go-common/middleware"
	"gorm.io/gorm"
)

type PanelResp struct {
	Games      int64 `json:"games"`
	LocalGames int64 `json:"local_games"`
	Tags       int64 `json:"tags"`
	UsedTags   int64 `json:"used_tags"`

	Comics         int64 `json:"comics"`
	ScrapedComics  int64 `json:"scraped_comics"`
	ComicLibraries int64 `json:"comic_libraries"`
	ComicTags      int64 `json:"comic_tags"`

	Asmr           int64 `json:"asmr"`
	AsmrWorks      int64 `json:"asmr_works"`
	AsmrLocalWorks int64 `json:"asmr_local_works"`
	AsmrTags       int64 `json:"asmr_tags"`

	Books        int64 `json:"books"`
	BookQueues   int64 `json:"book_queues"`
	BookReading  int64 `json:"book_reading"`
	BookFinished int64 `json:"book_finished"`
}

func countDistinct(ctx context.Context, query *gorm.DB, column string) (int64, error) {
	var count int64
	err := query.WithContext(ctx).Select("COUNT(DISTINCT " + column + ")").Scan(&count).Error
	return count, err
}

func (h *Handler) Panel(ctx context.Context, req *struct{}, op *middleware.PreHandleOptions) (*PanelResp, error) {
	store := db.GetStore()

	games, err := store.Game().Count(ctx, &model.Game{}, nil)
	if err != nil {
		return nil, err
	}
	p, err := store.Policy().Get(context.Background(), &model.Policy{Key: model.SystemPolicy{}.Key()}, nil)
	if err != nil {
		return nil, err
	}
	sp, err := model.Parse[model.SystemPolicy](p.Policy)
	if err != nil {
		return nil, err
	}
	var localGames int64
	for _, path := range sp.GameLibrary {
		infos, err := h.srv.Library().Ls(ctx, path, false, true)
		if err != nil {
			return nil, err
		}
		localGames += int64(len(infos))
	}
	tags, err := store.Tag().Count(ctx, &model.Tag{}, nil)
	if err != nil {
		return nil, err
	}
	usedTags, err := store.GameTag().Count(ctx, &model.GameTag{}, &meta.GetOption{
		Group: meta.Group{
			Fields: []string{"tag_id"},
		},
	})
	if err != nil {
		return nil, err
	}

	comics, err := store.Comic().Count(ctx, &model.Comic{}, nil)
	if err != nil {
		return nil, err
	}
	scrapedComics, err := store.Comic().Count(ctx, &model.Comic{Scraped: true}, nil)
	if err != nil {
		return nil, err
	}
	comicLibraries, err := countDistinct(ctx,
		store.Comic().ListComplexDB(ctx, &model.Comic{}, &meta.WhereNode{
			Conditions: []*meta.Condition{{Field: "library_path", Operator: meta.NOTEQUAL, Value: ""}},
		}, nil),
		"library_path",
	)
	if err != nil {
		return nil, err
	}
	comicTags, err := countDistinct(ctx,
		store.ComicTag().ListComplexDB(ctx, &model.ComicTag{}, nil, nil),
		"tag_id",
	)
	if err != nil {
		return nil, err
	}

	asmr, err := store.Asmr().Count(ctx, &model.ASMR{}, nil)
	if err != nil {
		return nil, err
	}
	asmrWorks, err := store.AsmrWork().Count(ctx, &model.ASMRWork{}, nil)
	if err != nil {
		return nil, err
	}
	asmrLocalWorks, err := store.AsmrWork().CountComplex(ctx, &model.ASMRWork{}, &meta.WhereNode{
		Conditions: []*meta.Condition{{Field: "path", Operator: meta.NOTEQUAL, Value: ""}},
	}, &meta.GetOption{})
	if err != nil {
		return nil, err
	}
	asmrTags, err := countDistinct(ctx,
		store.AsmrTag().ListComplexDB(ctx, &model.ASMRTag{}, nil, nil),
		"tag_id",
	)
	if err != nil {
		return nil, err
	}

	books, err := store.Book().Count(ctx, &model.Book{}, nil)
	if err != nil {
		return nil, err
	}
	bookQueues, err := store.BookQueue().Count(ctx, &model.BookQueue{}, nil)
	if err != nil {
		return nil, err
	}
	bookReading, err := store.Book().CountComplex(ctx, &model.Book{}, &meta.WhereNode{
		Conditions: []*meta.Condition{
			{Field: "progress", Operator: meta.GT, Value: 0},
			{Field: "progress", Operator: meta.LT, Value: 99.5},
		},
	}, &meta.GetOption{})
	if err != nil {
		return nil, err
	}
	bookFinished, err := store.Book().CountComplex(ctx, &model.Book{}, &meta.WhereNode{
		Conditions: []*meta.Condition{
			{Field: "progress", Operator: meta.GTE, Value: 99.5},
		},
	}, &meta.GetOption{})
	if err != nil {
		return nil, err
	}

	return &PanelResp{
		Games:          games,
		LocalGames:     localGames,
		Tags:           tags,
		UsedTags:       usedTags,
		Comics:         comics,
		ScrapedComics:  scrapedComics,
		ComicLibraries: comicLibraries,
		ComicTags:      comicTags,
		Asmr:           asmr,
		AsmrWorks:      asmrWorks,
		AsmrLocalWorks: asmrLocalWorks,
		AsmrTags:       asmrTags,
		Books:          books,
		BookQueues:     bookQueues,
		BookReading:    bookReading,
		BookFinished:   bookFinished,
	}, nil
}
