package systemtask

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"time"

	"izumi/constant"
	"izumi/db"
	"izumi/internal/service"
	"izumi/model"
	"izumi/utils"

	zaplog "github.com/dokidokikoi/go-common/log/zap"
	meta "github.com/dokidokikoi/go-common/meta/option"
	"github.com/dokidokikoi/go-common/notice"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// StartBookLoad 恢复最近一次运行中的书籍扫描任务。
func StartBookLoad() {
	ts, err := db.GetStore().SystemTask().List(context.Background(), &model.SystemTask{
		Type:  model.SystemTaskTypeBookLoad,
		State: model.SystemTaskStateRunning,
	}, &meta.ListOption{Order: "id desc"})
	if err != nil {
		zaplog.L().Error("system book load task error", zap.Error(err))
		return
	}
	if len(ts) == 0 {
		return
	}
	err = db.GetStore().SystemTask().UpdateByWhere(
		context.Background(),
		&meta.WhereNode{
			Conditions: []*meta.Condition{{Field: "id", Operator: meta.NOTEQUAL, Value: ts[0].ID}},
			Next: &meta.WhereNode{
				Conditions: []*meta.Condition{{Field: "state", Operator: meta.EQUAL, Value: model.SystemTaskStateRunning}},
				Next: &meta.WhereNode{
					Conditions: []*meta.Condition{{Field: "type", Operator: meta.EQUAL, Value: model.SystemTaskTypeBookLoad}},
				},
			},
		},
		&model.SystemTask{State: model.SystemTaskStateCanceled},
		nil,
	)
	if err != nil {
		zaplog.L().Error("system book task update error", zap.Error(err))
		return
	}
	p, err := db.GetStore().Policy().Get(context.Background(), &model.Policy{Key: model.SystemPolicy{}.Key()}, nil)
	if err != nil {
		zaplog.L().Error("get system policy error", zap.Error(err))
		return
	}
	sp, err := model.Parse[model.SystemPolicy](p.Policy)
	if err != nil {
		zaplog.L().Error("parse system policy error", zap.Error(err))
		return
	}
	srv := service.NewBook(db.GetStore())
	var files []service.BookFile
	if ts[0].Param.Path != "" {
		if collected, cerr := srv.CollectBooksFromPath(ts[0].Param.Path, sp.BookLibrary); cerr == nil {
			files = collected
		}
	} else {
		if collected, cerr := srv.CollectBooks(sp.BookLibrary); cerr != nil {
			zaplog.L().Error("collect book files error", zap.Error(cerr))
		} else {
			files = collected
		}
	}
	BookLoadTask(files, ts[0])
}

// BookLoadTask 异步扫描书籍文件并广播进度。
func BookLoadTask(files []service.BookFile, t *model.SystemTask) {
	rid := uuid.NewString()
	go func() {
		var (
			resultJSON string
			runErr     error
			done       int32
			current    atomic.Value
		)
		total := int32(len(files))
		current.Store("")
		stop := make(chan struct{})
		defer close(stop)

		go func() {
			ticker := time.NewTicker(500 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-ticker.C:
					path, _ := current.Load().(string)
					notice.HubIns.SendBroadcast("", notice.NoticeResponse{
						Rid:   rid,
						Event: utils.ConcatEvent(constant.TOPIC_BOOK, constant.EVENT_BOOK_LOADING),
						Data: map[string]any{
							"task_id":  t.ID,
							"path":     path,
							"proccess": atomic.LoadInt32(&done),
							"total":    total,
						},
					})
				case <-stop:
					return
				}
			}
		}()

		res, err := service.NewBook(db.GetStore()).Scan(context.Background(), files, func(d, total int) {
			atomic.StoreInt32(&done, int32(d))
			if d > 0 && d <= len(files) {
				current.Store(files[d-1].Path)
			}
		})
		if err != nil {
			runErr = err
		}
		if b, merr := json.Marshal(res); merr == nil {
			resultJSON = string(b)
		}
		state := model.SystemTaskStateDone
		if runErr != nil {
			state = model.SystemTaskStateFailed
			if resultJSON == "" {
				resultJSON = runErr.Error()
			}
		}
		if err := db.GetStore().SystemTask().Update(context.Background(), &model.SystemTask{
			ID:     t.ID,
			State:  state,
			Result: resultJSON,
		}, nil); err != nil {
			zaplog.L().Debug("system update error", zap.Error(err))
		}
		notice.HubIns.SendBroadcast("", notice.NoticeResponse{
			Rid:     rid,
			Event:   utils.ConcatEvent(constant.TOPIC_BOOK, constant.EVENT_BOOK_LOAD),
			Success: runErr == nil,
			Message: resultJSON,
			Data: map[string]any{
				"task_id": t.ID,
				"total":   total,
			},
		})
	}()
}
