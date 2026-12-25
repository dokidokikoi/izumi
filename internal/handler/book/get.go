package book

import (
	"context"
	"errors"
	"strconv"

	"izumi/internal/handler"

	"github.com/dokidokikoi/go-common/core"
	comm_errs "github.com/dokidokikoi/go-common/errors"
	"github.com/dokidokikoi/go-common/middleware"
	"github.com/dokidokikoi/go-common/query"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type LibrariesResponse struct {
	List []handler.BookLibraryVo `json:"list"`
}

func (h Handler) Search(ctx context.Context, req *handler.BookListReq, _ *middleware.PreHandleOptions) (*core.ListResponseData[handler.BookVo], error) {
	var q query.PageQuery
	q.Page = req.Page
	q.PageSize = req.PageSize
	q.Order = req.OrderBy
	total, vos, err := h.srv.Book().Search(ctx, *req, q.GetListOption())
	if err != nil {
		return nil, err
	}
	return &core.ListResponseData[handler.BookVo]{List: vos, Total: total}, nil
}

func (h Handler) Get(ctx context.Context, _ *struct{}, op *middleware.PreHandleOptions) (*handler.BookVo, error) {
	id, err := parseBookID(ctx.(*gin.Context))
	if err != nil {
		op.SetErr(comm_errs.ApiErrValidation)
		return nil, err
	}
	vo, err := h.srv.Book().GetVO(ctx, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			op.SetErr(comm_errs.ApiErrRecordNotFound)
		}
		return nil, err
	}
	return vo, nil
}

func (h Handler) UpdateMetadata(ctx context.Context, req *handler.BookUpdateReq, op *middleware.PreHandleOptions) (*handler.BookVo, error) {
	id, err := parseBookID(ctx.(*gin.Context))
	if err != nil {
		op.SetErr(comm_errs.ApiErrValidation)
		return nil, err
	}
	vo, err := h.srv.Book().UpdateMetadata(ctx, id, *req)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			op.SetErr(comm_errs.ApiErrRecordNotFound)
		} else {
			op.SetErr(comm_errs.ApiErrValidation)
		}
		return nil, err
	}
	return vo, nil
}

func (h Handler) Delete(ctx context.Context, _ *struct{}, op *middleware.PreHandleOptions) (any, error) {
	id, err := parseBookID(ctx.(*gin.Context))
	if err != nil {
		op.SetErr(comm_errs.ApiErrValidation)
		return nil, err
	}
	if err := h.srv.Book().Delete(ctx, id); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			op.SetErr(comm_errs.ApiErrRecordNotFound)
		}
		return nil, err
	}
	return nil, nil
}

func (h Handler) Libraries(ctx context.Context, _ *struct{}, _ *middleware.PreHandleOptions) (*LibrariesResponse, error) {
	list, err := h.srv.Book().Libraries(ctx)
	if err != nil {
		return nil, err
	}
	return &LibrariesResponse{List: list}, nil
}

func parseBookID(ctx *gin.Context) (uint, error) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil {
		return 0, err
	}
	return uint(id), nil
}
