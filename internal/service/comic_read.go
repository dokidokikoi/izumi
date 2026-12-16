package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"izumi/config"
	comicpkg "izumi/internal/comic"
	"izumi/internal/handler"
	"izumi/model"

	meta "github.com/dokidokikoi/go-common/meta/option"
	"gorm.io/gorm/clause"
)

// ComicPage 是阅读接口返回的单页信息。index 从 0 开始。
type ComicPage struct {
	Index       int    `json:"index"`
	Name        string `json:"name"`
	Size        uint64 `json:"size"`
	ContentType string `json:"content_type"`
	// URL 是 nginx 部署下的可直接访问地址（/api/ 前缀）。
	URL string `json:"url"`
}

// ComicPageContent 是单页图片的二进制内容及响应头信息。
type ComicPageContent struct {
	Data        []byte
	Name        string
	ContentType string
	ETag        string
	ModTime     time.Time
}

func (s *comicSrv) getComicByID(ctx context.Context, id uint) (*model.Comic, error) {
	return s.store.Comic().Get(ctx, &model.Comic{ID: id}, nil)
}

func (s *comicSrv) Pages(ctx context.Context, comicID uint) ([]ComicPage, error) {
	c, err := s.getComicByID(ctx, comicID)
	if err != nil {
		return nil, err
	}
	list, err := comicpkg.ListPages(c.Path)
	if err != nil {
		return nil, err
	}
	pages := make([]ComicPage, 0, len(list))
	for _, p := range list {
		pages = append(pages, ComicPage{
			Index:       p.Index,
			Name:        p.Name,
			Size:        p.Size,
			ContentType: comicpkg.ContentTypeOf(p.Name),
			URL:         fmt.Sprintf("/api/comic/read/%d/page/%d", c.ID, p.Index),
		})
	}
	return pages, nil
}

func (s *comicSrv) Page(ctx context.Context, comicID uint, index int, quality string) (*ComicPageContent, error) {
	c, err := s.getComicByID(ctx, comicID)
	if err != nil {
		return nil, err
	}
	data, page, err := comicpkg.ReadPageWithQuality(c.Path, index, quality)
	if err != nil {
		return nil, err
	}
	return &ComicPageContent{
		Data:        data,
		Name:        page.Name,
		ContentType: comicpkg.ContentTypeOf(page.Name),
		ETag:        fmt.Sprintf(`"%s-%d-%08x-%d"`, c.PathHash, index, page.CRC32, page.Size),
		ModTime:     page.Modified,
	}, nil
}

func (s *comicSrv) CoverPath(ctx context.Context, comicID uint) (string, error) {
	c, err := s.getComicByID(ctx, comicID)
	if err != nil {
		return "", err
	}
	if c.Cover == "" {
		return "", os.ErrNotExist
	}
	path := filepath.Join(config.DataDir, filepath.Base(c.Cover))
	stat, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if stat.IsDir() {
		return "", os.ErrNotExist
	}
	return path, nil
}

func (s *comicSrv) ArchivePath(ctx context.Context, comicID uint) (string, string, error) {
	c, err := s.getComicByID(ctx, comicID)
	if err != nil {
		return "", "", err
	}
	path := filepath.Clean(c.Path)
	if !comicpkg.IsArchive(path) {
		return "", "", os.ErrNotExist
	}
	stat, err := os.Stat(path)
	if err != nil {
		return "", "", err
	}
	if stat.IsDir() {
		return "", "", os.ErrNotExist
	}
	return path, filepath.Base(path), nil
}

// UpdateProgress 保存阅读进度。page 为 0-based 页码。
func (s *comicSrv) UpdateProgress(ctx context.Context, comicID uint, page int) (*handler.ComicVo, error) {
	c, err := s.getComicByID(ctx, comicID)
	if err != nil {
		return nil, err
	}
	if page < 0 {
		return nil, fmt.Errorf("页码必须大于等于 0")
	}
	if c.PageCount <= 0 {
		return nil, fmt.Errorf("漫画没有可读页面")
	}
	if page >= c.PageCount {
		return nil, fmt.Errorf("页码 %d 超出范围 [0, %d)", page, c.PageCount)
	}
	now := time.Now()
	c.LastReadPage = page
	c.LastReadAt = &now
	if err := s.store.Comic().Update(ctx, c, &meta.UpdateOption{Omit: []string{clause.Associations}}); err != nil {
		return nil, err
	}
	saved, err := s.store.Comic().Get(ctx, &model.Comic{ID: c.ID}, &meta.GetOption{Preload: []string{"Tags"}})
	if err != nil {
		return nil, err
	}
	vo := handler.Comic2Vo(*saved)
	return &vo, nil
}
