package book

import (
	"context"
	"errors"
	"strconv"

	"izumi/internal/handler"

	comm_errs "github.com/dokidokikoi/go-common/errors"
	"github.com/dokidokikoi/go-common/middleware"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type QueuesResponse struct {
	List []handler.BookQueueVo `json:"list"`
}

func (h Handler) ListQueues(ctx context.Context, _ *struct{}, _ *middleware.PreHandleOptions) (*QueuesResponse, error) {
	list, err := h.srv.Book().ListQueues(ctx)
	if err != nil {
		return nil, err
	}
	return &QueuesResponse{List: list}, nil
}

func (h Handler) CreateQueue(ctx context.Context, req *handler.BookQueueReq, op *middleware.PreHandleOptions) (*handler.BookQueueVo, error) {
	vo, err := h.srv.Book().CreateQueue(ctx, *req)
	if err != nil {
		op.SetMsg(err.Error())
		return nil, err
	}
	return vo, nil
}

func (h Handler) UpdateQueue(ctx context.Context, req *handler.BookQueueUpdateReq, op *middleware.PreHandleOptions) (*handler.BookQueueVo, error) {
	id, err := parseBookID(ctx.(*gin.Context))
	if err != nil {
		op.SetErr(comm_errs.ApiErrValidation)
		return nil, err
	}
	vo, err := h.srv.Book().UpdateQueue(ctx, id, *req)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			op.SetErr(comm_errs.ApiErrRecordNotFound)
		} else {
			op.SetMsg(err.Error())
		}
		return nil, err
	}
	return vo, nil
}

func (h Handler) DeleteQueue(ctx context.Context, _ *struct{}, op *middleware.PreHandleOptions) (any, error) {
	id, err := parseBookID(ctx.(*gin.Context))
	if err != nil {
		op.SetErr(comm_errs.ApiErrValidation)
		return nil, err
	}
	if err := h.srv.Book().DeleteQueue(ctx, id); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			op.SetErr(comm_errs.ApiErrRecordNotFound)
		} else {
			op.SetMsg(err.Error())
		}
		return nil, err
	}
	return nil, nil
}

func (h Handler) QueueDetail(ctx context.Context, _ *struct{}, op *middleware.PreHandleOptions) (*handler.BookQueueDetailVo, error) {
	id, err := parseBookID(ctx.(*gin.Context))
	if err != nil {
		op.SetErr(comm_errs.ApiErrValidation)
		return nil, err
	}
	detail, err := h.srv.Book().QueueDetail(ctx, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			op.SetErr(comm_errs.ApiErrRecordNotFound)
		}
		return nil, err
	}
	return detail, nil
}

func (h Handler) AddQueueBooks(ctx context.Context, req *handler.BookQueueBooksReq, op *middleware.PreHandleOptions) (*handler.BookQueueDetailVo, error) {
	id, err := parseBookID(ctx.(*gin.Context))
	if err != nil {
		op.SetErr(comm_errs.ApiErrValidation)
		return nil, err
	}
	ids := append([]uint{}, req.BookIDs...)
	if req.BookID != 0 {
		ids = append(ids, req.BookID)
	}
	detail, err := h.srv.Book().AddQueueBooks(ctx, id, ids)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			op.SetErr(comm_errs.ApiErrRecordNotFound)
		} else {
			op.SetMsg(err.Error())
		}
		return nil, err
	}
	return detail, nil
}

func (h Handler) RemoveQueueBook(ctx context.Context, _ *struct{}, op *middleware.PreHandleOptions) (any, error) {
	ctxGin := ctx.(*gin.Context)
	id, err := parseBookID(ctxGin)
	if err != nil {
		op.SetErr(comm_errs.ApiErrValidation)
		return nil, err
	}
	bookID, err := strconv.ParseUint(ctxGin.Param("bookId"), 10, 32)
	if err != nil {
		op.SetErr(comm_errs.ApiErrValidation)
		return nil, err
	}
	if err := h.srv.Book().RemoveQueueBook(ctx, id, uint(bookID)); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			op.SetErr(comm_errs.ApiErrRecordNotFound)
		}
		return nil, err
	}
	return nil, nil
}

func (h Handler) ReorderQueue(ctx context.Context, req *handler.BookQueueReorderReq, op *middleware.PreHandleOptions) (*handler.BookQueueDetailVo, error) {
	id, err := parseBookID(ctx.(*gin.Context))
	if err != nil {
		op.SetErr(comm_errs.ApiErrValidation)
		return nil, err
	}
	detail, err := h.srv.Book().ReorderQueue(ctx, id, req.BookIDs)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			op.SetErr(comm_errs.ApiErrRecordNotFound)
		} else {
			op.SetErr(comm_errs.ApiErrValidation)
		}
		return nil, err
	}
	return detail, nil
}
