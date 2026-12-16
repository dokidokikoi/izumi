package comic

import (
	"context"
	"path/filepath"
	"strings"

	"izumi/db"
	systemtask "izumi/internal/system_task"
	"izumi/model"

	"github.com/dokidokikoi/go-common/middleware"
)

type LoadOneReq struct {
	Path string `json:"path" binding:"required"`
}

func (h Handler) LoadAll(ctx context.Context, _ *struct{}, op *middleware.PreHandleOptions) (any, error) {
	p, err := db.GetStore().Policy().Get(ctx, &model.Policy{Key: model.SystemPolicy{}.Key()}, nil)
	if err != nil {
		return nil, err
	}
	sp, err := model.Parse[model.SystemPolicy](p.Policy)
	if err != nil {
		return nil, err
	}
	archives, err := h.srv.Comic().CollectArchives(sp.MangaLibrary)
	if err != nil {
		op.SetMsg(err.Error())
	}
	t := &model.SystemTask{
		Type:  model.SystemTaskTypeComicLoad,
		State: model.SystemTaskStateRunning,
		Param: model.SystemTaskParam{Amount: len(archives)},
	}
	if err := db.GetStore().SystemTask().Create(ctx, t, nil); err != nil {
		return nil, err
	}
	systemtask.ComicLoadTask(archives, t)
	return map[string]any{"task_id": t.ID, "total": len(archives)}, nil
}

func (h Handler) LoadOne(ctx context.Context, req *LoadOneReq, op *middleware.PreHandleOptions) (any, error) {
	path := strings.TrimSpace(req.Path)
	if path == "" {
		return nil, nil
	}
	abs, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return nil, err
	}
	var libraryRoots []string
	if p, perr := db.GetStore().Policy().Get(ctx, &model.Policy{Key: model.SystemPolicy{}.Key()}, nil); perr == nil {
		if sp, perr := model.Parse[model.SystemPolicy](p.Policy); perr == nil {
			libraryRoots = sp.MangaLibrary
		}
	}
	archives, err := h.srv.Comic().CollectArchivesFromPath(abs, libraryRoots)
	if err != nil {
		op.SetMsg(err.Error())
	}
	t := &model.SystemTask{
		Type:  model.SystemTaskTypeComicLoad,
		State: model.SystemTaskStateRunning,
		Param: model.SystemTaskParam{Amount: len(archives), Path: abs},
	}
	if err := db.GetStore().SystemTask().Create(ctx, t, nil); err != nil {
		return nil, err
	}
	systemtask.ComicLoadTask(archives, t)
	return map[string]any{"task_id": t.ID, "total": len(archives)}, nil
}
