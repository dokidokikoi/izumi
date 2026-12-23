package service

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"izumi/db"
	"izumi/internal/handler"
	"izumi/model"
	"izumi/scraper/asmrone"
	"izumi/scraper/dlsite"
	"izumi/scraper/event"

	zaplog "github.com/dokidokikoi/go-common/log/zap"
	meta "github.com/dokidokikoi/go-common/meta/option"
	"github.com/dokidokikoi/go-common/tools"
	"github.com/lib/pq"
	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"
	"gorm.io/gorm"
)

type AsmrWhereNodeFunc func(ctx context.Context, param handler.AsmrListReq, node *meta.WhereNode, opt *meta.ListOption) (n *meta.WhereNode, o *meta.ListOption)

type IAsmr interface {
	Search(ctx context.Context, param handler.AsmrListReq, opt *meta.ListOption, cwfs ...AsmrWhereNodeFunc) (int64, []*handler.ASMRVo, error)
	Get(ctx context.Context, id uint) (*handler.ASMRVo, error)
	UpsertL(ctx context.Context, vo *handler.ASMRVo) error
	Load(ctx context.Context, path string) error
	LoadAll(ctx context.Context, path string) error
}

var _ IAsmr = (*asmr)(nil)

type asmr struct {
	store db.IStore
}

func (asrv *asmr) Search(ctx context.Context, param handler.AsmrListReq, opt *meta.ListOption, cwfs ...AsmrWhereNodeFunc) (int64, []*handler.ASMRVo, error) {
	head := &meta.WhereNode{}
	node := head
	if opt == nil {
		opt = meta.NewListOption(nil,
			meta.WithPage(param.Page),
			meta.WithPageSize(param.PageSize),
			meta.WithOrderBy(param.OrderBy),
		)
	}
	randomOrder := isRandomOrder(param.OrderBy) || isRandomOrder(opt.Order)
	if !randomOrder && opt.Order == "" && param.OrderBy != "" {
		opt.Order = param.OrderBy
	}
	opt.Select = []string{"distinct(asmr.id) id"}
	for _, f := range cwfs {
		node, opt = f(ctx, param, node, opt)
	}

	var (
		as    []*model.ASMR
		total int64
		err   error
	)
	if randomOrder {
		// PostgreSQL 不允许 SELECT DISTINCT 查询按不在选择列中的 random() 排序，
		// 因此先取出所有匹配的 ID，在内存中打乱后再按页截取。
		idOpt := *opt
		idOpt.Order = ""
		idOpt.Page = 0
		idOpt.PageSize = 0
		as, err = asrv.store.Asmr().ListComplex(ctx, &model.ASMR{}, node, &idOpt)
		if err != nil {
			return 0, nil, err
		}
		total = int64(len(as))
		rand.Shuffle(len(as), func(i, j int) {
			as[i], as[j] = as[j], as[i]
		})

		page := param.Page
		if page <= 0 {
			page = opt.Page
		}
		if page <= 0 {
			page = 1
		}
		pageSize := param.PageSize
		if pageSize <= 0 {
			pageSize = opt.PageSize
		}
		if pageSize > 0 {
			start := (page - 1) * pageSize
			if start >= len(as) {
				as = nil
			} else {
				end := start + pageSize
				if end > len(as) {
					end = len(as)
				}
				as = as[start:end]
			}
		}
	} else {
		as, err = asrv.store.Asmr().ListComplex(ctx, &model.ASMR{}, node, opt)
		if err != nil {
			return 0, nil, err
		}
	}

	StaffM := map[uint][]*model.ASMRStaff{}
	ids := []uint{}
	for _, a := range as {
		ids = append(ids, a.ID)
	}
	if len(ids) > 0 {
		tmpAs, err := asrv.store.Asmr().ListComplex(ctx, &model.ASMR{}, &meta.WhereNode{
			Conditions: []*meta.Condition{
				{
					Field:    "id",
					Operator: meta.IN,
					Value:    ids,
				},
			},
		}, &meta.ListOption{GetOption: meta.GetOption{Preload: []string{"Brand", "Tags", "Works", "Staff"}}})
		if err != nil {
			return 0, nil, err
		}
		// 保持顺序
		asmrM := map[uint]*model.ASMR{}
		for _, a := range tmpAs {
			asmrM[a.ID] = a
		}
		for i := range as {
			as[i] = asmrM[as[i].ID]
		}

		asmrStaff, err := asrv.store.AsmrStaff().ListComplex(ctx, &model.ASMRStaff{}, &meta.WhereNode{
			Conditions: []*meta.Condition{
				{
					Field:    "asmr_id",
					Operator: meta.IN,
					Value:    ids,
				},
			},
		}, &meta.ListOption{})
		if err != nil {
			return 0, nil, err
		}
		for _, as := range asmrStaff {
			StaffM[as.ASMRID] = append(StaffM[as.ASMRID], as)
		}
	}
	vos := []*handler.ASMRVo{}
	for _, a := range as {
		vos = append(vos, tools.Ptr(handler.ASMR2Vo(a, StaffM[a.ID])))
	}
	if !randomOrder {
		total, err = asrv.store.Asmr().CountComplex(ctx, &model.ASMR{}, node, &opt.GetOption)
		if err != nil {
			return 0, nil, err
		}
	}
	return total, vos, nil
}

func (asrv *asmr) Get(ctx context.Context, id uint) (*handler.ASMRVo, error) {
	asmr, err := asrv.store.Asmr().Get(ctx, &model.ASMR{ID: id}, &meta.GetOption{Preload: []string{"Brand", "Tags", "Works", "Staff"}})
	if err != nil {
		return nil, err
	}
	asmrStaff, err := asrv.store.AsmrStaff().List(ctx, &model.ASMRStaff{ASMRID: id}, &meta.ListOption{})
	if err != nil {
		return nil, err
	}
	return tools.Ptr(handler.ASMR2Vo(asmr, asmrStaff)), nil
}

func (asrv *asmr) UpsertL(ctx context.Context, vo *handler.ASMRVo) error {
	db := asrv.store

	asmr := handler.ASMRVo2Info(vo)

	if vo.Brand != nil {
		brands, err := db.Brand().List(ctx, &model.Brand{Name: vo.Brand.Name}, &meta.ListOption{GetOption: meta.GetOption{Select: []string{"ID"}}})
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if len(brands) == 0 {
			err = db.Brand().Create(ctx, vo.Brand, nil)
			if err != nil {
				return nil
			}
			asmr.BrandID = vo.Brand.ID
		} else {
			asmr.BrandID = brands[0].ID
		}
	}

	relIDs := []string{}
	for _, w := range vo.Works {
		relIDs = append(relIDs, w.RelIDs...)
	}
	works, err := db.AsmrWork().ListComplex(ctx, &model.ASMRWork{}, &meta.WhereNode{
		Conditions: []*meta.Condition{
			{
				Field:    "rel_ids",
				Operator: meta.PG_OVERLAP,
				Value:    pq.Array(relIDs),
			},
		},
	}, &meta.ListOption{GetOption: meta.GetOption{Select: []string{"ID", "ASMRID"}}})
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if len(works) > 0 {
		asmr.ID = works[0].ASMRID
	}

	if asmr.ID == 0 {
		CreateOption := &meta.CreateOption{}
		if asmr.BrandID == 0 {
			CreateOption.Omit = append(CreateOption.Omit, "BrandID")
		}
		err = db.Asmr().Create(ctx, &asmr, CreateOption)
		if err != nil {
			return err
		}
	} else {
		err = db.Asmr().Update(ctx, &asmr, nil)
		if err != nil {
			return err
		}
	}

	if len(vo.Tags) > 0 {
		asmrTags := []*model.ASMRTag{}
		tagSet := tools.NewSet[uint]()
		tagSrv := NewTag(db)
		for _, tag := range vo.Tags {
			err := tagSrv.CreateL(ctx, tag)
			if err != nil {
				return err
			}
			if !tagSet.Has(tag.ID) {
				tagSet.Add(tag.ID)
				asmrTags = append(asmrTags, &model.ASMRTag{
					ASMRID: asmr.ID,
					TagID:  tag.ID,
				})
			}
		}
		tx := db.Transaction().Begin()
		err := tx.AsmrTag().Delete(ctx, &model.ASMRTag{ASMRID: asmr.ID}, nil)
		if err != nil {
			tx.Transaction().Rollback()
			return err
		}
		err = tx.AsmrTag().Creates(ctx, asmrTags, nil)
		if err != nil {
			tx.Transaction().Rollback()
			return err
		}
		err = tx.Transaction().Commit()
		if err != nil {
			tx.Transaction().Rollback()
			return err
		}
	}

	if len(vo.Staff) > 0 {
		staffM := map[string]*handler.StaffVo{}
		var staffVos []*handler.StaffVo
		for _, staff := range vo.Staff {
			vo, ok := staffM[staff.Name]
			if ok {
				vo.Relation = append(vo.Relation, staff.Relation...)
			} else {
				staffM[staff.Name] = staff
				staffVos = append(staffVos, staff)
			}
		}
		vo.Staff = staffVos
		asmrStaff := []*model.ASMRStaff{}
		for _, staff := range vo.Staff {
			staff.ID = 0
			staffs, err := db.Person().List(ctx, &model.Person{Name: staff.Name}, &meta.ListOption{GetOption: meta.GetOption{Select: []string{"ID"}}})
			if err != nil {
				return nil
			}
			if len(staffs) > 0 {
				staff.ID = staffs[0].ID
			}
			s := tools.Ptr(handler.Vo2Person(*staff))
			if staff.ID != 0 {
				err := db.Person().Update(ctx, s, nil)
				if err != nil {
					return err
				}
			} else {
				err := db.Person().Create(ctx, s, nil)
				if err != nil {
					return err
				}
			}
			pRelationM := tools.NewSet(staff.Relation...)
			if pRelationM.Contains(model.PRelationUnknown) && pRelationM.Size() > 1 {
				pRelationM.Remove(model.PRelationUnknown)
			}
			staff.Relation = pRelationM.Slice()

			asmrStaff = append(asmrStaff, &model.ASMRStaff{
				PersonID:  s.ID,
				ASMRID:    asmr.ID,
				Relations: staff.Relation,
			})
		}
		tx := db.Transaction().Begin()
		err := tx.AsmrStaff().Delete(ctx, &model.ASMRStaff{ASMRID: asmr.ID}, nil)
		if err != nil {
			tx.Transaction().Rollback()
			return err
		}
		err = tx.AsmrStaff().Creates(ctx, asmrStaff, nil)
		if err != nil {
			tx.Transaction().Rollback()
			return err
		}
		err = tx.Transaction().Commit()
		if err != nil {
			tx.Transaction().Rollback()
			return err
		}
	}

	err = asrv.saveWorks(ctx, db, asmr.ID, vo.Works)
	if err != nil {
		return err
	}

	return nil
}

func (asrv *asmr) Load(ctx context.Context, path string) error {
	asmr, err := asrv.load(ctx, path)
	if err != nil {
		return fmt.Errorf("asrv.load(): %w", err)
	}

	return asrv.UpsertL(ctx, asmr)
}

func (asrv *asmr) LoadAll(ctx context.Context, path string) error {
	files, err := os.ReadDir(path)
	if err != nil {
		return err
	}

	var group errgroup.Group
	group.SetLimit(5)
	for _, file := range files {
		if !file.IsDir() {
			continue
		}

		group.Go(func() error {
			err := asrv.Load(ctx, filepath.Join(path, file.Name()))
			if err != nil {
				zaplog.From(ctx).With(zap.Error(err), zap.String("path", filepath.Join(path, file.Name()))).Error("asrv.Load()")
			}
			return nil
		})
	}

	group.Wait()

	return nil
}

func (asrv *asmr) saveWorks(ctx context.Context, db db.IStore, asmrID uint, works []*model.ASMRWork) error {
	dbWorks, err := db.AsmrWork().List(ctx, &model.ASMRWork{ASMRID: asmrID}, meta.NewListOption(nil))
	if err != nil {
		return err
	}
	workM := map[string]*model.ASMRWork{}
	for _, w := range dbWorks {
		for _, relID := range w.RelIDs {
			workM[relID] = w
		}
	}
	for _, w := range works {
		w.ASMRID = asmrID
		for _, relID := range w.RelIDs {
			dbW, ok := workM[relID]
			if ok {
				w.ID = dbW.ID
				if w.Path == "" {
					w.Path = dbW.Path
				}
			}
		}

		if w.Path != "" {
			w.WorkTree, err = asrv.genWorkTree(w.Path)
			if err != nil {
				zaplog.From(ctx).With(zap.Error(err), zap.Strings("work no", w.RelIDs)).Error("asrv.genWorkTree")
			}
		}

		err = db.AsmrWork().Save(ctx, w, nil)
		if err != nil {
			return err
		}
	}
	return nil
}

func (asrv *asmr) genWorkTree(path string) ([]model.FileEntity, error) {
	workTree := []model.FileEntity{}
	files, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		isDir := file.IsDir()
		ty := asrv.fileType(file.Name())
		if isDir {
			ty = "folder"
		}
		entity := model.FileEntity{
			Name: file.Name(),
			Type: ty,
		}
		if isDir {
			entity.Children, err = asrv.genWorkTree(filepath.Join(path, file.Name()))
			if err != nil {
				return nil, err
			}
		}
		workTree = append(workTree, entity)
	}

	return workTree, err
}

func (asrv *asmr) load(_ context.Context, path string) (*handler.ASMRVo, error) {
	arr := strings.Split(path, "/")
	ids := strings.Split(strings.TrimSpace(arr[len(arr)-1]), " ")
	if ids[0] == "" {
		return nil, errors.New("id not valid")
	}
	id := ids[0]
	if len(ids) > 1 {
		id = ids[1]
	}

	group := errgroup.Group{}

	var mainAsmr *handler.ASMRVo
	group.Go(func() error {
		dlsiteScraper, ok := event.AsmrScraperMap[dlsite.Name]
		if !ok {
			return nil
		}
		var err error
		mainAsmr, err = dlsiteScraper.GetASMRItem(id)
		if err != nil {
			zaplog.L().With(zap.Error(err), zap.String("path", path)).Error("dlsiteScreaper.GetASMRItem()")
			return nil
		}
		return nil
	})

	var subAsmr *handler.ASMRVo
	group.Go(func() error {
		asmrOneScraper, ok := event.AsmrScraperMap[asmrone.Name]
		if !ok {
			return nil
		}
		var err error
		subAsmr, err = asmrOneScraper.GetASMRItem(id)
		if err != nil {
			zaplog.L().With(zap.Error(err), zap.String("path", path)).Error("asmrOneScreaper.GetASMRItem()")
			return nil
		}
		return nil
	})

	err := group.Wait()
	if err != nil {
		return nil, err
	}

	if mainAsmr == nil && subAsmr == nil {
		return nil, fmt.Errorf("all scraper failed, path: %s", path)
	}
	if mainAsmr == nil {
		mainAsmr = subAsmr
		subAsmr = nil
	}

	if subAsmr != nil {
		mainAsmr.Tags = subAsmr.Tags
		mainAsmr.Duration = subAsmr.Duration
		workM := map[string]int{}
		for i, w := range mainAsmr.Works {
			for _, relID := range w.RelIDs {
				workM[relID] = i
			}
		}
		for _, w := range subAsmr.Works {
			idx := -1
			for _, relID := range w.RelIDs {
				tmpIdx, ok := workM[relID]
				if ok {
					idx = tmpIdx
					break
				}
			}
			if idx > -1 {
				mainAsmr.Works[idx].RelIDs = w.RelIDs
				mainAsmr.Works[idx].Links = append(mainAsmr.Works[idx].Links, w.Links...)
			}
		}
	}

	for _, w := range mainAsmr.Works {
		if slices.Contains(w.RelIDs, id) {
			w.RelIDs = tools.NewSet(append(w.RelIDs, ids...)...).Slice()
			w.Path = path
		}
	}

	return mainAsmr, nil
}

func (asrv *asmr) fileType(name string) string {
	switch filepath.Ext(name) {
	case ".jpg", ".png", ".webp":
		return "image"
	case ".wav", ".mp3":
		return "aduio"
	case ".mp4", ".mkv", ".ts", ".avi":
		return "video"
	case ".vtt", ".srt", ".ass", ".lrc":
		return "subtitle"
	}

	return ""
}

func NewAsmr(store db.IStore) *asmr {
	return &asmr{store: store}
}
