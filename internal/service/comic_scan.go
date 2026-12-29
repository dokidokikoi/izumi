package service

import (
	"bytes"
	"context"
	"crypto/md5"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"izumi/config"
	"izumi/internal/comic"
	"izumi/model"

	zaplog "github.com/dokidokikoi/go-common/log/zap"
	meta "github.com/dokidokikoi/go-common/meta/option"
	"github.com/dokidokikoi/go-common/tools"
	"github.com/google/uuid"
	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"
	"gorm.io/gorm/clause"
)

const maxScanErrors = 50

// ComicArchive 是扫描到的压缩包及其所属漫画库（大分类）根目录。
type ComicArchive struct {
	Path        string `json:"path"`
	LibraryPath string `json:"library_path"`
}

// normalizeComicRoots 将路径列表转为去重后的绝对路径。
func normalizeComicRoots(paths []string) []string {
	seen := make(map[string]struct{}, len(paths))
	roots := make([]string, 0, len(paths))
	for _, raw := range paths {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		abs, err := filepath.Abs(filepath.Clean(raw))
		if err != nil {
			continue
		}
		if _, ok := seen[abs]; ok {
			continue
		}
		seen[abs] = struct{}{}
		roots = append(roots, abs)
	}
	return roots
}

func pathWithin(filePath, root string) bool {
	rel, err := filepath.Rel(root, filePath)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// resolveLibraryPath 返回包含 filePath 的最深库根目录，找不到时使用 fallback。
func resolveLibraryPath(filePath string, roots []string, fallback string) string {
	best := ""
	for _, root := range roots {
		if pathWithin(filePath, root) && len(root) > len(best) {
			best = root
		}
	}
	if best == "" {
		return fallback
	}
	return best
}

// CollectArchives 从漫画库根目录递归收集 ZIP/CBZ，每个给定根目录即一个分类。
func (s *comicSrv) CollectArchives(roots []string) ([]ComicArchive, error) {
	return s.collectArchives(roots, roots)
}

// CollectArchivesFromPath 扫描单个压缩包或目录，并按已配置的库根目录归属分类；
// 不在任何已配置库根下时，以该目录（或压缩包所在目录）作为分类。
func (s *comicSrv) CollectArchivesFromPath(path string, libraryRoots []string) ([]ComicArchive, error) {
	return s.collectArchives([]string{path}, libraryRoots)
}

func (s *comicSrv) collectArchives(scanPaths []string, libraryRoots []string) ([]ComicArchive, error) {
	roots := normalizeComicRoots(libraryRoots)
	var (
		archives []ComicArchive
		errs     []error
	)
	seen := map[string]int{}
	add := func(path, libraryPath string) {
		if index, ok := seen[path]; ok {
			// 根目录嵌套时取更深的分类
			if len(libraryPath) > len(archives[index].LibraryPath) {
				archives[index].LibraryPath = libraryPath
			}
			return
		}
		seen[path] = len(archives)
		archives = append(archives, ComicArchive{Path: path, LibraryPath: libraryPath})
	}

	var walk func(dir string, fallbackLibrary string)
	walk = func(dir string, fallbackLibrary string) {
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
			if !comic.IsArchive(name) {
				continue
			}
			add(full, resolveLibraryPath(full, roots, fallbackLibrary))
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
			if comic.IsArchive(abs) {
				add(abs, resolveLibraryPath(abs, roots, filepath.Dir(abs)))
			}
			continue
		}
		walk(abs, abs)
	}
	sort.Slice(archives, func(i, j int) bool {
		return comic.NaturalLess(archives[i].Path, archives[j].Path)
	})
	return archives, errors.Join(errs...)
}

type scanOutcome struct {
	archive     ComicArchive
	path        string
	libraryPath string
	stat        os.FileInfo
	info        *comic.ArchiveInfo
	err         error
	skip        bool
	existing    *model.Comic
}

// Scan 解析压缩包并写入/更新 Comic 基础信息、所属分类、封面与 sidecar。
// 数据库中对应路径已不存在的漫画记录会一并删除。
func (s *comicSrv) Scan(ctx context.Context, archives []ComicArchive, progress func(done, total int)) (ComicScanResult, error) {
	result := ComicScanResult{Total: len(archives)}

	existingList, err := s.store.Comic().List(ctx, &model.Comic{}, nil)
	if err != nil {
		return result, err
	}
	existing := make(map[string]*model.Comic, len(existingList))
	for _, c := range existingList {
		if _, statErr := os.Stat(c.Path); errors.Is(statErr, os.ErrNotExist) {
			if delErr := s.deleteComic(ctx, c.ID); delErr != nil {
				zaplog.L().With(zap.Uint("comic_id", c.ID), zap.String("path", c.Path), zap.Error(delErr)).Error("delete comic with missing path")
				result.Failed++
				addScanError(&result, c.Path, delErr)
			} else {
				result.Deleted++
			}
			continue
		}
		existing[c.PathHash] = c
	}

	if len(archives) == 0 {
		return result, nil
	}

	cfg := config.GetComicConfig()
	coverOpts := comic.CoverOptions{MaxWidth: cfg.Cover.MaxWidth, JPEGQuality: cfg.Cover.JPEGQuality}

	group, _ := errgroup.WithContext(ctx)
	group.SetLimit(cfg.Scan.Concurrency)
	results := make(chan scanOutcome)
	// 生产者协程负责启动 worker 并在全部结束后关闭结果通道；
	// 当前协程立即开始消费，避免“worker 阻塞在发送、生产者阻塞在信号量”的死锁。
	go func() {
		for _, archive := range archives {
			archive := archive
			group.Go(func() error {
				results <- inspectArchive(archive, existing[comicPathHash(archive.Path)], coverOpts)
				return nil
			})
		}
		_ = group.Wait()
		close(results)
	}()

	done := 0
	for out := range results {
		if out.err != nil {
			result.Failed++
			addScanError(&result, out.path, out.err)
		} else {
			s.applyScanOutcome(ctx, out, &result)
		}
		done++
		if progress != nil {
			progress(done, len(archives))
		}
	}
	return result, nil
}

func inspectArchive(archive ComicArchive, existing *model.Comic, coverOpts comic.CoverOptions) scanOutcome {
	path := archive.Path
	out := scanOutcome{archive: archive, path: path, libraryPath: archive.LibraryPath, existing: existing}
	stat, err := os.Stat(path)
	if err != nil {
		out.err = err
		return out
	}
	out.stat = stat
	// 文件未变化时跳过 ZIP 解析，但仍确保 sidecar/OPF 存在。
	// 注意数据库时间精度通常为微秒，不能直接 time.Time.Equal。
	if existing != nil && comicCoverFileExists(existing.Cover) &&
		existing.Size == stat.Size() && existing.ModTime.Unix() == stat.ModTime().Unix() {
		out.skip = true
		return out
	}
	info, err := comic.ProcessArchive(path, coverOpts)
	if err != nil {
		out.err = err
		return out
	}
	out.info = info
	return out
}

func (s *comicSrv) applyScanOutcome(ctx context.Context, out scanOutcome, result *ComicScanResult) {
	path := out.path
	base := filepath.Base(path)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	hash := comicPathHash(path)

	c := out.existing
	loadedOPF := false
	if out.skip {
		if c == nil {
			result.Failed++
			addScanError(result, path, errors.New("未变化的文件缺少数据库记录"))
			return
		}
		// 文件未变化也补全旧记录缺失的分类
		if out.libraryPath != "" && c.LibraryPath != out.libraryPath {
			c.LibraryPath = out.libraryPath
			if err := s.store.Comic().Update(ctx, c, &meta.UpdateOption{Omit: []string{clause.Associations}}); err != nil {
				result.Failed++
				addScanError(result, path, err)
				return
			}
		}
		result.Skipped++
	} else {
		coverName := ""
		if len(out.info.CoverJPEG) > 0 {
			saved, err := tools.SaveFileWithMd5Name(bytes.NewReader(out.info.CoverJPEG), config.DataDir, ".jpg")
			if err != nil {
				zaplog.L().With(zap.String("path", path), zap.Error(err)).Error("save comic cover")
			} else {
				coverName = filepath.Base(saved)
			}
		}

		if c == nil {
			c = &model.Comic{
				UUID:        uuid.NewString(),
				Path:        path,
				PathHash:    hash,
				LibraryPath: out.libraryPath,
				FileName:    base,
				Format:      out.info.Format,
				Size:        out.info.Size,
				PageCount:   out.info.PageCount,
				ModTime:     out.stat.ModTime(),
				Name:        stem,
				Cover:       coverName,
				Scraped:     false,
			}
			// 仅对数据库中尚不存在的漫画加载 OPF；已有记录不覆盖。
			var tags []*model.Tag
			if pkg, err := readComicOPFForArchive(path); err != nil {
				if !errors.Is(err, os.ErrNotExist) {
					zaplog.L().With(zap.String("path", path), zap.Error(err)).Error("read comic opf")
				}
			} else {
				tags = applyComicOPF(c, pkg)
				loadedOPF = true
				// OPF 中的 UUID 已被其它记录占用时退回新生成的 UUID，避免唯一索引冲突。
				if _, err := s.store.Comic().Get(ctx, &model.Comic{UUID: c.UUID}, nil); err == nil {
					c.UUID = uuid.NewString()
				}
			}
			resolved, err := s.resolveComicTags(ctx, tags)
			if err != nil {
				result.Failed++
				addScanError(result, path, err)
				return
			}
			if err := s.createComicWithTags(ctx, c, resolved); err != nil {
				result.Failed++
				addScanError(result, path, err)
				return
			}
			result.Created++
		} else {
			c.Path = path
			c.PathHash = hash
			c.LibraryPath = out.libraryPath
			c.FileName = base
			c.Format = out.info.Format
			c.Size = out.info.Size
			c.PageCount = out.info.PageCount
			c.ModTime = out.stat.ModTime()
			// 压缩包页数变化后，避免阅读进度越界。
			if c.PageCount > 0 && c.LastReadPage >= c.PageCount {
				c.LastReadPage = c.PageCount - 1
			}
			if c.PageCount == 0 {
				c.LastReadPage = 0
			}
			if coverName != "" {
				c.Cover = coverName
			}
			if !comicIsScraped(c) {
				if c.Name == "" {
					c.Name = stem
				}
				if coverName != "" {
					c.Cover = coverName
				}
			}
			if err := s.store.Comic().Update(ctx, c, &meta.UpdateOption{Omit: []string{clause.Associations}}); err != nil {
				result.Failed++
				addScanError(result, path, err)
				return
			}
			result.Updated++
		}
	}

	if err := s.ensureComicSidecars(c); err != nil {
		addScanError(result, path, err)
	}
	if !comicIsScraped(c) {
		if err := s.writeComicOPF(c); err != nil {
			addScanError(result, path, err)
		}
	} else if !loadedOPF && (!out.skip || !comicOPFExists(c)) {
		// 已刮削漫画：若本地文件信息变化或 OPF 丢失，从 DB 重建完整 OPF。
		if err := s.WriteOPF(ctx, c.ID); err != nil {
			addScanError(result, path, err)
		}
	}
}

// resolveComicTags 解析标签到数据库（必要时创建），并按 NS+Key / ID 去重。
func (s *comicSrv) resolveComicTags(ctx context.Context, tags []*model.Tag) ([]*model.Tag, error) {
	if len(tags) == 0 {
		return nil, nil
	}
	tagSvc := NewTag(s.store)
	resolved := make([]*model.Tag, 0, len(tags))
	seenKeys := make(map[string]struct{}, len(tags))
	seenIDs := make(map[uint]struct{}, len(tags))
	for _, t := range tags {
		if t == nil {
			continue
		}
		key := t.NS + ":" + t.Key
		if _, ok := seenKeys[key]; ok {
			continue
		}
		seenKeys[key] = struct{}{}
		if err := tagSvc.CreateL(ctx, t); err != nil {
			return nil, err
		}
		if t.ID != 0 {
			if _, ok := seenIDs[t.ID]; ok {
				continue
			}
			seenIDs[t.ID] = struct{}{}
		}
		resolved = append(resolved, t)
	}
	return resolved, nil
}

// createComicWithTags 在同一事务中创建漫画记录与标签关联。
func (s *comicSrv) createComicWithTags(ctx context.Context, c *model.Comic, tags []*model.Tag) error {
	tx := s.store.Transaction().Begin()
	if err := tx.Comic().Create(ctx, c, &meta.CreateOption{Omit: []string{clause.Associations}}); err != nil {
		_ = tx.Transaction().Rollback()
		return err
	}
	if len(tags) > 0 {
		joins := make([]*model.ComicTag, 0, len(tags))
		for _, t := range tags {
			joins = append(joins, &model.ComicTag{ComicID: c.ID, TagID: t.ID})
		}
		if err := tx.ComicTag().Creates(ctx, joins, nil); err != nil {
			_ = tx.Transaction().Rollback()
			return err
		}
	}
	return tx.Transaction().Commit()
}

// deleteComic 删除漫画记录及其标签关联。
func (s *comicSrv) deleteComic(ctx context.Context, id uint) error {
	tx := s.store.Transaction().Begin()
	if err := tx.ComicTag().Delete(ctx, &model.ComicTag{ComicID: id}, nil); err != nil {
		_ = tx.Transaction().Rollback()
		return err
	}
	if err := tx.Comic().Delete(ctx, &model.Comic{ID: id}, nil); err != nil {
		_ = tx.Transaction().Rollback()
		return err
	}
	return tx.Transaction().Commit()
}

func addScanError(result *ComicScanResult, path string, err error) {
	if len(result.Errors) >= maxScanErrors {
		return
	}
	result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", path, err))
}

func comicPathHash(path string) string {
	return fmt.Sprintf("%x", md5.Sum([]byte(path)))
}

func comicCoverFileExists(cover string) bool {
	if strings.TrimSpace(cover) == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(config.DataDir, filepath.Base(cover)))
	return err == nil
}
