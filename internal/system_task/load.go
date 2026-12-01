package systemtask

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"izumi/constant"
	"izumi/db"
	"izumi/internal/handler"
	"izumi/internal/service"
	"izumi/model"
	"izumi/utils"

	zaplog "github.com/dokidokikoi/go-common/log/zap"
	meta "github.com/dokidokikoi/go-common/meta/option"
	"github.com/dokidokikoi/go-common/notice"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

func StartLoad() {
	ts, err := db.GetStore().SystemTask().List(context.Background(), &model.SystemTask{
		Type:  model.SystemTaskTypeLoad,
		State: model.SystemTaskStateRunning,
	}, &meta.ListOption{Order: "id desc"})
	if err != nil {
		zaplog.L().Error("system load task error", zap.Error(err))
		return
	}
	if len(ts) == 0 {
		return
	}
	err = db.GetStore().SystemTask().UpdateByWhere(
		context.Background(),
		&meta.WhereNode{
			Conditions: []*meta.Condition{
				{
					Field:    "id",
					Operator: meta.NOTEQUAL,
					Value:    ts[0].ID,
				},
			},
			Next: &meta.WhereNode{
				Conditions: []*meta.Condition{
					{
						Field:    "state",
						Operator: meta.EQUAL,
						Value:    model.SystemTaskStateRunning,
					},
				},
				Next: &meta.WhereNode{
					Conditions: []*meta.Condition{
						{
							Field:    "type",
							Operator: meta.EQUAL,
							Value:    model.SystemTaskTypeLoad,
						},
					},
				},
			},
		},
		&model.SystemTask{
			State: model.SystemTaskStateCanceled,
		},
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

	srv := service.NewSrv(db.GetStore())
	allInfos := []service.PathInfo{}
	for _, l := range sp.GameLibrary {
		infos, err := srv.Library().Ls(context.Background(), l, false, true)
		if err != nil {
			zaplog.L().Error("get game library error", zap.Error(err))
		}
		allInfos = append(allInfos, infos...)
	}
	LoadTask(allInfos, ts[0])
}

func LoadTask(infos []service.PathInfo, t *model.SystemTask) {
	rid := uuid.NewString()
	go func() {
		defer func() {
			err := db.GetStore().SystemTask().Update(context.Background(), &model.SystemTask{
				ID:    t.ID,
				State: model.SystemTaskStateDone,
			}, nil)
			if err != nil {
				zaplog.L().Error("system update error", zap.Error(err))
			}
			notice.HubIns.SendBroadcast("", notice.NoticeResponse{
				Rid:     rid,
				Event:   utils.ConcatEvent(constant.TOPIC_INFO_FILE, constant.EVENT_INFO_FILE_LOAD),
				Success: true,
			})
		}()
		var (
			path     string
			proccess int
			total    = len(infos)
			message  string
		)
		ctxWithCancel, cancel := context.WithCancel(context.TODO())
		defer func() {
			cancel()
			notice.HubIns.SendBroadcast("", notice.NoticeResponse{
				Rid:     rid,
				Event:   utils.ConcatEvent(constant.TOPIC_INFO_FILE, constant.EVENT_INFO_FILE_LOADING),
				Success: true,
				Data: map[string]any{
					"task_id":  t.ID,
					"proccess": total,
					"total":    total,
				},
			})
		}()
		go func() {
			ticker := time.NewTicker(time.Millisecond * 500)
			for {
				select {
				case <-ticker.C:
					notice.HubIns.SendBroadcast("", notice.NoticeResponse{
						Rid:     rid,
						Event:   utils.ConcatEvent(constant.TOPIC_INFO_FILE, constant.EVENT_INFO_FILE_LOADING),
						Success: message == "",
						Message: message,
						Data: map[string]any{
							"task_id":  t.ID,
							"path":     path,
							"proccess": proccess,
							"total":    total,
						},
					})
				case <-ctxWithCancel.Done():
					return
				}
			}
		}()
		for i, info := range infos {
			err := load(context.Background(), info)
			if err != nil {
				zaplog.L().Error("load info file failed", zap.String("path", info.Path), zap.Error(err))
				message = fmt.Sprintf("load '%s' error", info.Path)
			} else {
				message = ""
			}
			proccess = i + 1
			path = info.Path
		}
	}()
}

func load(ctx context.Context, info service.PathInfo) error {
	if !info.IsDir {
		return nil
	}
	path := filepath.Join(info.Path, "info.json")
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	gVo := &handler.GameVo{}
	err = json.NewDecoder(f).Decode(gVo)
	if err != nil {
		return err
	}

	return service.NewGame(db.GetStore()).Load(ctx, gVo, info.Path)
}

func StartAsmrLoad() {
	ts, err := db.GetStore().SystemTask().List(context.Background(), &model.SystemTask{
		Type:  model.SystemTaskTypeAsmrLoad,
		State: model.SystemTaskStateRunning,
	}, &meta.ListOption{Order: "id desc"})
	if err != nil {
		zaplog.L().Error("system asmr load task error", zap.Error(err))
		return
	}
	if len(ts) == 0 {
		return
	}
	err = db.GetStore().SystemTask().UpdateByWhere(
		context.Background(),
		&meta.WhereNode{
			Conditions: []*meta.Condition{
				{
					Field:    "id",
					Operator: meta.NOTEQUAL,
					Value:    ts[0].ID,
				},
			},
			Next: &meta.WhereNode{
				Conditions: []*meta.Condition{
					{
						Field:    "state",
						Operator: meta.EQUAL,
						Value:    model.SystemTaskStateRunning,
					},
				},
				Next: &meta.WhereNode{
					Conditions: []*meta.Condition{
						{
							Field:    "type",
							Operator: meta.EQUAL,
							Value:    model.SystemTaskTypeLoad,
						},
					},
				},
			},
		},
		&model.SystemTask{
			State: model.SystemTaskStateCanceled,
		},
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

	workPaths := []string{}
	for _, path := range sp.AsmrLibrary {
		files, err := os.ReadDir(path)
		if err != nil {
			return
		}
		for _, file := range files {
			if file.IsDir() {
				workPaths = append(workPaths, filepath.Join(path, file.Name()))
			}
		}
	}

	LoadAsmrTask(workPaths, ts[0])
}

func LoadAsmrTask(paths []string, t *model.SystemTask) {
	rid := uuid.NewString()
	go func() {
		defer func() {
			err := db.GetStore().SystemTask().Update(context.Background(), &model.SystemTask{
				ID:    t.ID,
				State: model.SystemTaskStateDone,
			}, nil)
			if err != nil {
				zaplog.L().Error("system update error", zap.Error(err))
			}
			notice.HubIns.SendBroadcast("", notice.NoticeResponse{
				Rid:     rid,
				Event:   utils.ConcatEvent(constant.TOPIC_INFO_FILE, constant.EVENT_INFO_FILE_LOAD),
				Success: true,
			})
		}()
		var (
			path     string
			proccess int
			total    = len(paths)
			message  string
		)
		ctxWithCancel, cancel := context.WithCancel(context.TODO())
		defer func() {
			cancel()
			notice.HubIns.SendBroadcast("", notice.NoticeResponse{
				Rid:     rid,
				Event:   utils.ConcatEvent(constant.TOPIC_INFO_FILE, constant.EVENT_INFO_FILE_LOADING),
				Success: true,
				Data: map[string]any{
					"task_id":  t.ID,
					"proccess": total,
					"total":    total,
				},
			})
		}()
		go func() {
			ticker := time.NewTicker(time.Millisecond * 500)
			for {
				select {
				case <-ticker.C:
					notice.HubIns.SendBroadcast("", notice.NoticeResponse{
						Rid:     rid,
						Event:   utils.ConcatEvent(constant.TOPIC_INFO_FILE, constant.EVENT_INFO_FILE_LOADING),
						Success: message == "",
						Message: message,
						Data: map[string]any{
							"task_id":  t.ID,
							"path":     path,
							"proccess": proccess,
							"total":    total,
						},
					})
				case <-ctxWithCancel.Done():
					return
				}
			}
		}()

		for i, workPath := range paths {
			err := service.NewAsmr(db.GetStore()).Load(ctxWithCancel, workPath)
			if err != nil {
				zaplog.L().Error("load asmr failed", zap.String("path", workPath), zap.Error(err))
				message = fmt.Sprintf("load '%s' error", workPath)
			} else {
				message = ""
			}
			proccess = i + 1
			path = workPath
			if i%10 == 0 {
				time.Sleep(time.Millisecond * 500)
			}
		}
	}()
}
