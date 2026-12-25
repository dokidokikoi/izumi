package service

import (
	"context"
	"crypto/md5"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"izumi/config"
	"izumi/db"
	"izumi/internal/handler"
	"izumi/model"

	meta "github.com/dokidokikoi/go-common/meta/option"
	"gorm.io/gorm"
)

const bookFinishedThreshold = 99.5

type IBook interface {
	Search(ctx context.Context, param handler.BookListReq, opt *meta.ListOption) (int64, []handler.BookVo, error)
	GetVO(ctx context.Context, id uint) (*handler.BookVo, error)
	UpdateMetadata(ctx context.Context, id uint, req handler.BookUpdateReq) (*handler.BookVo, error)
	Delete(ctx context.Context, id uint) error
	UpdateProgress(ctx context.Context, id uint, req handler.BookProgressReq) (*handler.BookVo, error)
	FilePath(ctx context.Context, id uint) (path string, name string, format string, err error)
	CoverPath(ctx context.Context, id uint) (string, error)
	Libraries(ctx context.Context) ([]handler.BookLibraryVo, error)

	CollectBooks(roots []string) ([]BookFile, error)
	CollectBooksFromPath(path string, libraryRoots []string) ([]BookFile, error)
	Scan(ctx context.Context, files []BookFile, progress func(done, total int)) (BookScanResult, error)

	EnsureDefaultQueue(ctx context.Context) (*model.BookQueue, error)
	ListQueues(ctx context.Context) ([]handler.BookQueueVo, error)
	CreateQueue(ctx context.Context, req handler.BookQueueReq) (*handler.BookQueueVo, error)
	UpdateQueue(ctx context.Context, id uint, req handler.BookQueueUpdateReq) (*handler.BookQueueVo, error)
	DeleteQueue(ctx context.Context, id uint) error
	QueueDetail(ctx context.Context, id uint) (*handler.BookQueueDetailVo, error)
	AddQueueBooks(ctx context.Context, queueID uint, bookIDs []uint) (*handler.BookQueueDetailVo, error)
	RemoveQueueBook(ctx context.Context, queueID, bookID uint) error
	ReorderQueue(ctx context.Context, queueID uint, bookIDs []uint) (*handler.BookQueueDetailVo, error)
}

var _ IBook = (*bookSrv)(nil)

type bookSrv struct {
	store db.IStore
}

func NewBook(store db.IStore) *bookSrv {
	return &bookSrv{store: store}
}

func bookPathHash(path string) string {
	return fmt.Sprintf("%x", md5.Sum([]byte(path)))
}

func (s *bookSrv) GetVO(ctx context.Context, id uint) (*handler.BookVo, error) {
	b, err := s.store.Book().Get(ctx, &model.Book{ID: id}, nil)
	if err != nil {
		return nil, err
	}
	vo := handler.Book2Vo(*b)
	return &vo, nil
}

func normalizeBookOrder(order string, joinedQueue bool) string {
	order = strings.TrimSpace(order)
	if order == "" || strings.EqualFold(order, "random") {
		if strings.EqualFold(order, "random") {
			return "random()"
		}
		if joinedQueue {
			return "book_queue_items.sort asc, book_queue_items.id asc"
		}
		return "id desc"
	}
	parts := strings.Fields(strings.ToLower(order))
	if len(parts) != 2 {
		return "id desc"
	}
	field, dir := parts[0], parts[1]
	if dir != "asc" && dir != "desc" {
		dir = "desc"
	}
	allowed := map[string]bool{
		"id": true, "title": true, "author": true, "format": true, "size": true,
		"progress": true, "created_at": true, "updated_at": true, "last_read_at": true,
	}
	if !allowed[field] {
		field = "id"
	}
	if joinedQueue && (field == "id" || field == "created_at") {
		field = "books." + field
	}
	return field + " " + dir
}

func (s *bookSrv) Search(ctx context.Context, param handler.BookListReq, opt *meta.ListOption) (int64, []handler.BookVo, error) {
	head := &meta.WhereNode{}
	node := head
	if opt == nil {
		opt = meta.NewListOption(nil,
			meta.WithPage(param.Page),
			meta.WithPageSize(param.PageSize),
			meta.WithOrderBy(param.OrderBy),
		)
	}
	joinedQueue := param.QueueID > 0
	if opt.Order != "" {
		opt.Order = normalizeBookOrder(opt.Order, joinedQueue)
	} else if param.OrderBy != "" {
		opt.Order = normalizeBookOrder(param.OrderBy, joinedQueue)
	} else {
		opt.Order = "id desc"
	}

	if param.QueueID > 0 {
		items, err := s.store.BookQueueItem().List(ctx, &model.BookQueueItem{QueueID: param.QueueID}, &meta.ListOption{Order: "sort asc, id asc"})
		if err != nil {
			return 0, nil, err
		}
		bookIDs := make([]uint, 0, len(items))
		for _, it := range items {
			bookIDs = append(bookIDs, it.BookID)
		}
		if len(bookIDs) == 0 {
			return 0, []handler.BookVo{}, nil
		}
		node.Next = &meta.WhereNode{Conditions: []*meta.Condition{{
			Field: "id", Operator: meta.IN, Value: bookIDs,
		}}}
		node = node.Next
	}

	if keyword := strings.TrimSpace(param.Keyword); keyword != "" {
		like := "%" + keyword + "%"
		conds := []*meta.Condition{
			{Field: "books.title", Operator: meta.LIKE, Value: like},
			{Field: "books.author", Operator: meta.LIKE, Value: like},
			{Field: "books.file_name", Operator: meta.LIKE, Value: like},
		}
		if param.FullText {
			conds = append(conds, &meta.Condition{Field: "books.description", Operator: meta.LIKE, Value: like})
		}
		node.Next = &meta.WhereNode{Conditions: conds}
		node = node.Next
	}
	if format := strings.TrimSpace(param.Format); format != "" {
		node.Next = &meta.WhereNode{Conditions: []*meta.Condition{{
			Field: "books.format", Operator: meta.EQUAL, Value: strings.ToLower(format),
		}}}
		node = node.Next
	}
	if library := strings.TrimSpace(param.Library); library != "" {
		if abs, err := filepath.Abs(filepath.Clean(library)); err == nil {
			library = abs
		}
		node.Next = &meta.WhereNode{Conditions: []*meta.Condition{{
			Field: "books.library_path", Operator: meta.EQUAL, Value: library,
		}}}
		node = node.Next
	}
	switch strings.ToLower(strings.TrimSpace(param.ReadingState)) {
	case "unread":
		node.Next = &meta.WhereNode{Conditions: []*meta.Condition{{
			Field: "books.progress", Operator: meta.LTE, Value: 0,
		}}}
		node = node.Next
	case "reading":
		node.Next = &meta.WhereNode{Conditions: []*meta.Condition{{
			Field: "books.progress", Operator: meta.GT, Value: 0,
		}}}
		node = node.Next
		node.Next = &meta.WhereNode{Conditions: []*meta.Condition{{
			Field: "books.progress", Operator: meta.LT, Value: bookFinishedThreshold,
		}}}
		node = node.Next
	case "finished":
		node.Next = &meta.WhereNode{Conditions: []*meta.Condition{{
			Field: "books.progress", Operator: meta.GTE, Value: bookFinishedThreshold,
		}}}
		node = node.Next
	}

	list, err := s.store.Book().ListComplex(ctx, &model.Book{}, head.Next, opt)
	if err != nil {
		return 0, nil, err
	}
	total, err := s.store.Book().CountComplex(ctx, &model.Book{}, head.Next, &opt.GetOption)
	if err != nil {
		return 0, nil, err
	}
	vos := make([]handler.BookVo, 0, len(list))
	for _, b := range list {
		vos = append(vos, handler.Book2Vo(*b))
	}
	return total, vos, nil
}

func (s *bookSrv) UpdateMetadata(ctx context.Context, id uint, req handler.BookUpdateReq) (*handler.BookVo, error) {
	b, err := s.store.Book().Get(ctx, &model.Book{ID: id}, nil)
	if err != nil {
		return nil, err
	}
	if req.Title != nil {
		b.Title = strings.TrimSpace(*req.Title)
	}
	if req.Author != nil {
		b.Author = strings.TrimSpace(*req.Author)
	}
	if req.Alias != nil {
		b.Alias = normalizeBookAliases(*req.Alias, b.Title)
	}
	if req.Publisher != nil {
		b.Publisher = strings.TrimSpace(*req.Publisher)
	}
	if req.Language != nil {
		b.Language = strings.TrimSpace(*req.Language)
	}
	if req.ISBN != nil {
		b.ISBN = strings.TrimSpace(*req.ISBN)
	}
	if req.Description != nil {
		b.Description = strings.TrimSpace(*req.Description)
	}
	if err := s.store.Book().Save(ctx, b, nil); err != nil {
		return nil, err
	}
	vo := handler.Book2Vo(*b)
	return &vo, nil
}

func normalizeBookAliases(aliases []string, title string) []string {
	seen := make(map[string]struct{}, len(aliases)+1)
	if strings.TrimSpace(title) != "" {
		seen[strings.ToLower(strings.TrimSpace(title))] = struct{}{}
	}
	out := make([]string, 0, len(aliases))
	for _, a := range aliases {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		key := strings.ToLower(a)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, a)
	}
	return out
}

func (s *bookSrv) Delete(ctx context.Context, id uint) error {
	if _, err := s.store.Book().Get(ctx, &model.Book{ID: id}, nil); err != nil {
		return err
	}
	tx := s.store.Transaction().Begin()
	if err := tx.BookQueueItem().Delete(ctx, &model.BookQueueItem{BookID: id}, nil); err != nil {
		_ = tx.Transaction().Rollback()
		return err
	}
	if err := tx.Book().Delete(ctx, &model.Book{ID: id}, nil); err != nil {
		_ = tx.Transaction().Rollback()
		return err
	}
	return tx.Transaction().Commit()
}

func (s *bookSrv) UpdateProgress(ctx context.Context, id uint, req handler.BookProgressReq) (*handler.BookVo, error) {
	b, err := s.store.Book().Get(ctx, &model.Book{ID: id}, nil)
	if err != nil {
		return nil, err
	}
	if req.Progress != nil {
		p := *req.Progress
		if math.IsNaN(p) {
			p = 0
		}
		p = math.Max(0, math.Min(100, p))
		b.Progress = p
	}
	if req.Location != nil {
		b.Location = strings.TrimSpace(*req.Location)
	}
	now := time.Now()
	b.LastReadAt = &now
	if err := s.store.Book().Save(ctx, b, nil); err != nil {
		return nil, err
	}
	vo := handler.Book2Vo(*b)
	return &vo, nil
}

func (s *bookSrv) FilePath(ctx context.Context, id uint) (string, string, string, error) {
	b, err := s.store.Book().Get(ctx, &model.Book{ID: id}, nil)
	if err != nil {
		return "", "", "", err
	}
	path := filepath.Clean(b.Path)
	stat, err := os.Stat(path)
	if err != nil {
		return "", "", "", err
	}
	if stat.IsDir() {
		return "", "", "", os.ErrNotExist
	}
	return path, filepath.Base(path), b.Format, nil
}

func (s *bookSrv) CoverPath(ctx context.Context, id uint) (string, error) {
	b, err := s.store.Book().Get(ctx, &model.Book{ID: id}, nil)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(b.Cover) == "" {
		return "", os.ErrNotExist
	}
	path := filepath.Join(config.DataDir, filepath.Base(b.Cover))
	stat, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if stat.IsDir() {
		return "", os.ErrNotExist
	}
	return path, nil
}

func (s *bookSrv) bookLibraryRoots(ctx context.Context) ([]string, error) {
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
	return normalizeBookRoots(sp.BookLibrary), nil
}

func normalizeBookRoots(paths []string) []string {
	seen := make(map[string]struct{}, len(paths))
	roots := make([]string, 0, len(paths))
	for _, raw := range paths {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		abs, err := filepath.Abs(filepath.Clean(raw))
		if err != nil {
			continue
		}
		if _, ok := seen[abs]; ok {
			continue
		}
		seen[abs] = struct{}{}
		roots = append(roots, abs)
	}
	return roots
}

func (s *bookSrv) Libraries(ctx context.Context) ([]handler.BookLibraryVo, error) {
	roots, err := s.bookLibraryRoots(ctx)
	if err != nil {
		return nil, err
	}
	type acc struct {
		count int64
		ids   []uint
	}
	byPath := make(map[string]*acc, len(roots))
	for _, root := range roots {
		byPath[root] = &acc{}
	}
	books, err := s.store.Book().List(ctx, &model.Book{}, &meta.ListOption{Order: "id desc"})
	if err != nil {
		return nil, err
	}
	extra := make([]string, 0)
	for _, b := range books {
		libPath := strings.TrimSpace(b.LibraryPath)
		if libPath == "" {
			libPath = filepath.Dir(b.Path)
		}
		entry, ok := byPath[libPath]
		if !ok {
			entry = &acc{}
			byPath[libPath] = entry
			extra = append(extra, libPath)
		}
		entry.count++
		if b.Cover != "" && len(entry.ids) < 4 {
			entry.ids = append(entry.ids, b.ID)
		}
	}
	order := append(append([]string{}, roots...), extra...)
	sort.SliceStable(extra, func(i, j int) bool { return extra[i] < extra[j] })
	list := make([]handler.BookLibraryVo, 0, len(byPath))
	seen := map[string]bool{}
	for _, p := range order {
		if seen[p] {
			continue
		}
		seen[p] = true
		entry := byPath[p]
		ids := entry.ids
		if ids == nil {
			ids = []uint{}
		}
		list = append(list, handler.BookLibraryVo{
			Path:      p,
			Name:      filepath.Base(p),
			BookCount: entry.count,
			CoverIDs:  ids,
		})
	}
	return list, nil
}

// --- 阅读队列 ---

var bookQueueMu sync.Mutex

const defaultBookQueueName = "待阅读"

func (s *bookSrv) EnsureDefaultQueue(ctx context.Context) (*model.BookQueue, error) {
	bookQueueMu.Lock()
	defer bookQueueMu.Unlock()
	return s.ensureDefaultQueue(ctx)
}

func (s *bookSrv) ensureDefaultQueue(ctx context.Context) (*model.BookQueue, error) {
	queues, err := s.store.BookQueue().List(ctx, &model.BookQueue{IsDefault: true}, &meta.ListOption{Order: "sort asc, id asc"})
	if err == nil && len(queues) > 0 {
		return queues[0], nil
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	q := &model.BookQueue{
		Name:        defaultBookQueueName,
		Description: "默认阅读队列",
		IsDefault:   true,
		Sort:        0,
	}
	if err := s.store.BookQueue().Create(ctx, q, nil); err != nil {
		return nil, err
	}
	return q, nil
}

func (s *bookSrv) queueVO(ctx context.Context, q *model.BookQueue) (handler.BookQueueVo, error) {
	count, err := s.store.BookQueueItem().Count(ctx, &model.BookQueueItem{QueueID: q.ID}, nil)
	if err != nil {
		return handler.BookQueueVo{}, err
	}
	return handler.BookQueueVo{
		ID:          q.ID,
		Name:        q.Name,
		Description: q.Description,
		IsDefault:   q.IsDefault,
		Sort:        q.Sort,
		ItemCount:   count,
		CreatedAt:   q.CreatedAt,
		UpdatedAt:   q.UpdatedAt,
	}, nil
}

func (s *bookSrv) ListQueues(ctx context.Context) ([]handler.BookQueueVo, error) {
	if _, err := s.EnsureDefaultQueue(ctx); err != nil {
		return nil, err
	}
	queues, err := s.store.BookQueue().List(ctx, &model.BookQueue{}, &meta.ListOption{Order: "sort asc, id asc"})
	if err != nil {
		return nil, err
	}
	out := make([]handler.BookQueueVo, 0, len(queues))
	for _, q := range queues {
		vo, err := s.queueVO(ctx, q)
		if err != nil {
			return nil, err
		}
		out = append(out, vo)
	}
	return out, nil
}

func (s *bookSrv) CreateQueue(ctx context.Context, req handler.BookQueueReq) (*handler.BookQueueVo, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, errors.New("队列名称不能为空")
	}
	if _, err := s.EnsureDefaultQueue(ctx); err != nil {
		return nil, err
	}
	all, err := s.store.BookQueue().List(ctx, &model.BookQueue{}, &meta.ListOption{Order: "sort desc, id desc"})
	if err != nil {
		return nil, err
	}
	maxSort := 0
	for _, q := range all {
		if strings.EqualFold(strings.TrimSpace(q.Name), name) {
			return nil, fmt.Errorf("队列「%s」已存在", name)
		}
		if q.Sort > maxSort {
			maxSort = q.Sort
		}
	}
	q := &model.BookQueue{
		Name:        name,
		Description: strings.TrimSpace(req.Description),
		IsDefault:   false,
		Sort:        maxSort + 1,
	}
	if err := s.store.BookQueue().Create(ctx, q, nil); err != nil {
		return nil, err
	}
	vo, err := s.queueVO(ctx, q)
	if err != nil {
		return nil, err
	}
	return &vo, nil
}

func (s *bookSrv) UpdateQueue(ctx context.Context, id uint, req handler.BookQueueUpdateReq) (*handler.BookQueueVo, error) {
	q, err := s.store.BookQueue().Get(ctx, &model.BookQueue{ID: id}, nil)
	if err != nil {
		return nil, err
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return nil, errors.New("队列名称不能为空")
		}
		all, err := s.store.BookQueue().List(ctx, &model.BookQueue{}, nil)
		if err != nil {
			return nil, err
		}
		for _, other := range all {
			if other.ID != q.ID && strings.EqualFold(strings.TrimSpace(other.Name), name) {
				return nil, fmt.Errorf("队列「%s」已存在", name)
			}
		}
		q.Name = name
	}
	if req.Description != nil {
		q.Description = strings.TrimSpace(*req.Description)
	}
	if err := s.store.BookQueue().Save(ctx, q, nil); err != nil {
		return nil, err
	}
	vo, err := s.queueVO(ctx, q)
	if err != nil {
		return nil, err
	}
	return &vo, nil
}

func (s *bookSrv) DeleteQueue(ctx context.Context, id uint) error {
	q, err := s.store.BookQueue().Get(ctx, &model.BookQueue{ID: id}, nil)
	if err != nil {
		return err
	}
	if q.IsDefault {
		return errors.New("默认队列不能删除")
	}
	tx := s.store.Transaction().Begin()
	if err := tx.BookQueueItem().Delete(ctx, &model.BookQueueItem{QueueID: id}, nil); err != nil {
		_ = tx.Transaction().Rollback()
		return err
	}
	if err := tx.BookQueue().Delete(ctx, &model.BookQueue{ID: id}, nil); err != nil {
		_ = tx.Transaction().Rollback()
		return err
	}
	return tx.Transaction().Commit()
}

func (s *bookSrv) QueueDetail(ctx context.Context, id uint) (*handler.BookQueueDetailVo, error) {
	q, err := s.store.BookQueue().Get(ctx, &model.BookQueue{ID: id}, nil)
	if err != nil {
		return nil, err
	}
	items, err := s.store.BookQueueItem().List(ctx, &model.BookQueueItem{QueueID: id}, &meta.ListOption{Order: "sort asc, id asc"})
	if err != nil {
		return nil, err
	}
	bookIDs := make([]uint, 0, len(items))
	for _, it := range items {
		bookIDs = append(bookIDs, it.BookID)
	}
	bookMap := make(map[uint]*model.Book, len(bookIDs))
	if len(bookIDs) > 0 {
		books, err := s.store.Book().ListComplex(ctx, &model.Book{}, &meta.WhereNode{Conditions: []*meta.Condition{{
			Field: "id", Operator: meta.IN, Value: bookIDs,
		}}}, nil)
		if err != nil {
			return nil, err
		}
		for _, b := range books {
			bookMap[b.ID] = b
		}
	}
	itemVOs := make([]handler.BookQueueItemVo, 0, len(items))
	for _, it := range items {
		b, ok := bookMap[it.BookID]
		if !ok {
			continue
		}
		itemVOs = append(itemVOs, handler.BookQueueItemVo{
			ID:        it.ID,
			QueueID:   it.QueueID,
			BookID:    it.BookID,
			Sort:      it.Sort,
			Book:      handler.Book2Vo(*b),
			CreatedAt: it.CreatedAt,
		})
	}
	qvo, err := s.queueVO(ctx, q)
	if err != nil {
		return nil, err
	}
	qvo.ItemCount = int64(len(itemVOs))
	return &handler.BookQueueDetailVo{Queue: qvo, Items: itemVOs}, nil
}

func (s *bookSrv) nextQueueSort(ctx context.Context, queueID uint) (int, error) {
	items, err := s.store.BookQueueItem().List(ctx, &model.BookQueueItem{QueueID: queueID}, &meta.ListOption{Order: "sort desc, id desc"})
	if err != nil {
		return 0, err
	}
	if len(items) == 0 {
		return 0, nil
	}
	return items[0].Sort + 1, nil
}

func (s *bookSrv) AddQueueBooks(ctx context.Context, queueID uint, bookIDs []uint) (*handler.BookQueueDetailVo, error) {
	if _, err := s.store.BookQueue().Get(ctx, &model.BookQueue{ID: queueID}, nil); err != nil {
		return nil, err
	}
	seen := map[uint]struct{}{}
	nextSort, err := s.nextQueueSort(ctx, queueID)
	if err != nil {
		return nil, err
	}
	for _, bookID := range bookIDs {
		if bookID == 0 {
			continue
		}
		if _, ok := seen[bookID]; ok {
			continue
		}
		seen[bookID] = struct{}{}
		if _, err := s.store.Book().Get(ctx, &model.Book{ID: bookID}, nil); err != nil {
			return nil, err
		}
		if _, err := s.store.BookQueueItem().Get(ctx, &model.BookQueueItem{QueueID: queueID, BookID: bookID}, nil); err == nil {
			continue
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		item := &model.BookQueueItem{QueueID: queueID, BookID: bookID, Sort: nextSort}
		nextSort++
		if err := s.store.BookQueueItem().Create(ctx, item, nil); err != nil {
			return nil, err
		}
	}
	return s.QueueDetail(ctx, queueID)
}

func (s *bookSrv) RemoveQueueBook(ctx context.Context, queueID, bookID uint) error {
	if _, err := s.store.BookQueue().Get(ctx, &model.BookQueue{ID: queueID}, nil); err != nil {
		return err
	}
	return s.store.BookQueueItem().Delete(ctx, &model.BookQueueItem{QueueID: queueID, BookID: bookID}, nil)
}

func (s *bookSrv) ReorderQueue(ctx context.Context, queueID uint, bookIDs []uint) (*handler.BookQueueDetailVo, error) {
	if _, err := s.store.BookQueue().Get(ctx, &model.BookQueue{ID: queueID}, nil); err != nil {
		return nil, err
	}
	items, err := s.store.BookQueueItem().List(ctx, &model.BookQueueItem{QueueID: queueID}, &meta.ListOption{Order: "sort asc, id asc"})
	if err != nil {
		return nil, err
	}
	position := make(map[uint]int, len(bookIDs))
	for i, id := range bookIDs {
		if _, ok := position[id]; !ok {
			position[id] = i
		}
	}
	orderKey := func(it *model.BookQueueItem) (int, int) {
		if p, ok := position[it.BookID]; ok {
			return p, 0
		}
		return len(bookIDs), it.Sort
	}
	sort.SliceStable(items, func(i, j int) bool {
		pi, si := orderKey(items[i])
		pj, sj := orderKey(items[j])
		if pi != pj {
			return pi < pj
		}
		return si < sj
	})
	for i, it := range items {
		if it.Sort == i {
			continue
		}
		it.Sort = i
		if err := s.store.BookQueueItem().Update(ctx, &model.BookQueueItem{ID: it.ID, Sort: it.Sort}, &meta.UpdateOption{Select: []string{"sort"}}); err != nil {
			return nil, err
		}
	}
	return s.QueueDetail(ctx, queueID)
}
