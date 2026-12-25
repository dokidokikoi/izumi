package book

import (
	"context"
	"errors"
	"io"
	"mime/multipart"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"izumi/config"
	"izumi/db"
	"izumi/internal/book"
	"izumi/internal/handler"
	"izumi/internal/service"
	systemtask "izumi/internal/system_task"
	"izumi/model"

	"github.com/dokidokikoi/go-common/middleware"
	"github.com/gin-gonic/gin"
)

func (h Handler) LoadAll(ctx context.Context, _ *struct{}, op *middleware.PreHandleOptions) (any, error) {
	p, err := db.GetStore().Policy().Get(ctx, &model.Policy{Key: model.SystemPolicy{}.Key()}, nil)
	if err != nil {
		return nil, err
	}
	sp, err := model.Parse[model.SystemPolicy](p.Policy)
	if err != nil {
		return nil, err
	}
	files, err := h.srv.Book().CollectBooks(sp.BookLibrary)
	if err != nil {
		op.SetMsg(err.Error())
	}
	t := &model.SystemTask{
		Type:  model.SystemTaskTypeBookLoad,
		State: model.SystemTaskStateRunning,
		Param: model.SystemTaskParam{Amount: len(files)},
	}
	if err := db.GetStore().SystemTask().Create(ctx, t, nil); err != nil {
		return nil, err
	}
	systemtask.BookLoadTask(files, t)
	return map[string]any{"task_id": t.ID, "total": len(files)}, nil
}

func (h Handler) LoadOne(ctx context.Context, req *handler.BookLoadReq, op *middleware.PreHandleOptions) (any, error) {
	path := strings.TrimSpace(req.Path)
	if path == "" {
		return nil, nil
	}
	abs, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return nil, err
	}
	var roots []string
	if p, perr := db.GetStore().Policy().Get(ctx, &model.Policy{Key: model.SystemPolicy{}.Key()}, nil); perr == nil {
		if sp, perr := model.Parse[model.SystemPolicy](p.Policy); perr == nil {
			roots = sp.BookLibrary
		}
	}
	files, err := h.srv.Book().CollectBooksFromPath(abs, roots)
	if err != nil {
		op.SetMsg(err.Error())
	}
	t := &model.SystemTask{
		Type:  model.SystemTaskTypeBookLoad,
		State: model.SystemTaskStateRunning,
		Param: model.SystemTaskParam{Amount: len(files), Path: abs},
	}
	if err := db.GetStore().SystemTask().Create(ctx, t, nil); err != nil {
		return nil, err
	}
	systemtask.BookLoadTask(files, t)
	return map[string]any{"task_id": t.ID, "total": len(files)}, nil
}

// Upload 直接上传书籍文件（支持多文件）。文件优先保存到第一个 book_library 目录，
// 未配置时保存到 DataDir/books，并立即解析入库。
func (h Handler) Upload(ctx *gin.Context) {
	form, err := ctx.MultipartForm()
	if err != nil {
		writeUploadError(ctx, err)
		return
	}
	fileHeaders := form.File["files"]
	if len(fileHeaders) == 0 {
		fileHeaders = form.File["file"]
	}
	if len(fileHeaders) == 0 {
		writeUploadError(ctx, errors.New("没有上传文件"))
		return
	}

	var roots []string
	if p, perr := db.GetStore().Policy().Get(ctx.Request.Context(), &model.Policy{Key: model.SystemPolicy{}.Key()}, nil); perr == nil {
		if sp, perr := model.Parse[model.SystemPolicy](p.Policy); perr == nil {
			roots = sp.BookLibrary
		}
	}
	destDir := ""
	for _, r := range roots {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		abs, aerr := filepath.Abs(filepath.Clean(r))
		if aerr != nil {
			continue
		}
		if stat, serr := os.Stat(abs); serr == nil && stat.IsDir() {
			destDir = abs
			break
		}
	}
	if destDir == "" {
		destDir = filepath.Join(config.DataDir, "books")
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		writeUploadError(ctx, err)
		return
	}

	var scanned []service.BookFile
	var ignored []string
	for _, fh := range fileHeaders {
		name := filepath.Base(strings.TrimSpace(fh.Filename))
		if name == "" || name == "." || name == string(filepath.Separator) {
			ignored = append(ignored, fh.Filename)
			continue
		}
		if !book.IsBookFile(name) {
			ignored = append(ignored, name)
			continue
		}
		dest, err := uniqueBookDest(destDir, name)
		if err != nil {
			writeUploadError(ctx, err)
			return
		}
		if err := saveUploadedFile(fh, dest); err != nil {
			_ = os.Remove(dest)
			writeUploadError(ctx, err)
			return
		}
		libraryPath := destDir
		if absDest, aerr := filepath.Abs(dest); aerr == nil {
			for _, r := range roots {
				r = strings.TrimSpace(r)
				if r == "" {
					continue
				}
				absRoot, rerr := filepath.Abs(filepath.Clean(r))
				if rerr != nil {
					continue
				}
				if rel, rerr := filepath.Rel(absRoot, absDest); rerr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
					libraryPath = absRoot
					break
				}
			}
		}
		scanned = append(scanned, service.BookFile{Path: dest, LibraryPath: libraryPath})
	}
	if len(scanned) == 0 {
		writeUploadError(ctx, errors.New("没有受支持格式的文件（支持 EPUB / PDF / MOBI / AZW3 / AZW / FB2 / TXT / CBZ）"))
		return
	}
	result, err := h.srv.Book().Scan(ctx.Request.Context(), scanned, nil)
	if err != nil {
		writeUploadError(ctx, err)
		return
	}
	ctx.JSON(200, gin.H{
		"code":    0,
		"message": "",
		"data": gin.H{
			"total":   result.Total,
			"created": result.Created,
			"updated": result.Updated,
			"skipped": result.Skipped,
			"failed":  result.Failed,
			"errors":  result.Errors,
			"ignored": ignored,
		},
	})
}

func writeUploadError(ctx *gin.Context, err error) {
	ctx.JSON(200, gin.H{"code": 1, "message": err.Error(), "data": nil})
}

func uniqueBookDest(dir, name string) (string, error) {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if strings.HasSuffix(strings.ToLower(name), ".fb2.zip") {
		ext = ".fb2.zip"
		stem = name[:len(name)-len(ext)]
	}
	candidate := filepath.Join(dir, name)
	for i := 1; ; i++ {
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate, nil
		} else if err != nil {
			return "", err
		}
		candidate = filepath.Join(dir, stem+" ("+strconv.Itoa(i)+")"+ext)
	}
}

func saveUploadedFile(fh *multipart.FileHeader, dest string) error {
	src, err := fh.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".upload-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		_ = tmp.Close()
		if !ok {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := io.Copy(tmp, src); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		return err
	}
	ok = true
	return nil
}
