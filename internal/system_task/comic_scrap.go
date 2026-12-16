package systemtask

import (
	"context"
	"encoding/json"
	"errors"

	"izumi/constant"
	"izumi/db"
	"izumi/internal/service"
	"izumi/model"
	"izumi/scraper"
	"izumi/utils"

	zaplog "github.com/dokidokikoi/go-common/log/zap"
	meta "github.com/dokidokikoi/go-common/meta/option"
	"github.com/dokidokikoi/go-common/notice"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// ComicScrapTask 执行“抓取选中项 → 合并 → 入库 → 重写 OPF”的手动漫画刮削任务。
func ComicScrapTask(t *model.SystemTask) {
	go func() {
		var (
			result string
			runErr error
		)
		defer func() {
			state := model.SystemTaskStateDone
			if runErr != nil {
				state = model.SystemTaskStateFailed
			}
			if err := db.GetStore().SystemTask().Update(context.Background(), &model.SystemTask{
				ID:     t.ID,
				State:  state,
				Result: result,
			}, nil); err != nil {
				zaplog.L().Debug("system update error", zap.Error(err))
			}
			notice.HubIns.SendBroadcast("", notice.NoticeResponse{
				Rid:     uuid.NewString(),
				Event:   utils.ConcatEvent(constant.TOPIC_COMIC, constant.EVENT_COMIC_SCRAP),
				Success: runErr == nil,
				Message: result,
				Data:    map[string]any{"task_id": t.ID},
			})
		}()

		prog := newProgressWithEvent(t.ID, utils.ConcatEvent(constant.TOPIC_COMIC, constant.EVENT_COMIC_SCRAPING))
		prog.start()
		defer prog.finish()

		requestID := t.Param.RequestID
		if requestID == "" {
			requestID = uuid.NewString()
		}
		scrapPhase := prog.phase(weightScrap, len(t.Param.ScrapObjs))
		wait, err := service.NewScrap(db.GetStore()).ScrapComic(context.Background(), requestID, t.Param.ScrapObjs, func(scraperName string, success bool) {
			scrapPhase.done()
		})
		if err != nil {
			runErr = err
			result = err.Error()
			return
		}
		if err := wait.Wait(); err != nil {
			zaplog.L().Error("comic scrap detail failed", zap.Error(err))
		}
		scrapPhase.doneAll()

		list, err := db.GetStore().Task().List(context.Background(), &model.Task{
			RequestID: requestID,
			Status:    model.TaskStatusSucceed,
			MediaType: model.MediaTypeComic,
			Type:      model.TaskTypeDetail,
		}, &meta.ListOption{Order: "id asc"})
		if err != nil {
			runErr = err
			result = err.Error()
			return
		}
		byKey := make(map[string]scraper.ComicItem, len(list))
		for _, task := range list {
			var item scraper.ComicItem
			if err := json.Unmarshal([]byte(task.Result), &item); err != nil {
				zaplog.L().Error("system comic scrap task error", zap.Error(err))
				continue
			}
			if item.ScraperName == "" {
				item.ScraperName = task.ScraperName
			}
			byKey[task.ScraperName+"\x00"+task.Param] = item
		}
		// 按用户在请求里提交的 objs 顺序排列，保证第一项作为合并基准。
		items := make([]scraper.ComicItem, 0, len(byKey))
		used := make(map[string]struct{}, len(byKey))
		for _, obj := range t.Param.ScrapObjs {
			key := obj.Name + "\x00" + obj.Url
			item, ok := byKey[key]
			if !ok {
				continue
			}
			if _, ok := used[key]; ok {
				continue
			}
			used[key] = struct{}{}
			items = append(items, item)
		}
		for _, task := range list {
			key := task.ScraperName + "\x00" + task.Param
			item, ok := byKey[key]
			if !ok {
				continue
			}
			if _, ok := used[key]; ok {
				continue
			}
			used[key] = struct{}{}
			items = append(items, item)
		}
		if len(items) == 0 {
			runErr = errors.New("未获取到漫画详情")
			result = runErr.Error()
			return
		}
		prog.add(weightMerge)

		vo, err := service.NewComic(db.GetStore()).MergeAndPersist(context.Background(), t.Param.Path, t.Param.ComicID, items)
		if err != nil {
			runErr = err
			result = err.Error()
			return
		}
		prog.add(weightSave)
		result = vo.Name
	}()
}
