package service

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"izumi/internal/handler"
	"izumi/model"

	zaplog "github.com/dokidokikoi/go-common/log/zap"
	meta "github.com/dokidokikoi/go-common/meta/option"
	"go.uber.org/zap"
	"gorm.io/gorm/clause"
)

// UpdateMetadata 修改漫画的元数据（不影响本地文件字段与阅读进度），并同步写回 OPF。
func (s *comicSrv) UpdateMetadata(ctx context.Context, comicID uint, req handler.ComicUpdateReq) (*handler.ComicVo, error) {
	c, err := s.store.Comic().Get(ctx, &model.Comic{ID: comicID}, &meta.GetOption{Preload: []string{"Tags"}})
	if err != nil {
		return nil, err
	}

	updated := *c
	updated.Tags = nil
	if req.Name != nil {
		updated.Name = strings.TrimSpace(*req.Name)
	}
	if req.Alias != nil {
		updated.Alias = normalizeComicAliases(*req.Alias, updated.Name)
	}
	if req.Type != nil {
		updated.Type = strings.TrimSpace(*req.Type)
	}
	if req.Language != nil {
		updated.Language = strings.TrimSpace(*req.Language)
	}
	if req.Series != nil {
		updated.Series = strings.TrimSpace(*req.Series)
	}
	if req.IssueDate != nil {
		t, perr := parseComicDate(*req.IssueDate)
		if perr != nil {
			return nil, perr
		}
		updated.IssueDate = t
	}
	if req.Story != nil {
		updated.Story = strings.TrimSpace(*req.Story)
	}
	if req.Uploader != nil {
		updated.Uploader = strings.TrimSpace(*req.Uploader)
	}
	if req.Rating != nil {
		rating := *req.Rating
		if math.IsNaN(rating) || rating < 0 {
			rating = 0
		} else if rating > 10 {
			rating = 10
		}
		updated.Rating = rating
	}
	if req.Favorites != nil {
		favorites := *req.Favorites
		if favorites < 0 {
			favorites = 0
		}
		updated.Favorites = favorites
	}
	if req.Links != nil {
		links := make([]model.Link, 0, len(*req.Links))
		seen := map[string]struct{}{}
		for _, l := range *req.Links {
			l.Name = strings.TrimSpace(l.Name)
			l.Url = strings.TrimSpace(l.Url)
			if l.Url == "" {
				continue
			}
			if _, ok := seen[l.Url]; ok {
				continue
			}
			seen[l.Url] = struct{}{}
			if l.Name == "" {
				l.Name = l.Url
			}
			links = append(links, l)
		}
		updated.Links = links
	}

	var resolved []*model.Tag
	if req.Tags != nil {
		tagSvc := NewTag(s.store)
		resolved = make([]*model.Tag, 0, len(*req.Tags))
		seenKeys := make(map[string]struct{}, len(*req.Tags))
		seenIDs := make(map[uint]struct{}, len(*req.Tags))
		for i := range *req.Tags {
			t := &(*req.Tags)[i]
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
	}

	tx := s.store.Transaction().Begin()
	if err := tx.Comic().Update(ctx, &updated, &meta.UpdateOption{Omit: []string{clause.Associations}}); err != nil {
		_ = tx.Transaction().Rollback()
		return nil, err
	}
	if req.Tags != nil {
		if err := tx.ComicTag().Delete(ctx, &model.ComicTag{ComicID: comicID}, nil); err != nil {
			_ = tx.Transaction().Rollback()
			return nil, err
		}
		if len(resolved) > 0 {
			joins := make([]*model.ComicTag, 0, len(resolved))
			for _, t := range resolved {
				joins = append(joins, &model.ComicTag{ComicID: comicID, TagID: t.ID})
			}
			if err := tx.ComicTag().Creates(ctx, joins, nil); err != nil {
				_ = tx.Transaction().Rollback()
				return nil, err
			}
		}
	}
	if err := tx.Transaction().Commit(); err != nil {
		return nil, err
	}

	saved, err := s.store.Comic().Get(ctx, &model.Comic{ID: comicID}, &meta.GetOption{Preload: []string{"Tags"}})
	if err != nil {
		return nil, err
	}
	if err := s.writeComicOPF(saved); err != nil {
		zaplog.L().With(zap.Uint("comic_id", saved.ID), zap.String("path", saved.Path), zap.Error(err)).Error("write comic opf")
	}
	vo := handler.Comic2Vo(*saved)
	return &vo, nil
}

func normalizeComicAliases(aliases []string, name string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(aliases))
	for _, alias := range aliases {
		alias = strings.TrimSpace(alias)
		if alias == "" || strings.EqualFold(alias, strings.TrimSpace(name)) {
			continue
		}
		key := strings.ToLower(alias)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, alias)
	}
	return out
}

func parseComicDate(raw string) (time.Time, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return time.Time{}, nil
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
		"2006-01-02",
	} {
		if t, err := time.Parse(layout, value); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("无效的日期格式: %s", raw)
}
