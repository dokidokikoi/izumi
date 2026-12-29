package inittask

import (
	"context"

	"izumi/config"
	"izumi/db"
	"izumi/internal/service"
	systemtask "izumi/internal/system_task"

	zaplog "github.com/dokidokikoi/go-common/log/zap"
	"go.uber.org/zap"
)

func Init() {
	config.SetConfig()
	zaplog.SetLogger(config.GetConfig().LogConfig)
	zaplog.L().With(zap.Any("config", config.GetConfig())).Info("")
	db := db.GetStore()

	err := service.NewPolicy(db).PolicyEffect(context.Background())
	if err != nil {
		panic(err)
	}
	if err := service.NewComic(db).BackfillLibraries(context.Background()); err != nil {
		zaplog.L().Error("backfill comic libraries error", zap.Error(err))
	}
	if _, err := service.NewBook(db).EnsureDefaultQueue(context.Background()); err != nil {
		zaplog.L().Error("ensure default book queue error", zap.Error(err))
	}
	service.StartLibraryCache()

	systemtask.StartDownload()
	systemtask.StartLoad()
	systemtask.StartComicLoad()
	systemtask.StartComicLoadSchedule()
	systemtask.StartBookLoad()
	//systemtask.StartAutoScrap()
	//systemtask.StartAutoDetectScrap()
}
