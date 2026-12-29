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

	"github.com/dokidokikoi/go-common/cron"
	zaplog "github.com/dokidokikoi/go-common/log/zap"
	meta "github.com/dokidokikoi/go-common/meta/option"
	"github.com/dokidokikoi/go-common/notice"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// StartComicLoad 恢复最近一次运行中的漫画扫描任务。
func StartComicLoad() {
	ts, err := db.GetStore().SystemTask().List(context.Background(), &model.SystemTask{
		Type:  model.SystemTaskTypeComicLoad,
		State: model.SystemTaskStateRunning,
	}, &meta.ListOption{Order: "id desc"})
	if err != nil {
		zaplog.L().Error("system comic load task error", zap.Error(err))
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
					Conditions: []*meta.Condition{{Field: "type", Operator: meta.EQUAL, Value: model.SystemTaskTypeComicLoad}},
				},
			},
		},
		&model.SystemTask{State: model.SystemTaskStateCanceled},
		nil,
	)
	if err != nil {
		zaplog.L().Error("system update error", zap.Error(err))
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
	archives, err := service.NewComic(db.GetStore()).CollectArchives(sp.MangaLibrary)
	if err != nil {
		zaplog.L().Error("collect comic archives error", zap.Error(err))
	}
	ComicLoadTask(archives, ts[0])
}

// ComicLoadAll 按系统策略中的漫画库根目录创建并启动一次全量漫画扫描任务。
// 返回值依次为任务 ID、扫描到的漫画数量、收集压缩包时的错误、创建任务的错误。
func ComicLoadAll(ctx context.Context) (uint, int, error, error) {
	p, err := db.GetStore().Policy().Get(ctx, &model.Policy{Key: model.SystemPolicy{}.Key()}, nil)
	if err != nil {
		return 0, 0, nil, err
	}
	sp, err := model.Parse[model.SystemPolicy](p.Policy)
	if err != nil {
		return 0, 0, nil, err
	}
	archives, collectErr := service.NewComic(db.GetStore()).CollectArchives(sp.MangaLibrary)
	t := &model.SystemTask{
		Type:  model.SystemTaskTypeComicLoad,
		State: model.SystemTaskStateRunning,
		Param: model.SystemTaskParam{Amount: len(archives)},
	}
	if err := db.GetStore().SystemTask().Create(ctx, t, nil); err != nil {
		return 0, 0, collectErr, err
	}
	ComicLoadTask(archives, t)
	return t.ID, len(archives), collectErr, nil
}

// StartComicLoadSchedule 每天 6:00 自动执行一次漫画库导入。
func StartComicLoadSchedule() {
	c := cron.NewCronInstance()
	_, err := c.AddFunc("0 6 * * *", func() {
		ctx := context.Background()
		running, err := db.GetStore().SystemTask().List(ctx, &model.SystemTask{
			Type:  model.SystemTaskTypeComicLoad,
			State: model.SystemTaskStateRunning,
		}, nil)
		if err != nil {
			zaplog.L().Error("check comic load task error", zap.Error(err))
			return
		}
		if len(running) > 0 {
			zaplog.L().Info("comic load task is running, skip scheduled comic load")
			return
		}
		taskID, total, collectErr, err := ComicLoadAll(ctx)
		if err != nil {
			zaplog.L().Error("scheduled comic load error", zap.Error(err))
			return
		}
		if collectErr != nil {
			zaplog.L().Error("scheduled comic load collect error", zap.Error(collectErr))
		}
		zaplog.L().Info("scheduled comic load started", zap.Uint("task_id", taskID), zap.Int("total", total))
	})
	if err != nil {
		zaplog.L().Error("add comic load cron error", zap.Error(err))
		return
	}
	c.StartCron()
}

// ComicLoadTask 异步扫描漫画压缩包并广播进度。
func ComicLoadTask(archives []service.ComicArchive, t *model.SystemTask) {
	rid := uuid.NewString()
	go func() {
		var (
			resultJSON string
			runErr     error
			done       int32
			current    atomic.Value
		)
		total := int32(len(archives))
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
						Event: utils.ConcatEvent(constant.TOPIC_COMIC, constant.EVENT_COMIC_LOADING),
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

		res, err := service.NewComic(db.GetStore()).Scan(context.Background(), archives, func(d, total int) {
			atomic.StoreInt32(&done, int32(d))
			if d > 0 && d <= len(archives) {
				current.Store(archives[d-1].Path)
			}
		})
		if err != nil {
			runErr = err
		}
		if b, err := json.Marshal(res); err == nil {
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
			Event:   utils.ConcatEvent(constant.TOPIC_COMIC, constant.EVENT_COMIC_LOAD),
			Success: runErr == nil,
			Message: resultJSON,
			Data: map[string]any{
				"task_id": t.ID,
				"total":   total,
			},
		})
	}()
}
