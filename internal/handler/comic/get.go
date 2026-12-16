package comic

import (
	"context"
	"strconv"

	"izumi/internal/handler"

	"github.com/dokidokikoi/go-common/core"
	"github.com/dokidokikoi/go-common/middleware"
	"github.com/dokidokikoi/go-common/query"
	"github.com/gin-gonic/gin"
)

func (h Handler) Search(ctx context.Context, req *handler.ComicListReq, op *middleware.PreHandleOptions) (*core.ListResponseData[handler.ComicVo], error) {
	var q query.PageQuery
	q.Page = req.Page
	q.PageSize = req.PageSize
	q.Order = req.OrderBy

	total, vos, err := h.srv.Comic().Search(ctx, *req, q.GetListOption())
	if err != nil {
		return nil, err
	}
	return &core.ListResponseData[handler.ComicVo]{List: vos, Total: total}, nil
}

func (h Handler) Get(ctx context.Context, _ *struct{}, op *middleware.PreHandleOptions) (*handler.ComicVo, error) {
	id, err := strconv.ParseUint(ctx.(*gin.Context).Param("id"), 10, 32)
	if err != nil {
		return nil, err
	}
	return h.srv.Comic().GetVOByID(ctx, uint(id))
}
