package comic

import (
	"context"

	"izumi/internal/handler"

	"github.com/dokidokikoi/go-common/middleware"
)

type LibrariesResponse struct {
	List []handler.ComicLibraryVo `json:"list"`
}

func (h Handler) Libraries(ctx context.Context, _ *struct{}, _ *middleware.PreHandleOptions) (*LibrariesResponse, error) {
	list, err := h.srv.Comic().Libraries(ctx)
	if err != nil {
		return nil, err
	}
	return &LibrariesResponse{List: list}, nil
}
