package systemtask

import (
	"context"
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
	"golang.org/x/sync/errgroup"
)

// 任务整体进度按 10000 刻度计算，划分三个阶段：
//
//	抓取 (scrap) 5000 -> 合并 (merge) 1000 -> 存图/入库 (save) 4000
//
// 这些权重集中在此定义，避免 10000/5000/4000 等魔数散落在多处。
const (
	progressTotal int32 = 10000
	weightScrap   int32 = 5000
	weightMerge   int32 = 1000
	weightSave    int32 = 4000
	tickInterval        = 500 * time.Millisecond

	// defaultGameVersion 是未指定版本号时的占位值，
	// 避免 GameInstance 的 uk_game_version 唯一约束在多版本场景下因空串冲突。
	defaultGameVersion = "default"
)

// defaultVersion 在 v 为空串时返回占位版本号 defaultGameVersion。
func defaultVersion(v string) string {
	if v == "" {
		return defaultGameVersion
	}
	return v
}

// progress 负责采集任务的进度推送：按固定间隔广播当前进度，
// 任务结束时广播一次完成（100%）进度并停止 ticker。
//
// 进度通过「阶段」推进：每个阶段声明自己的权重与子项总数，
// 子项完成时调用 phase.done()，phase 内部按比例折算并 clamp，
// 保证单阶段累加不超过其权重、整体不超过 progressTotal。
type progress struct {
	taskID uint
	total  int32
	curr   int32 // 已推进的刻度，始终 <= total
	event  string
	stop   chan struct{}
}

func newProgress(taskID uint) *progress {
	return newProgressWithEvent(taskID, utils.ConcatEvent(constant.TOPIC_SCRAPER, constant.EVENT_SCRAPER_AUTOSCRAPING))
}

func newProgressWithEvent(taskID uint, event string) *progress {
	return &progress{
		taskID: taskID,
		total:  progressTotal,
		event:  event,
		stop:   make(chan struct{}),
	}
}

// broadcast 发送一次进度广播。
func (p *progress) broadcast() {
	notice.HubIns.SendBroadcast("", notice.NoticeResponse{
		Rid:   uuid.NewString(),
		Event: p.event,
		Data: map[string]any{
			"task_id":  p.taskID,
			"proccess": atomic.LoadInt32(&p.curr),
			"total":    p.total,
		},
	})
}

// start 启动定时进度推送 goroutine。
func (p *progress) start() {
	go func() {
		ticker := time.NewTicker(tickInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				p.broadcast()
			case <-p.stop:
				return
			}
		}
	}()
}

// add 原子增加刻度并 clamp 到 [0, total]，防止回调异常导致进度溢出。
func (p *progress) add(step int32) {
	for {
		old := atomic.LoadInt32(&p.curr)
		next := old + step
		if next > p.total {
			next = p.total
		}
		if next < 0 {
			next = 0
		}
		if atomic.CompareAndSwapInt32(&p.curr, old, next) {
			return
		}
	}
}

// set 原子设置当前刻度（仍 clamp 到 total）。
func (p *progress) set(v int32) {
	if v > p.total {
		v = p.total
	}
	if v < 0 {
		v = 0
	}
	atomic.StoreInt32(&p.curr, v)
}

// phase 返回阶段化进度的构造器。weight 是该阶段占用的整体刻度，
// total 是该阶段的子项总数（用于按比例推进）；阶段之间串行使用。
// base 锁定为构造时的当前刻度，该阶段只在 [base, base+weight] 区间内推进。
func (p *progress) phase(weight int32, total int) *phaseProgress {
	return &phaseProgress{
		p:      p,
		weight: weight,
		total:  max(int32(total), 1),
		base:   atomic.LoadInt32(&p.curr),
	}
}

// finish 停止 ticker 并广播一次完成进度（100%），应放在 defer 中调用。
func (p *progress) finish() {
	close(p.stop)
	p.set(p.total)
	p.broadcast()
}

// phaseProgress 描述一个阶段：把该阶段的权重 weight 按子项总数 total 均分，
// 子项完成时调用 done 推进进度。该阶段在 [base, base+weight] 区间内推进，
// 不触碰其它阶段，且线程安全（子项回调可能并发触发）。
type phaseProgress struct {
	p      *progress
	weight int32 // 该阶段占用的整体刻度
	total  int32 // 该阶段的子项总数
	base   int32 // 该阶段起点刻度（构造时锁定）
	doneN  int32 // 已完成子项数
}

// done 标记完成一个子项，按已完成比例把进度推进到 [base, base+weight] 内。
func (ph *phaseProgress) done() {
	n := atomic.AddInt32(&ph.doneN, 1)
	if n > ph.total {
		n = ph.total
	}
	// 该阶段应达到的刻度 = 起点 + 权重 * (已完成/总数)
	target := ph.base + ph.weight*n/ph.total
	// 只允许在该阶段区间内前进，避免回退或越界
	for {
		cur := atomic.LoadInt32(&ph.p.curr)
		if target <= cur || target > ph.base+ph.weight {
			return
		}
		if atomic.CompareAndSwapInt32(&ph.p.curr, cur, target) {
			return
		}
	}
}

// doneAll 直接把该阶段进度置满（用于阶段总量未知、走不到 total 时的兜底）。
func (ph *phaseProgress) doneAll() {
	for {
		cur := atomic.LoadInt32(&ph.p.curr)
		target := ph.base + ph.weight
		if target <= cur {
			return
		}
		if atomic.CompareAndSwapInt32(&ph.p.curr, cur, target) {
			return
		}
	}
}

func StartAutoScrap() {
	ts, err := db.GetStore().SystemTask().List(context.Background(), &model.SystemTask{
		Type:  model.SystemTaskTypeScrap,
		State: model.SystemTaskStateRunning,
	}, &meta.ListOption{Order: "id desc"})
	if err != nil {
		zaplog.L().Error("system download task error", zap.Error(err))
		return
	}
	if len(ts) == 0 {
		return
	}

	for _, t := range ts {
		AutoScrap(t)
	}
}

func AutoScrap(t *model.SystemTask) {
	group := errgroup.Group{}
	group.SetLimit(10)
	group.Go(func() (err error) {
		var result string
		defer func() {
			state := model.SystemTaskStateDone
			if err := db.GetStore().SystemTask().Update(context.Background(), &model.SystemTask{
				ID:     t.ID,
				State:  state,
				Result: result,
			}, nil); err != nil {
				zaplog.L().Debug("system update error", zap.Error(err))
			}

			if err := notice.HubIns.SendBroadcast("", notice.NoticeResponse{
				Rid:     uuid.NewString(),
				Event:   utils.ConcatEvent(constant.TOPIC_SCRAPER, constant.EVENT_SCRAPER_AUTOSCRAP),
				Success: err == nil,
				Message: result,
			}); err != nil {
				zaplog.L().Debug("send notify error", zap.Error(err))
			}
		}()

		prog := newProgress(t.ID)
		prog.start()
		defer prog.finish()

		// 阶段 1/3：抓取。每个 scraper 完成回调一次。
		scrapPhase := prog.phase(weightScrap, len(t.Param.ScrapObjs))
		requestID := uuid.NewString()
		wait, err := service.NewScrap(db.GetStore()).Scrap(context.Background(), requestID, t.Param.ScrapObjs, func(scraperName string, success bool) {
			scrapPhase.done()
		})
		if err != nil {
			result = err.Error()
			return
		}
		err = wait.Wait()
		if err != nil {
			zaplog.L().Error(err.Error())
		}
		scrapPhase.doneAll() // 抓取阶段结束，补满该阶段权重

		// 阶段 2/3：合并 vndb 与其它来源
		list, err := db.GetStore().Task().List(context.Background(), &model.Task{
			RequestID: requestID,
			Status:    model.TaskStatusSucceed,
		}, nil)
		if err != nil {
			result = err.Error()
			return
		}

		itemM, err := service.GroupScrapItems(list)
		if err != nil {
			result = err.Error()
			return
		}
		gVo, ok := service.MergeScrapResults(itemM)
		if !ok {
			result = "item scrap failed"
			return
		}
		prog.add(weightMerge) // 合并阶段无子项回调，整体完成后一次性推进

		// 阶段 3/3：存图 + 入库。UpsertFull 内部按文件数回调 step 刻度（权重 weightSave）。
		srv := service.NewGame(db.GetStore())
		err = srv.SaveFiles(context.Background(), &gVo, nil)
		if err != nil {
			zaplog.L().With(zap.String("game name", gVo.Name)).Error("", zap.Error(err))
		}
		if err = srv.UpsertFull(context.Background(), &gVo, &model.GameInstance{
			Path:    t.Param.Path,
			Version: defaultVersion(t.Param.Version),
		}, func(step int) {
			prog.add(int32(step))
		}); err != nil {
			result = err.Error()
			return
		}
		result = gVo.Name

		// 下载补充信息，失败仅记录，不影响任务结果
		go func() {
			if derr := srv.DownloadInfo(context.Background(), gVo.ID, time.Now()); derr != nil {
				zaplog.L().With(zap.Uint("game id", gVo.ID)).Error("downloadInfo", zap.Error(derr))
			}
		}()

		return
	})
}
