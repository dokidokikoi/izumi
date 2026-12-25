package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"izumi/internal/handler"
	"izumi/model"
	"izumi/scraper"
	"izumi/scraper/event"

	zaplog "github.com/dokidokikoi/go-common/log/zap"
	meta "github.com/dokidokikoi/go-common/meta/option"
	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"
)

const gameRescrapeConcurrency = 6

type gameScrapeResult struct {
	item *scraper.GameItem
	err  string
}

// Rescrape 使用指定刮削对象或游戏相关链接重新抓取并更新现有游戏。
func (gsrv *game) Rescrape(ctx context.Context, gameID uint, req handler.GameRescrapeReq) (*handler.GameVo, error) {
	existing, err := gsrv.store.Game().Get(ctx, &model.Game{ID: gameID}, &meta.GetOption{
		Preload: []string{"Tags", "Category", "Series", "Brands"},
	})
	if err != nil {
		return nil, err
	}

	targets := resolveGameRescrapeTargets(existing, req)
	if len(targets) == 0 {
		return nil, errors.New("当前游戏没有可用于刮削的相关链接，请先在相关链接中添加来源链接")
	}

	items, failures := fetchGameScrapeItems(targets)
	if len(items) == 0 {
		msg := "刮削失败"
		if len(failures) > 0 {
			msg += "：" + strings.Join(failures, "；")
		}
		return nil, errors.New(msg)
	}
	if len(failures) > 0 {
		zaplog.From(ctx).With(zap.Strings("failures", failures)).Warn("partial game rescrape failures")
	}

	itemM := make(map[string][]scraper.GameItem, len(items))
	for _, item := range items {
		itemM[item.ScraperName] = append(itemM[item.ScraperName], item)
	}
	gVo, ok := MergeScrapResults(itemM)
	if !ok {
		return nil, errors.New("刮削结果合并失败")
	}

	mergeExistingGameState(&gVo, *existing)

	if err := gsrv.SaveFiles(ctx, &gVo); err != nil {
		zaplog.From(ctx).With(zap.Uint("game_id", gameID), zap.Error(err)).Error("save rescrape files")
	}
	if err := gsrv.upsertFull(ctx, &gVo, nil, nil, gameID); err != nil {
		return nil, err
	}
	return gsrv.GetVOByID(ctx, gameID)
}

// resolveGameRescrapeTargets 将请求或游戏相关链接解析为合法的刮削目标。
func resolveGameRescrapeTargets(existing *model.Game, req handler.GameRescrapeReq) []model.ScrapObj {
	objs := make([]model.ScrapObj, 0)
	seen := make(map[string]struct{})
	add := func(name, rawURL string) {
		name = strings.TrimSpace(name)
		rawURL = strings.TrimSpace(rawURL)
		if name == "" || rawURL == "" {
			return
		}
		if target, ok := scraper.ResolveGameURL(rawURL); ok {
			name = target.Name
			rawURL = target.URL
		}
		if _, ok := event.GameScraperMap[name]; !ok {
			return
		}
		key := name + "\x00" + rawURL
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		objs = append(objs, model.ScrapObj{Name: name, Url: rawURL})
	}

	if len(req.Objs) > 0 {
		for _, obj := range req.Objs {
			add(obj.Name, obj.Url)
		}
		return objs
	}

	links := req.Links
	if len(links) == 0 && existing != nil {
		links = append([]model.Link(nil), existing.Links...)
	}
	for _, link := range links {
		if target, ok := scraper.ResolveGameURL(link.Url); ok {
			add(target.Name, target.URL)
		}
	}
	return objs
}

func fetchGameScrapeItems(targets []model.ScrapObj) ([]scraper.GameItem, []string) {
	results := make([]gameScrapeResult, len(targets))
	group := errgroup.Group{}
	group.SetLimit(gameRescrapeConcurrency)
	for i, target := range targets {
		i, target := i, target
		group.Go(func() error {
			s, ok := event.GameScraperMap[target.Name]
			if !ok {
				results[i].err = fmt.Sprintf("%s: 未注册的刮削源", target.Name)
				return nil
			}
			item, err := s.GetGameItem(target.Url)
			if err != nil {
				results[i].err = fmt.Sprintf("%s: %v", target.Name, err)
				return nil
			}
			if item == nil {
				results[i].err = fmt.Sprintf("%s: 未获取到数据", target.Name)
				return nil
			}
			if item.ScraperName == "" {
				item.ScraperName = s.GetName()
			}
			results[i].item = item
			return nil
		})
	}
	_ = group.Wait()

	items := make([]scraper.GameItem, 0, len(targets))
	failures := make([]string, 0)
	for _, res := range results {
		if res.item != nil {
			items = append(items, *res.item)
		} else if res.err != "" {
			failures = append(failures, res.err)
		}
	}
	return items, failures
}

// mergeExistingGameState 用现有游戏数据补全刮削结果中缺失的字段，避免重新刮削丢失原有信息。
func mergeExistingGameState(gVo *handler.GameVo, existing model.Game) {
	if strings.TrimSpace(gVo.Name) == "" {
		gVo.Name = existing.Name
	}
	if strings.TrimSpace(gVo.Story) == "" {
		gVo.Story = existing.Story
	}
	if strings.TrimSpace(gVo.OtherInfo) == "" {
		gVo.OtherInfo = existing.OtherInfo
	}
	if strings.TrimSpace(gVo.Price) == "" {
		gVo.Price = existing.Price
	}
	if gVo.IssueDate.IsZero() {
		gVo.IssueDate = existing.IssueDate
	}
	if strings.TrimSpace(gVo.Cover) == "" {
		gVo.Cover = existing.Cover
	}
	if gVo.Category == nil || strings.TrimSpace(gVo.Category.Name) == "" {
		if existing.Category != nil && strings.TrimSpace(existing.Category.Name) != "" {
			gVo.Category = &model.Category{Name: existing.Category.Name}
		}
	}

	gVo.Alias = unionStrings([]string(existing.Alias), gVo.Alias)
	gVo.Images = unionStrings([]string(existing.Images), gVo.Images)
	gVo.RelIDs = unionStrings([]string(existing.RelIDs), gVo.RelIDs)

	existingLinks := []model.Link(existing.Links)
	links := make([]model.Link, 0, len(existingLinks)+len(gVo.Links))
	seen := make(map[string]struct{}, len(existingLinks)+len(gVo.Links))
	for _, link := range append(existingLinks, gVo.Links...) {
		key := strings.TrimSpace(link.Url)
		if key == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		links = append(links, link)
	}
	gVo.Links = links
}

func unionStrings(oldList, newList []string) []string {
	out := make([]string, 0, len(oldList)+len(newList))
	seen := make(map[string]struct{}, len(oldList)+len(newList))
	for _, s := range append(append([]string{}, oldList...), newList...) {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		key := strings.ToLower(s)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, s)
	}
	return out
}
