package comic

import (
	"context"
	"errors"

	"izumi/internal/handler"

	comm_errs "github.com/dokidokikoi/go-common/errors"
	"github.com/dokidokikoi/go-common/middleware"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// UpdateMetadata 手动修改漫画元数据，并同步重写本地 OPF。
func (h Handler) UpdateMetadata(ctx context.Context, req *handler.ComicUpdateReq, op *middleware.PreHandleOptions) (*handler.ComicVo, error) {
	ginCtx := ctx.(*gin.Context)
	id, err := parseComicID(ginCtx)
	if err != nil {
		op.SetErr(comm_errs.ApiErrValidation)
		return nil, err
	}
	vo, err := h.srv.Comic().UpdateMetadata(ctx, id, *req)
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
