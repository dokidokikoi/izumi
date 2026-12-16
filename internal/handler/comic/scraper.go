package comic

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"izumi/constant"
	"izumi/db"
	"izumi/internal/handler"
	systemtask "izumi/internal/system_task"
	"izumi/model"
	"izumi/scraper"
	"izumi/scraper/event"
	"izumi/utils"

	comm_errs "github.com/dokidokikoi/go-common/errors"
	"github.com/dokidokikoi/go-common/gopool"
	zaplog "github.com/dokidokikoi/go-common/log/zap"
	meta "github.com/dokidokikoi/go-common/meta/option"
	"github.com/dokidokikoi/go-common/middleware"
	"github.com/dokidokikoi/go-common/notice"
	"github.com/google/uuid"
	"github.com/pkg/errors"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
)

func (h Handler) SearchScraper(ctx context.Context, input *handler.ScraperSearchReq, op *middleware.PreHandleOptions) (string, error) {
	if input.RequestID == "" {
		input.RequestID = uuid.NewString()
	}
	if input.Name == "all" {
		for _, s := range event.ComicScraperMap {
			s := s
			gopool.CtxGo(ctx, func() {
				DoSearchComic(ctx, input.RequestID, *input, s)
			})
		}
	} else {
		s, ok := event.ComicScraperMap[input.Name]
		if !ok {
			op.SetErr(comm_errs.ApiErrValidation)
			return "", errors.New("comic scraper name not found")
		}
		gopool.CtxGo(ctx, func() {
			DoSearchComic(ctx, input.RequestID, *input, s)
		})
	}
	return input.RequestID, nil
}

func DoSearchComic(ctx context.Context, requestID string, input handler.ScraperSearchReq, s scraper.IComicScraper) {
	var e error
	defer func() {
		success := e == nil
		notice.HubIns.SendBroadcast("", notice.NoticeResponse{
			Rid:     requestID,
			Event:   utils.ConcatEvent(constant.TOPIC_COMIC, constant.EVENT_COMIC_SEARCH),
			Success: success,
			Data: map[string]any{
				"name":       s.GetName(),
				"media_type": model.MediaTypeComic,
			},
		})
	}()
	if s == nil {
		return
	}
	param, err := json.Marshal(input)
	if err != nil {
		e = err
		zaplog.L().Error("漫画刮削参数序列化失败", zap.Any("param", input), zap.Error(err))
		return
	}
	task := &model.Task{
		RequestID:   requestID,
		ScraperName: s.GetName(),
		MediaType:   model.MediaTypeComic,
		Type:        model.TaskTypeSearch,
		Param:       string(param),
		Status:      model.TaskStatusWait,
		StartAt:     time.Now(),
	}
	if err := db.GetStore().Task().Create(ctx, task, nil); err != nil {
		e = err
		zaplog.L().Error("漫画搜索任务创建失败", zap.Any("param", input), zap.Error(err))
		return
	}
	defer func() {
		if uerr := db.GetStore().Task().Update(ctx, task, nil); uerr != nil {
			zaplog.L().Error("更新漫画搜索任务失败", zap.Uint("task ID", task.ID), zap.Error(uerr))
		}
	}()
	items, err := s.SearchComic(input.Keyword, input.Page)
	task.EndAt = time.Now()
	task.Duration = int64(task.EndAt.Sub(task.StartAt).Seconds())
	if err != nil {
		e = err
		task.Status = model.TaskStatusFailed
		zaplog.L().Error("漫画搜索失败", zap.Any("param", input), zap.Error(err))
		return
	}
	data, err := json.Marshal(items)
	if err != nil {
		e = err
		task.Status = model.TaskStatusFailed
		return
	}
	task.Result = string(data)
	task.Status = model.TaskStatusSucceed
}

func (h Handler) GetScraper(ctx context.Context, input *handler.ScraperGetReq, op *middleware.PreHandleOptions) (any, error) {
	list, err := db.GetStore().Task().List(ctx, &model.Task{
		RequestID: input.RequestID,
		Status:    model.TaskStatusSucceed,
		MediaType: model.MediaTypeComic,
	}, &meta.ListOption{Order: "id asc"})
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, nil
	}
	switch list[0].Type {
	case model.TaskTypeDetail:
		res := make([]scraper.ComicItem, 0, len(list))
		for _, l := range list {
			var item scraper.ComicItem
			if err := json.Unmarshal([]byte(l.Result), &item); err != nil {
				return nil, err
			}
			res = append(res, item)
		}
		return res, nil
	case model.TaskTypeSearch:
		res := map[string][]scraper.SearchItem{}
		for _, l := range list {
			items := []scraper.SearchItem{}
			if err := json.Unmarshal([]byte(l.Result), &items); err != nil {
				return nil, err
			}
			key := fmt.Sprintf("%s - %s - %d", l.ScraperName, gjson.Get(l.Param, "keyword").String(), gjson.Get(l.Param, "page").Int())
			res[key] = items
		}
		return res, nil
	}
	return nil, nil
}

func (h Handler) Scrape(ctx context.Context, input *handler.ScraperDetailReq, op *middleware.PreHandleOptions) (string, error) {
	if input.RequestID == "" {
		input.RequestID = uuid.NewString()
	}
	requestID := input.RequestID
	wait, err := h.srv.Scrap().ScrapComic(ctx, requestID, input.Objs)
	if err != nil {
		return requestID, err
	}
	go func() {
		if err := wait.Wait(); err != nil {
			zaplog.L().Error("comic detail scrape failed", zap.Error(err))
		}
	}()
	return requestID, nil
}

type MergeReq struct {
	Path      string           `json:"path"`
	ComicID   uint             `json:"comic_id"`
	RequestID string           `json:"request_id"`
	Objs      []model.ScrapObj `json:"objs" binding:"required"`
}

func (h Handler) Merge(ctx context.Context, input *MergeReq, op *middleware.PreHandleOptions) (any, error) {
	if input.Path == "" && input.ComicID == 0 {
		op.SetErr(comm_errs.ApiErrValidation)
		return nil, errors.New("path 与 comic_id 至少提供一个")
	}
	if len(input.Objs) == 0 {
		op.SetErr(comm_errs.ApiErrValidation)
		return nil, errors.New("objs 不能为空")
	}
	t := &model.SystemTask{
		Type:  model.SystemTaskTypeComicScrap,
		State: model.SystemTaskStateRunning,
		Param: model.SystemTaskParam{
			ScrapObjs: input.Objs,
			Path:      input.Path,
			ComicID:   input.ComicID,
			RequestID: input.RequestID,
		},
	}
	if err := db.GetStore().SystemTask().Create(ctx, t, nil); err != nil {
		return nil, err
	}
	systemtask.ComicScrapTask(t)
	return map[string]any{"task_id": t.ID}, nil
}
