package asmr

import (
	"context"
	"os"
	"path/filepath"

	"izumi/db"
	"izumi/internal/handler"
	systemtask "izumi/internal/system_task"
	"izumi/model"

	"github.com/dokidokikoi/go-common/middleware"
)

func (h Handler) LoadOne(ctx context.Context, input *handler.AsmrLoadReq, op *middleware.PreHandleOptions) (any, error) {
	return nil, h.srv.Asmr().Load(ctx, input.Path)
}

func (h Handler) LoadAll(ctx context.Context, req *struct{}, op *middleware.PreHandleOptions) (any, error) {
	p, err := db.GetStore().Policy().Get(ctx, &model.Policy{Key: model.SystemPolicy{}.Key()}, nil)
	if err != nil {
		return nil, err
	}
	sp, err := model.Parse[model.SystemPolicy](p.Policy)
	if err != nil {
		return nil, err
	}

	var paths []string
	for _, l := range sp.AsmrLibrary {
		files, err := os.ReadDir(l)
		if err != nil {
			return nil, err
		}
		for _, file := range files {
			if file.IsDir() {
				paths = append(paths, filepath.Join(l, file.Name()))
			}
		}
	}

	t := &model.SystemTask{
		Param: model.SystemTaskParam{Amount: len(paths)},
		Type:  model.SystemTaskTypeLoad,
		State: model.SystemTaskStateRunning,
	}
	err = db.GetStore().SystemTask().Create(ctx, t, nil)
	if err != nil {
		return nil, err
	}
	systemtask.LoadAsmrTask(paths, t)

	return nil, nil
}
