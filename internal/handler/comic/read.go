package comic

import (
	"bytes"
	"context"
	"errors"
	"mime"
	"net/http"
	"os"
	"strconv"
	"time"

	"izumi/internal/handler"
	"izumi/internal/service"

	comm_errs "github.com/dokidokikoi/go-common/errors"
	"github.com/dokidokikoi/go-common/middleware"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type PagesResponse struct {
	ComicID      uint                `json:"comic_id"`
	PageCount    int                 `json:"page_count"`
	LastReadPage int                 `json:"last_read_page"`
	LastReadAt   *time.Time          `json:"last_read_at"`
	Pages        []service.ComicPage `json:"pages"`
}

// Pages 返回按阅读顺序排列的页面列表。index 从 0 开始。
func (h Handler) Pages(ctx context.Context, _ *struct{}, op *middleware.PreHandleOptions) (*PagesResponse, error) {
	ginCtx := ctx.(*gin.Context)
	id, err := parseComicID(ginCtx)
	if err != nil {
		op.SetErr(comm_errs.ApiErrValidation)
		return nil, err
	}
	pages, err := h.srv.Comic().Pages(ctx, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			op.SetErr(comm_errs.ApiErrRecordNotFound)
		}
		return nil, err
	}
	vo, err := h.srv.Comic().GetVOByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return &PagesResponse{
		ComicID:      id,
		PageCount:    len(pages),
		LastReadPage: vo.LastReadPage,
		LastReadAt:   vo.LastReadAt,
		Pages:        pages,
	}, nil
}

// Page 直接返回压缩包内指定页的图片，支持 Range / ETag / Last-Modified。
// GET /comic/read/:id/page/:index（index 从 0 开始）。
func (h Handler) Page(ctx *gin.Context) {
	id, err := parseComicID(ctx)
	if err != nil {
		ctx.Status(http.StatusBadRequest)
		return
	}
	index, err := strconv.Atoi(ctx.Param("index"))
	if err != nil || index < 0 {
		ctx.Status(http.StatusBadRequest)
		return
	}
	content, err := h.srv.Comic().Page(ctx.Request.Context(), id, index, ctx.Query("quality"))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, os.ErrNotExist) {
			ctx.Status(http.StatusNotFound)
			return
		}
		ctx.Status(http.StatusInternalServerError)
		return
	}
	ctx.Header("Content-Type", content.ContentType)
	ctx.Header("Cache-Control", "private, max-age=86400")
	ctx.Header("ETag", content.ETag)
	http.ServeContent(ctx.Writer, ctx.Request, content.Name, content.ModTime, bytes.NewReader(content.Data))
}

// Cover 返回扫描时生成并压缩的封面图片。
func (h Handler) Cover(ctx *gin.Context) {
	id, err := parseComicID(ctx)
	if err != nil {
		ctx.Status(http.StatusBadRequest)
		return
	}
	path, err := h.srv.Comic().CoverPath(ctx.Request.Context(), id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, os.ErrNotExist) {
			ctx.Status(http.StatusNotFound)
			return
		}
		ctx.Status(http.StatusInternalServerError)
		return
	}
	ctx.Header("Cache-Control", "public, max-age=86400")
	http.ServeFile(ctx.Writer, ctx.Request, path)
}

// Download 下载原始 ZIP/CBZ 压缩包。
func (h Handler) Download(ctx *gin.Context) {
	id, err := parseComicID(ctx)
	if err != nil {
		ctx.Status(http.StatusBadRequest)
		return
	}
	path, name, err := h.srv.Comic().ArchivePath(ctx.Request.Context(), id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, os.ErrNotExist) {
			ctx.Status(http.StatusNotFound)
			return
		}
		ctx.Status(http.StatusInternalServerError)
		return
	}
	if disposition := mime.FormatMediaType("attachment", map[string]string{"filename": name}); disposition != "" {
		ctx.Header("Content-Disposition", disposition)
	}
	ctx.Header("Content-Type", "application/zip")
	ctx.Header("Cache-Control", "private, max-age=0")
	http.ServeFile(ctx.Writer, ctx.Request, path)
}

type ProgressReq struct {
	Page int `json:"page"`
}

// UpdateProgress 保存阅读进度，page 从 0 开始。
func (h Handler) UpdateProgress(ctx context.Context, req *ProgressReq, op *middleware.PreHandleOptions) (*handler.ComicVo, error) {
	ginCtx := ctx.(*gin.Context)
	id, err := parseComicID(ginCtx)
	if err != nil {
		op.SetErr(comm_errs.ApiErrValidation)
		return nil, err
	}
	vo, err := h.srv.Comic().UpdateProgress(ctx, id, req.Page)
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

func parseComicID(ctx *gin.Context) (uint, error) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil {
		return 0, err
	}
	return uint(id), nil
}
