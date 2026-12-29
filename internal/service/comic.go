package service

import (
	"context"
	"errors"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"izumi/db"
	"izumi/internal/handler"
	"izumi/model"
	"izumi/scraper"

	zaplog "github.com/dokidokikoi/go-common/log/zap"
	meta "github.com/dokidokikoi/go-common/meta/option"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ComicScanResult struct {
	Total   int      `json:"total"`
	Created int      `json:"created"`
	Updated int      `json:"updated"`
	Skipped int      `json:"skipped"`
	Failed  int      `json:"failed"`
	Deleted int      `json:"deleted"`
	Errors  []string `json:"errors,omitempty"`
}

type IComic interface {
	CollectArchives(roots []string) ([]ComicArchive, error)
	CollectArchivesFromPath(path string, libraryRoots []string) ([]ComicArchive, error)
	Scan(ctx context.Context, archives []ComicArchive, progress func(done, total int)) (ComicScanResult, error)
	BackfillLibraries(ctx context.Context) error
	Libraries(ctx context.Context) ([]handler.ComicLibraryVo, error)
	GetVOByID(ctx context.Context, id uint) (*handler.ComicVo, error)
	GetVOByPath(ctx context.Context, path string) (*handler.ComicVo, error)
	Search(ctx context.Context, param handler.ComicListReq, opt *meta.ListOption) (int64, []handler.ComicVo, error)
	MergeAndPersist(ctx context.Context, path string, comicID uint, items []scraper.ComicItem) (*handler.ComicVo, error)
	UpdateMetadata(ctx context.Context, comicID uint, req handler.ComicUpdateReq) (*handler.ComicVo, error)
	WriteOPF(ctx context.Context, comicID uint) error

	// 阅读相关
	Pages(ctx context.Context, comicID uint) ([]ComicPage, error)
	Page(ctx context.Context, comicID uint, index int, quality string) (*ComicPageContent, error)
	CoverPath(ctx context.Context, comicID uint) (string, error)
	ArchivePath(ctx context.Context, comicID uint) (path string, fileName string, err error)
	UpdateProgress(ctx context.Context, comicID uint, page int) (*handler.ComicVo, error)
}

var _ IComic = (*comicSrv)(nil)

type comicSrv struct {
	store db.IStore
}

func NewComic(store db.IStore) *comicSrv {
	return &comicSrv{store: store}
}

func (s *comicSrv) GetVOByID(ctx context.Context, id uint) (*handler.ComicVo, error) {
	c, err := s.store.Comic().Get(ctx, &model.Comic{ID: id}, &meta.GetOption{Preload: []string{"Tags"}})
	if err != nil {
		return nil, err
	}
	vo := handler.Comic2Vo(*c)
	return &vo, nil
}

func (s *comicSrv) GetVOByPath(ctx context.Context, path string) (*handler.ComicVo, error) {
	abs, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return nil, err
	}
	c, err := s.store.Comic().Get(ctx, &model.Comic{PathHash: comicPathHash(abs)}, &meta.GetOption{Preload: []string{"Tags"}})
	if err != nil {
		return nil, err
	}
	vo := handler.Comic2Vo(*c)
	return &vo, nil
}

func (s *comicSrv) Search(ctx context.Context, param handler.ComicListReq, opt *meta.ListOption) (int64, []handler.ComicVo, error) {
	head := &meta.WhereNode{}
	node := head
	if opt == nil {
		opt = meta.NewListOption(nil,
			meta.WithPage(param.Page),
			meta.WithPageSize(param.PageSize),
			meta.WithOrderBy(param.OrderBy),
		)
	}
	if isRandomOrder(param.OrderBy) || isRandomOrder(opt.Order) {
		// random() 同时适用于 PostgreSQL 与 SQLite。
		opt.Order = "random()"
	} else if opt.Order == "" && param.OrderBy != "" {
		opt.Order = param.OrderBy
	}
	opt.GetOption.Preload = append(opt.GetOption.Preload, "Tags")

	if keyword := strings.TrimSpace(param.Keyword); keyword != "" {
		like := "%" + keyword + "%"
		node.Next = &meta.WhereNode{Conditions: []*meta.Condition{
			{Field: "name", Operator: meta.LIKE, Value: like},
			// alias 是 text[]，Postgres 不能直接 LIKE；转成文本再匹配（SQLite 下也安全）。
			{Field: "CAST(alias AS text)", Operator: meta.LIKE, Value: like},
		}}
		if param.FullText {
			node.Next.Conditions = append(node.Next.Conditions,
				&meta.Condition{Field: "story", Operator: meta.LIKE, Value: like},
				&meta.Condition{Field: "other_info", Operator: meta.LIKE, Value: like},
			)
		}
		node = node.Next
	}
	if len(param.Tags) > 0 {
		opt.GetOption.Join = append(opt.GetOption.Join, &meta.Join{
			Method:         meta.INNER_JOIN,
			Table:          model.Comic{}.TableName(),
			JoinTable:      model.ComicTag{}.TableName(),
			TableField:     "id",
			JoinTableField: "comic_id",
			JoinTableCondition: []meta.Condition{{
				Field:    "tag_id",
				Operator: meta.IN,
				Value:    param.Tags,
			}},
		})
		opt.Group = meta.Group{
			Fields: []string{"id"},
			Having: &meta.WhereNode{Conditions: []*meta.Condition{{
				Field:    "COUNT(DISTINCT tag_id)",
				Operator: meta.EQUAL,
				Value:    len(param.Tags),
			}}},
		}
	}
	if param.Type != "" {
		node.Next = &meta.WhereNode{Conditions: []*meta.Condition{{Field: "type", Operator: meta.EQUAL, Value: param.Type}}}
		node = node.Next
	}
	if param.Language != "" {
		node.Next = &meta.WhereNode{Conditions: []*meta.Condition{{Field: "language", Operator: meta.EQUAL, Value: param.Language}}}
		node = node.Next
	}
	if library := strings.TrimSpace(param.Library); library != "" {
		if abs, err := filepath.Abs(filepath.Clean(library)); err == nil {
			library = abs
		}
		node.Next = &meta.WhereNode{Conditions: []*meta.Condition{{Field: "library_path", Operator: meta.EQUAL, Value: library}}}
		node = node.Next
	}
	if param.Scraped != nil {
		node.Next = &meta.WhereNode{Conditions: []*meta.Condition{{Field: "scraped", Operator: meta.EQUAL, Value: *param.Scraped}}}
		node = node.Next
	}
	node = appendTimeRange(node, "issue_date", param.IssueDateRange)
	node = appendTimeRange(node, "created_at", param.CreatedAtRange)

	list, err := s.store.Comic().ListComplex(ctx, &model.Comic{}, head.Next, opt)
	if err != nil {
		return 0, nil, err
	}
	total, err := s.store.Comic().CountComplex(ctx, &model.Comic{}, head.Next, &opt.GetOption)
	if err != nil {
		return 0, nil, err
	}
	vos := make([]handler.ComicVo, 0, len(list))
	for _, c := range list {
		vos = append(vos, handler.Comic2Vo(*c))
	}
	return total, vos, nil
}

// appendTimeRange 追加一个时间范围条件链（GTE + 可选 LTE）。
func appendTimeRange(node *meta.WhereNode, field string, rng []time.Time) *meta.WhereNode {
	if len(rng) == 0 {
		return node
	}
	node.Next = &meta.WhereNode{Conditions: []*meta.Condition{{Field: field, Operator: meta.GTE, Value: rng[0]}}}
	node = node.Next
	if len(rng) > 1 {
		node.Next = &meta.WhereNode{Conditions: []*meta.Condition{{Field: field, Operator: meta.LTE, Value: rng[1]}}}
		node = node.Next
	}
	return node
}

func (s *comicSrv) WriteOPF(ctx context.Context, comicID uint) error {
	c, err := s.store.Comic().Get(ctx, &model.Comic{ID: comicID}, &meta.GetOption{Preload: []string{"Tags"}})
	if err != nil {
		return err
	}
	return s.writeComicOPF(c)
}

// mangaLibraryRoots 读取 system policy 中配置的漫画库根目录并归一化去重。
func (s *comicSrv) mangaLibraryRoots(ctx context.Context) ([]string, error) {
	p, err := s.store.Policy().Get(ctx, &model.Policy{Key: model.SystemPolicy{}.Key()}, nil)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	sp, err := model.Parse[model.SystemPolicy](p.Policy)
	if err != nil {
		return nil, err
	}
	return normalizeComicRoots(sp.MangaLibrary), nil
}

// Libraries 返回漫画库大分类列表：配置的根目录（含空分类）+ 已入库的其它分类。
func (s *comicSrv) Libraries(ctx context.Context) ([]handler.ComicLibraryVo, error) {
	roots, err := s.mangaLibraryRoots(ctx)
	if err != nil {
		return nil, err
	}

	byPath := make(map[string]*handler.ComicLibraryVo, len(roots))
	order := make([]string, 0, len(roots))
	addLibrary := func(path string) *handler.ComicLibraryVo {
		if lib, ok := byPath[path]; ok {
			return lib
		}
		name := filepath.Base(path)
		if path == "" || name == "." || name == string(filepath.Separator) {
			name = "未分类"
		}
		lib := &handler.ComicLibraryVo{
			Path:     path,
			Name:     name,
			CoverIDs: make([]uint, 0, 4),
		}
		byPath[path] = lib
		order = append(order, path)
		return lib
	}
	for _, root := range roots {
		addLibrary(root)
	}
	for _, path := range order {
		comics, err := s.store.Comic().List(ctx, &model.Comic{LibraryPath: path}, meta.NewListOption(nil, meta.WithOrderBy("id desc"), meta.WithPageSize(4)))
		if err != nil {
			return nil, err
		}
		lib := byPath[path]
		for _, c := range comics {
			if c.Cover != "" && len(lib.CoverIDs) < 4 {
				lib.CoverIDs = append(lib.CoverIDs, c.ID)
			}
		}
		count, err := s.store.Comic().Count(ctx, &model.Comic{LibraryPath: path}, &meta.GetOption{})
		if err != nil {
			return nil, err
		}
		lib.ComicCount = count
	}

	// 非配置来源的分类（例如单独导入）排在配置分类之后，按名称排序。
	configured := make(map[string]struct{}, len(roots))
	for _, root := range roots {
		configured[root] = struct{}{}
	}
	extra := make([]string, 0)
	for _, path := range order {
		if _, ok := configured[path]; !ok {
			extra = append(extra, path)
		}
	}
	sort.Slice(extra, func(i, j int) bool {
		ni, nj := byPath[extra[i]].Name, byPath[extra[j]].Name
		if ni == nj {
			return extra[i] < extra[j]
		}
		return ni < nj
	})
	ordered := make([]handler.ComicLibraryVo, 0, len(order))
	for _, root := range roots {
		if lib, ok := byPath[root]; ok {
			ordered = append(ordered, *lib)
		}
	}
	for _, path := range extra {
		ordered = append(ordered, *byPath[path])
	}
	return ordered, nil
}

// BackfillLibraries 为历史记录按当前 manga_library 配置回填所属分类。
func (s *comicSrv) BackfillLibraries(ctx context.Context) error {
	roots, err := s.mangaLibraryRoots(ctx)
	if err != nil {
		return err
	}
	if len(roots) == 0 {
		return nil
	}
	comics, err := s.store.Comic().List(ctx, &model.Comic{}, nil)
	if err != nil {
		return err
	}
	for _, c := range comics {
		libPath := resolveLibraryPath(c.Path, roots, "")
		if libPath == "" || c.LibraryPath == libPath {
			continue
		}
		c.LibraryPath = libPath
		if err := s.store.Comic().Update(ctx, c, &meta.UpdateOption{Omit: []string{clause.Associations}}); err != nil {
			zaplog.L().With(zap.Uint("comic_id", c.ID), zap.String("path", c.Path), zap.Error(err)).Error("backfill comic library")
		}
	}
	return nil
}
