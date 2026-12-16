package service

import (
	"context"
	"encoding/json"
	"errors"

	"izumi/db"
	"izumi/model"
	"izumi/scraper/event"

	"gorm.io/gorm"
)

type IPolicy interface {
	SystemPolicyEffect(ctx context.Context, sp *model.SystemPolicy)
	ScraperPolicyEffect(ctx context.Context, sp *model.ScraperPolicy)
	PolicyEffect(ctx context.Context) error
}

var _ IPolicy = (*policy)(nil)

type policy struct {
	store db.IStore
}

func (p *policy) SystemPolicyEffect(ctx context.Context, sp *model.SystemPolicy) {
}

func (p *policy) ScraperPolicyEffect(ctx context.Context, sp *model.ScraperPolicy) {
	if sp == nil {
		return
	}
	for name, ctor := range event.GameScraperConstructors {
		sub, ok := (*sp)[name]
		if !ok {
			continue
		}
		if s, ok := event.GameScraperMap[name]; ok {
			s.SetHeader(sub.Header)
			s.SetProxy(sub.Proxy)
		} else {
			event.RegisterScraper(ctor(sub.Header, sub.Proxy))
		}
	}
	for name, ctor := range event.AsmrScraperConstructors {
		sub, ok := (*sp)[name]
		if !ok {
			continue
		}
		if s, ok := event.AsmrScraperMap[name]; ok {
			s.SetHeader(sub.Header)
			s.SetProxy(sub.Proxy)
		} else {
			event.RegisterAsmrScraper(ctor(sub.Header, sub.Proxy))
		}
	}
	for name, ctor := range event.ComicScraperConstructors {
		sub, ok := (*sp)[name]
		if !ok {
			continue
		}
		if s, ok := event.ComicScraperMap[name]; ok {
			s.SetHeader(sub.Header)
			s.SetProxy(sub.Proxy)
		} else {
			event.RegisterComicScraper(ctor(sub.Header, sub.Proxy))
		}
	}
}

func (p *policy) PolicyEffect(ctx context.Context) error {
	po, err := p.store.Policy().Get(context.Background(), &model.Policy{Key: model.SystemPolicy{}.Key()}, nil)
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		} else {
			d, err := json.Marshal(model.SystemPolicy{})
			if err != nil {
				return err
			}
			err = p.store.Policy().Create(ctx, &model.Policy{Key: model.SystemPolicy{}.Key(), Policy: string(d)}, nil)
			if err != nil {
				return err
			}
		}
	} else {
		sp, err := model.Parse[model.SystemPolicy](po.Policy)
		if err != nil {
			return err
		}
		p.SystemPolicyEffect(ctx, sp)
	}

	po, err = p.store.Policy().Get(context.Background(), &model.Policy{Key: model.ScraperPolicy{}.Key()}, nil)
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		} else {
			d, err := json.Marshal(event.ScraperPolicyMap)
			if err != nil {
				return err
			}
			po = &model.Policy{Key: model.ScraperPolicy{}.Key(), Policy: string(d)}
			err = p.store.Policy().Create(ctx, po, nil)
			if err != nil {
				return err
			}
		}
	}
	sp, err := model.Parse[model.ScraperPolicy](po.Policy)
	if err != nil {
		return err
	}
	// 已有安装的 scraper policy 可能缺少后加入的数据源（如漫画源），启动时补齐默认项，
	// 不覆盖用户已经配置的 header/proxy。
	if mergeScraperPolicyDefaults(sp) {
		b, err := json.Marshal(sp)
		if err != nil {
			return err
		}
		po.Policy = string(b)
		if err := p.store.Policy().Update(ctx, po, nil); err != nil {
			return err
		}
	}
	p.ScraperPolicyEffect(ctx, sp)

	return nil
}

func mergeScraperPolicyDefaults(sp *model.ScraperPolicy) bool {
	if sp == nil {
		return false
	}
	changed := false
	for name, def := range event.ScraperPolicyMap {
		if _, ok := (*sp)[name]; !ok {
			(*sp)[name] = def
			changed = true
		}
	}
	return changed
}

func NewPolicy(store db.IStore) *policy {
	return &policy{store: store}
}
