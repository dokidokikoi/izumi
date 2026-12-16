package service

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"izumi/internal/handler"
	"izumi/model"
	"izumi/scraper"

	zaplog "github.com/dokidokikoi/go-common/log/zap"
	meta "github.com/dokidokikoi/go-common/meta/option"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// MergeAndPersist 合并手动选择的数据源条目并写回该压缩包对应的 Comic 记录。
func (s *comicSrv) MergeAndPersist(ctx context.Context, path string, comicID uint, items []scraper.ComicItem) (*handler.ComicVo, error) {
	if len(items) == 0 {
		return nil, errors.New("没有可合并的刮削结果")
	}

	var (
		c   *model.Comic
		err error
	)
	if comicID != 0 {
		c, err = s.store.Comic().Get(ctx, &model.Comic{ID: comicID}, &meta.GetOption{Preload: []string{"Tags"}})
	} else {
		if strings.TrimSpace(path) == "" {
			return nil, errors.New("path 与 comic_id 至少提供一个")
		}
		abs, aerr := filepath.Abs(filepath.Clean(path))
		if aerr != nil {
			return nil, aerr
		}
		c, err = s.store.Comic().Get(ctx, &model.Comic{PathHash: comicPathHash(abs)}, &meta.GetOption{Preload: []string{"Tags"}})
	}
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("漫画尚未扫描入库，请先执行 /comic/load/all")
		}
		return nil, err
	}
	if path != "" {
		abs, aerr := filepath.Abs(filepath.Clean(path))
		if aerr != nil {
			return nil, aerr
		}
		if c.PathHash != comicPathHash(abs) {
			return nil, errors.New("path 与 comic_id 不匹配")
		}
	}

	merged, tags := mergeComic(c, items)

	tagSvc := NewTag(s.store)
	resolved := make([]*model.Tag, 0, len(tags))
	seenKeys := make(map[string]struct{}, len(tags))
	seenIDs := make(map[uint]struct{}, len(tags))
	for _, t := range tags {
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
	merged.Tags = resolved

	tx := s.store.Transaction().Begin()
	if err := tx.Comic().Update(ctx, merged, &meta.UpdateOption{Omit: []string{clause.Associations}}); err != nil {
		_ = tx.Transaction().Rollback()
		return nil, err
	}
	if err := tx.ComicTag().Delete(ctx, &model.ComicTag{ComicID: merged.ID}, nil); err != nil {
		_ = tx.Transaction().Rollback()
		return nil, err
	}
	if len(resolved) > 0 {
		joins := make([]*model.ComicTag, 0, len(resolved))
		for _, t := range resolved {
			joins = append(joins, &model.ComicTag{ComicID: merged.ID, TagID: t.ID})
		}
		if err := tx.ComicTag().Creates(ctx, joins, nil); err != nil {
			_ = tx.Transaction().Rollback()
			return nil, err
		}
	}
	if err := tx.Transaction().Commit(); err != nil {
		return nil, err
	}

	saved, err := s.store.Comic().Get(ctx, &model.Comic{ID: merged.ID}, &meta.GetOption{Preload: []string{"Tags"}})
	if err != nil {
		return nil, err
	}
	if err := s.writeComicOPF(saved); err != nil {
		zaplog.L().With(zap.Uint("comic_id", saved.ID), zap.String("path", saved.Path), zap.Error(err)).Error("write comic opf")
	}
	vo := handler.Comic2Vo(*saved)
	return &vo, nil
}

// mergeComic 按请求顺序合并数据源条目。第一个成功条目是基准源；
// 本地文件信息（Path/Size/PageCount/Cover）永不从数据源覆盖。
// 漫画名称始终使用本地压缩包文件名（去扩展名）；
// 其余刮削数据（别名、来源 ID、标签、链接、简介、评分等）每次刮削都全量覆盖。
func mergeComic(existing *model.Comic, items []scraper.ComicItem) (*model.Comic, []*model.Tag) {
	c := *existing
	c.Tags = nil

	oldName := strings.TrimSpace(c.Name)
	localName := strings.TrimSpace(comicStem(c.Path))
	if localName == "" {
		localName = strings.TrimSpace(comicStem(c.FileName))
	}
	if localName != "" {
		c.Name = localName
	} else if oldName != "" {
		c.Name = oldName
	}

	// aliases：仅保留本次刮削各源的标题/别名，忽略大小写去重，并排除最终标题（文件名）。
	aliasSeen := map[string]struct{}{}
	aliases := make([]string, 0, len(items)*2)
	addAlias := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || strings.EqualFold(s, c.Name) {
			return
		}
		key := strings.ToLower(s)
		if _, ok := aliasSeen[key]; ok {
			return
		}
		aliasSeen[key] = struct{}{}
		aliases = append(aliases, s)
	}
	for i := range items {
		addAlias(items[i].Name)
		for _, a := range items[i].Alias {
			addAlias(a)
		}
	}
	c.Alias = aliases

	// RelIDs：仅保留本次刮削各源，去重；有真实来源 ID 时移除 custom。
	relSeen := map[string]struct{}{}
	relIDs := make([]string, 0, len(items))
	addRel := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		if _, ok := relSeen[s]; ok {
			return
		}
		relSeen[s] = struct{}{}
		relIDs = append(relIDs, s)
	}
	for i := range items {
		for _, r := range items[i].RelIDs {
			addRel(r)
		}
	}
	hasRealRel := false
	for _, r := range relIDs {
		if !strings.HasPrefix(r, model.REL_ID_CUSTOM+":") {
			hasRealRel = true
			break
		}
	}
	if hasRealRel {
		filtered := relIDs[:0]
		for _, r := range relIDs {
			if !strings.HasPrefix(r, model.REL_ID_CUSTOM+":") {
				filtered = append(filtered, r)
			}
		}
		relIDs = filtered
	}
	c.RelIDs = relIDs

	c.Type = strings.TrimSpace(firstItemString(items, func(i *scraper.ComicItem) string { return i.Type }))
	if v := firstItemString(items, func(i *scraper.ComicItem) string { return i.Language }); v != "" {
		c.Language = scraper.LanguageCode(v)
	} else {
		c.Language = ""
	}
	c.Series = strings.TrimSpace(firstItemString(items, func(i *scraper.ComicItem) string { return i.Series }))
	c.IssueDate = time.Time{}
	for i := range items {
		if !items[i].IssueDate.IsZero() {
			c.IssueDate = items[i].IssueDate
			break
		}
	}
	c.Story = firstItemString(items, func(i *scraper.ComicItem) string { return i.Story })
	c.Uploader = strings.TrimSpace(firstItemString(items, func(i *scraper.ComicItem) string { return i.Uploader }))
	c.Rating = 0
	c.Favorites = 0
	for i := range items {
		if items[i].Rating > c.Rating {
			c.Rating = items[i].Rating
		}
		if items[i].Favorites > c.Favorites {
			c.Favorites = items[i].Favorites
		}
	}

	// 标签：仅保留本次刮削结果，按 NS+Key 去重。
	tagSeen := map[string]struct{}{}
	totalTags := 0
	for i := range items {
		totalTags += len(items[i].Tags)
	}
	tags := make([]*model.Tag, 0, totalTags)
	addTag := func(t *model.Tag) {
		t = normalizeComicTag(t)
		if t == nil {
			return
		}
		key := t.NS + ":" + t.Key
		if _, ok := tagSeen[key]; ok {
			return
		}
		tagSeen[key] = struct{}{}
		tags = append(tags, t)
	}
	for i := range items {
		for _, t := range items[i].Tags {
			addTag(t)
		}
	}

	// 链接：仅保留本次刮削结果，按 URL 去重。
	linkSeen := map[string]struct{}{}
	totalLinks := 0
	for i := range items {
		totalLinks += len(items[i].Links)
	}
	links := make([]model.Link, 0, totalLinks)
	addLink := func(l model.Link) {
		l.Url = strings.TrimSpace(l.Url)
		if l.Url == "" {
			return
		}
		if _, ok := linkSeen[l.Url]; ok {
			return
		}
		linkSeen[l.Url] = struct{}{}
		links = append(links, l)
	}
	for i := range items {
		for _, l := range items[i].Links {
			addLink(l)
		}
	}
	c.Links = links
	c.OtherInfo = mergeComicOtherInfo(c.OtherInfo, items)

	now := time.Now()
	c.ScrapedAt = &now
	c.Scraped = true
	// 本地字段显式保持不变：Path/PathHash/FileName/Format/Size/PageCount/ModTime/Cover/UUID。
	return &c, tags
}

func firstItemString(items []scraper.ComicItem, f func(*scraper.ComicItem) string) string {
	for i := range items {
		if v := strings.TrimSpace(f(&items[i])); v != "" {
			return v
		}
	}
	return ""
}

func normalizeComicTag(t *model.Tag) *model.Tag {
	if t == nil || t.NS == model.NS_LANUGAGE {
		return nil
	}
	nt := &model.Tag{NS: t.NS, Key: t.Key, Name: strings.TrimSpace(t.Name), Intro: t.Intro}
	if nt.NS == "" {
		nt.NS = model.NS_OTHER
	}
	if nt.Key == "" {
		nt.Key = scraper.TagKey(nt.Name)
	}
	if nt.Name == "" {
		nt.Name = strings.ReplaceAll(nt.Key, "_", " ")
	}
	if nt.Key == "" && nt.Name == "" {
		return nil
	}
	return nt
}

// mergeComicOtherInfo 全量重建来源原始信息：只保存本次刮削各源的 sources.<scraper>，
// 同时记录首个来源封面与来源页数，不保留上一次刮削的旧数据。
func mergeComicOtherInfo(_ string, items []scraper.ComicItem) string {
	m := map[string]any{}
	sources := map[string]any{}
	sourceCover := ""
	sourcePageCount := 0
	for i := range items {
		it := &items[i]
		var raw any = it.OtherInfo
		if strings.TrimSpace(it.OtherInfo) != "" {
			var parsed any
			if err := json.Unmarshal([]byte(it.OtherInfo), &parsed); err == nil {
				raw = parsed
			}
		}
		if it.ScraperName != "" {
			sources[it.ScraperName] = raw
		}
		if sourceCover == "" && strings.TrimSpace(it.Cover) != "" {
			sourceCover = it.Cover
		}
		if sourcePageCount == 0 && it.PageCount > 0 {
			sourcePageCount = it.PageCount
		}
	}
	if len(sources) > 0 {
		m["sources"] = sources
	}
	if sourceCover != "" {
		m["source_cover"] = sourceCover
	}
	if sourcePageCount > 0 {
		m["source_page_count"] = sourcePageCount
	}
	b, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	return string(b)
}
