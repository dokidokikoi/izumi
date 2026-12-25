package game

import (
	"context"
	"errors"
	"izumi/internal/handler"

	"github.com/dokidokikoi/go-common/middleware"
)

// Rescrape 使用游戏相关链接（或指定的刮削对象）重新抓取并更新当前游戏。
func (h Handler) Rescrape(ctx context.Context, input *handler.GameRescrapeReq, op *middleware.PreHandleOptions) (*handler.GameVo, error) {
	if input.GameID == 0 {
		err := errors.New("缺少游戏 ID")
		op.SetMsg(err.Error())
		return nil, err
	}
	vo, err := h.srv.Game().Rescrape(ctx, input.GameID, *input)
	if err != nil {
		op.SetMsg(err.Error())
		return nil, err
	}
	return vo, nil
}
