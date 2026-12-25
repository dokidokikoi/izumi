package book

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"izumi/internal/handler"

	comm_errs "github.com/dokidokikoi/go-common/errors"
	"github.com/dokidokikoi/go-common/middleware"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

var bookContentTypes = map[string]string{
	"epub": "application/epub+zip",
	"pdf":  "application/pdf",
	"mobi": "application/x-mobipocket-ebook",
	"azw":  "application/vnd.amazon.mobi8-ebook",
	"azw3": "application/vnd.amazon.mobi8-ebook",
	"fb2":  "application/x-fictionbook+xml",
	"fbz":  "application/x-zip-compressed-fb2",
	"txt":  "text/plain; charset=utf-8",
	"cbz":  "application/vnd.comicbook+zip",
}

func contentTypeOfBook(format string) string {
	if ct, ok := bookContentTypes[strings.ToLower(format)]; ok {
		return ct
	}
	return "application/octet-stream"
}

// File 返回书籍原始文件，支持 Range / ETag / Last-Modified，供在线阅读器拉取。
func (h Handler) File(ctx *gin.Context) {
	id, err := parseBookID(ctx)
	if err != nil {
		ctx.Status(http.StatusBadRequest)
		return
	}
	path, name, format, err := h.srv.Book().FilePath(ctx.Request.Context(), id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, os.ErrNotExist) {
			ctx.Status(http.StatusNotFound)
			return
		}
		ctx.Status(http.StatusInternalServerError)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		ctx.Status(http.StatusNotFound)
		return
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		ctx.Status(http.StatusInternalServerError)
		return
	}
	ctx.Header("Content-Type", contentTypeOfBook(format))
	ctx.Header("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": name}))
	ctx.Header("Cache-Control", "private, max-age=3600")
	ctx.Header("Accept-Ranges", "bytes")
	ctx.Header("Access-Control-Expose-Headers", "Content-Length, Content-Range, Accept-Ranges, ETag, Content-Type")
	http.ServeContent(ctx.Writer, ctx.Request, name, stat.ModTime(), f)
}

// Cover 返回解析生成的封面图。
func (h Handler) Cover(ctx *gin.Context) {
	id, err := parseBookID(ctx)
	if err != nil {
		ctx.Status(http.StatusBadRequest)
		return
	}
	path, err := h.srv.Book().CoverPath(ctx.Request.Context(), id)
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

// Download 下载原始书籍文件。
func (h Handler) Download(ctx *gin.Context) {
	id, err := parseBookID(ctx)
	if err != nil {
		ctx.Status(http.StatusBadRequest)
		return
	}
	path, name, format, err := h.srv.Book().FilePath(ctx.Request.Context(), id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, os.ErrNotExist) {
			ctx.Status(http.StatusNotFound)
			return
		}
		ctx.Status(http.StatusInternalServerError)
		return
	}
	if disposition := mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(name)}); disposition != "" {
		ctx.Header("Content-Disposition", disposition)
	}
	ctx.Header("Content-Type", contentTypeOfBook(format))
	ctx.Header("Cache-Control", "private, max-age=0")
	http.ServeFile(ctx.Writer, ctx.Request, path)
}

// UpdateProgress 保存阅读进度（百分比 0-100 与格式相关定位）。
func (h Handler) UpdateProgress(ctx context.Context, req *handler.BookProgressReq, op *middleware.PreHandleOptions) (*handler.BookVo, error) {
	id, err := parseBookID(ctx.(*gin.Context))
	if err != nil {
		op.SetErr(comm_errs.ApiErrValidation)
		return nil, err
	}
	vo, err := h.srv.Book().UpdateProgress(ctx, id, *req)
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
