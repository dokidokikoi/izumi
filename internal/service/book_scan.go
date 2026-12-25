package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"izumi/config"
	"izumi/internal/book"
	"izumi/internal/comic"
	"izumi/model"

	zaplog "github.com/dokidokikoi/go-common/log/zap"
	"github.com/dokidokikoi/go-common/tools"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// BookFile 是扫描到的书籍文件及其所属书库（分类）根目录。
type BookFile struct {
	Path        string `json:"path"`
	LibraryPath string `json:"library_path"`
}

// BookScanResult 是扫描结果摘要（同时用于任务 result 与上传响应）。
type BookScanResult struct {
	Total   int      `json:"total"`
	Created int      `json:"created"`
	Updated int      `json:"updated"`
	Skipped int      `json:"skipped"`
	Failed  int      `json:"failed"`
	Errors  []string `json:"errors,omitempty"`
}

const maxBookScanErrors = 50

func bookPathWithin(filePath, root string) bool {
	rel, err := filepath.Rel(root, filePath)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func resolveBookLibraryPath(filePath string, roots []string, fallback string) string {
	best := ""
	for _, root := range roots {
		if bookPathWithin(filePath, root) && len(root) > len(best) {
			best = root
		}
	}
	if best == "" {
		return fallback
	}
	return best
}

// CollectBooks 从书籍库根目录递归收集受支持的书籍文件，每个根目录是一个分类。
func (s *bookSrv) CollectBooks(roots []string) ([]BookFile, error) {
	return s.collectBooks(roots, roots)
}

// CollectBooksFromPath 扫描单个书籍文件或目录（用于单本导入/上传后扫描）。
func (s *bookSrv) CollectBooksFromPath(path string, libraryRoots []string) ([]BookFile, error) {
	return s.collectBooks([]string{path}, libraryRoots)
}

func (s *bookSrv) collectBooks(scanPaths []string, libraryRoots []string) ([]BookFile, error) {
	roots := normalizeBookRoots(libraryRoots)
	var (
		files []BookFile
		errs  []error
	)
	seen := map[string]int{}
	add := func(path, libraryPath string) {
		if index, ok := seen[path]; ok {
			if len(libraryPath) > len(files[index].LibraryPath) {
				files[index].LibraryPath = libraryPath
			}
			return
		}
		seen[path] = len(files)
		files = append(files, BookFile{Path: path, LibraryPath: libraryPath})
	}

	var walk func(dir, fallbackLibrary string)
	walk = func(dir, fallbackLibrary string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			errs = append(errs, fmt.Errorf("read dir %q: %w", dir, err))
			return
		}
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, ".") || entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			full := filepath.Join(dir, name)
			if entry.IsDir() {
				walk(full, fallbackLibrary)
				continue
			}
			if !book.IsBookFile(name) {
				continue
			}
			add(full, resolveBookLibraryPath(full, roots, fallbackLibrary))
		}
	}

	for _, raw := range scanPaths {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		abs, err := filepath.Abs(filepath.Clean(raw))
		if err != nil {
			errs = append(errs, fmt.Errorf("resolve root %q: %w", raw, err))
			continue
		}
		stat, err := os.Stat(abs)
		if err != nil {
			errs = append(errs, fmt.Errorf("stat root %q: %w", abs, err))
			continue
		}
		if !stat.IsDir() {
			if book.IsBookFile(abs) {
				add(abs, resolveBookLibraryPath(abs, roots, filepath.Dir(abs)))
			}
			continue
		}
		walk(abs, abs)
	}
	sort.Slice(files, func(i, j int) bool {
		return comic.NaturalLess(files[i].Path, files[j].Path)
	})
	return files, errors.Join(errs...)
}

func bookCoverFileExists(cover string) bool {
	if strings.TrimSpace(cover) == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(config.DataDir, filepath.Base(cover)))
	return err == nil
}

func addBookScanError(result *BookScanResult, path string, err error) {
	if len(result.Errors) >= maxBookScanErrors {
		return
	}
	result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", path, err))
}

// Scan 解析书籍文件并写入/更新 Book 基础信息与封面。默认“待阅读”队列保持为空，由用户手动添加。
func (s *bookSrv) Scan(ctx context.Context, files []BookFile, progress func(done, total int)) (BookScanResult, error) {
	result := BookScanResult{Total: len(files)}
	if len(files) == 0 {
		return result, nil
	}
	existingList, err := s.store.Book().List(ctx, &model.Book{}, nil)
	if err != nil {
		return result, err
	}
	existing := make(map[string]*model.Book, len(existingList))
	for _, b := range existingList {
		existing[b.PathHash] = b
	}

	done := 0
	for _, file := range files {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		s.scanOneBook(ctx, file, existing, &result)
		done++
		if progress != nil {
			progress(done, len(files))
		}
	}
	return result, nil
}

func (s *bookSrv) scanOneBook(ctx context.Context, file BookFile, existing map[string]*model.Book, result *BookScanResult) {
	path := file.Path
	abs, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		result.Failed++
		addBookScanError(result, path, err)
		return
	}
	path = abs
	stat, err := os.Stat(path)
	if err != nil {
		result.Failed++
		addBookScanError(result, path, err)
		return
	}
	hash := bookPathHash(path)
	old := existing[hash]
	libPath := strings.TrimSpace(file.LibraryPath)
	if libPath == "" {
		libPath = filepath.Dir(path)
	}
	if lv, err := filepath.Abs(filepath.Clean(libPath)); err == nil {
		libPath = lv
	}
	base := filepath.Base(path)

	// 文件未变化时跳过解析。
	if old != nil && old.Size == stat.Size() && old.ModTime.Unix() == stat.ModTime().Unix() &&
		(old.Cover == "" || bookCoverFileExists(old.Cover)) {
		if old.LibraryPath != libPath {
			old.LibraryPath = libPath
			if err := s.store.Book().Save(ctx, old, nil); err != nil {
				result.Failed++
				addBookScanError(result, path, err)
				return
			}
		}
		result.Skipped++
		return
	}

	info, err := book.Inspect(path)
	if err != nil {
		result.Failed++
		addBookScanError(result, path, err)
		return
	}
	coverName := ""
	if len(info.CoverJPEG) > 0 {
		saved, serr := tools.SaveFileWithMd5Name(bytes.NewReader(info.CoverJPEG), config.DataDir, ".jpg")
		if serr != nil {
			zaplog.L().With(zap.String("path", path), zap.Error(serr)).Error("save book cover")
		} else {
			coverName = filepath.Base(saved)
		}
	}
	stem := book.Stem(path)

	if old == nil {
		title := strings.TrimSpace(info.Title)
		if title == "" {
			title = stem
		}
		b := &model.Book{
			UUID:        uuid.NewString(),
			Path:        path,
			PathHash:    hash,
			LibraryPath: libPath,
			FileName:    base,
			Format:      info.Format,
			Size:        info.Size,
			PageCount:   info.PageCount,
			ModTime:     stat.ModTime(),
			Title:       title,
			Author:      strings.TrimSpace(info.Author),
			Publisher:   strings.TrimSpace(info.Publisher),
			Language:    strings.TrimSpace(info.Language),
			ISBN:        strings.TrimSpace(info.ISBN),
			Description: strings.TrimSpace(info.Description),
			Cover:       coverName,
		}
		if err := s.store.Book().Create(ctx, b, nil); err != nil {
			result.Failed++
			addBookScanError(result, path, err)
			return
		}
		existing[hash] = b
		result.Created++
		return
	}

	old.Path = path
	old.PathHash = hash
	old.LibraryPath = libPath
	old.FileName = base
	old.Format = info.Format
	old.Size = info.Size
	old.PageCount = info.PageCount
	old.ModTime = stat.ModTime()
	if strings.TrimSpace(old.Title) == "" {
		if t := strings.TrimSpace(info.Title); t != "" {
			old.Title = t
		} else {
			old.Title = stem
		}
	}
	if strings.TrimSpace(old.Author) == "" {
		old.Author = strings.TrimSpace(info.Author)
	}
	if strings.TrimSpace(old.Publisher) == "" {
		old.Publisher = strings.TrimSpace(info.Publisher)
	}
	if strings.TrimSpace(old.Language) == "" {
		old.Language = strings.TrimSpace(info.Language)
	}
	if strings.TrimSpace(old.ISBN) == "" {
		old.ISBN = strings.TrimSpace(info.ISBN)
	}
	if strings.TrimSpace(old.Description) == "" {
		old.Description = strings.TrimSpace(info.Description)
	}
	if coverName != "" {
		old.Cover = coverName
	}
	if err := s.store.Book().Save(ctx, old, nil); err != nil {
		result.Failed++
		addBookScanError(result, path, err)
		return
	}
	result.Updated++
}
