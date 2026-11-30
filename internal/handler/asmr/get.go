package asmr

import (
	"context"
	"strconv"

	"izumi/internal/handler"

	"github.com/dokidokikoi/go-common/middleware"
	"github.com/gin-gonic/gin"
)

func (h Handler) Get(ctx context.Context, input *struct{}, op *middleware.PreHandleOptions) (*handler.ASMRVo, error) {
	id, err := strconv.ParseUint(ctx.(*gin.Context).Param("id"), 10, 32)
	if err != nil {
		return nil, err
	}
	vo, err := h.srv.Asmr().Get(ctx, uint(id))
	if err != nil {
		return nil, err
	}

	return vo, nil
}
