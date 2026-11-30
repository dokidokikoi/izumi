package asmr

import (
	"context"

	"izumi/internal/handler"
	"izumi/internal/service"

	"github.com/dokidokikoi/go-common/core"
	"github.com/dokidokikoi/go-common/middleware"
	"github.com/dokidokikoi/go-common/query"
)

func (h Handler) Search(ctx context.Context, req *handler.AsmrListReq, op *middleware.PreHandleOptions) (*core.ListResponseData[*handler.ASMRVo], error) {
	var q query.PageQuery
	q.Page = req.Page
	q.PageSize = req.PageSize
	q.Order = req.OrderBy

	total, vos, err := h.srv.Asmr().Search(ctx, *req, q.GetListOption(), service.AsmrBasicSearchNode...)
	if err != nil {
		return nil, err
	}
	return &core.ListResponseData[*handler.ASMRVo]{
		List:  vos,
		Total: total,
	}, nil
}
