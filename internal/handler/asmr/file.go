package asmr

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"izumi/db"
	"izumi/model"

	"github.com/gin-gonic/gin"
)

// File streams a file located under an ASMRWork's local directory.
// GET /asmr/work/:workId/file?path=<relative path inside work.Path>
// It supports HTTP Range requests so audio players can seek.
func (h Handler) File(ctx *gin.Context) {
	workID, err := strconv.ParseUint(ctx.Param("workId"), 10, 32)
	if err != nil {
		ctx.Status(http.StatusBadRequest)
		return
	}

	work, err := db.GetStore().AsmrWork().Get(ctx.Request.Context(), &model.ASMRWork{ID: uint(workID)}, nil)
	if err != nil || work == nil || work.Path == "" {
		ctx.Status(http.StatusNotFound)
		return
	}

	target, err := resolveWorkFile(work.Path, ctx.Query("path"))
	if err != nil {
		ctx.Status(http.StatusNotFound)
		return
	}

	f, err := os.Open(target)
	if err != nil {
		ctx.Status(http.StatusNotFound)
		return
	}
	defer f.Close()

	stat, err := f.Stat()
	if err != nil || stat.IsDir() {
		ctx.Status(http.StatusNotFound)
		return
	}

	if contentType := workFileContentType(target); contentType != "" {
		ctx.Header("Content-Type", contentType)
	}
	ctx.Header("Cache-Control", "private, max-age=3600")
	http.ServeContent(ctx.Writer, ctx.Request, stat.Name(), stat.ModTime(), f)
}

// resolveWorkFile resolves a relative path inside root and rejects traversal
// attempts, including paths that escape through symlinks.
func resolveWorkFile(root, relative string) (string, error) {
	if relative == "" || strings.ContainsRune(relative, 0) {
		return "", os.ErrInvalid
	}

	cleanRel := filepath.Clean(relative)
	if cleanRel == "." || cleanRel == ".." ||
		filepath.IsAbs(cleanRel) ||
		strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) {
		return "", os.ErrPermission
	}

	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	targetAbs := filepath.Join(rootAbs, cleanRel)
	if !isWithin(rootAbs, targetAbs) {
		return "", os.ErrPermission
	}

	rootEval, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return "", err
	}
	targetEval, err := filepath.EvalSymlinks(targetAbs)
	if err != nil {
		return "", err
	}
	if !isWithin(rootEval, targetEval) {
		return "", os.ErrPermission
	}

	return targetEval, nil
}

func isWithin(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func workFileContentType(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".wav":
		return "audio/wav"
	case ".mp3":
		return "audio/mpeg"
	case ".ogg", ".opus":
		return "audio/ogg"
	case ".flac":
		return "audio/flac"
	case ".m4a", ".aac":
		return "audio/mp4"
	case ".mp4":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mkv":
		return "video/x-matroska"
	case ".vtt":
		return "text/vtt; charset=utf-8"
	case ".srt", ".ass", ".ssa":
		return "text/plain; charset=utf-8"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	}
	return ""
}
