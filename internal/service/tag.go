package service

import (
	"context"
	"fmt"
	"strings"

	"izumi/db"
	"izumi/model"

	zaplog "github.com/dokidokikoi/go-common/log/zap"
	"github.com/pkg/errors"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

type ITag interface {
	CreateL(ctx context.Context, tag *model.Tag) error
	ListByMedia(ctx context.Context, mediaType, ns, key string, page, pageSize int) ([]*model.Tag, int64, error)
}

var _ ITag = (*tag)(nil)

type tag struct {
	store db.IStore
}

// 以etag为准，未对齐的tag需要手动对齐
func (t *tag) CreateL(ctx context.Context, tag *model.Tag) error {
	tag.ID = 0
	if tag.NS == "" {
		tag.NS = model.NS_RECLASS
	}
	if tag.Key == "" {
		tag.Key = tag.Name
	}
	oriTag, err := t.store.Tag().Get(ctx, &model.Tag{NS: tag.NS, Name: tag.Name}, nil)
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("get original tag error: %w", err)
		}
	}
	// 如果不需要手动对齐直接创建；同名未命中时再按 (NS, Key) 查重，避免创建已存在的标签。
	if tag.NS != model.NS_RECLASS {
		if oriTag == nil {
			byKey, keyErr := t.store.Tag().Get(ctx, &model.Tag{NS: tag.NS, Key: tag.Key}, nil)
			if keyErr == nil && byKey != nil {
				*tag = *byKey
				return nil
			}
			if keyErr != nil && !errors.Is(keyErr, gorm.ErrRecordNotFound) {
				return fmt.Errorf("get tag by key error: %w", keyErr)
			}
			err = t.store.Tag().Create(ctx, tag, nil)
			if err != nil {
				return fmt.Errorf("create tag error: %w", err)
			}
		} else {
			tag.ID = oriTag.ID
		}
		return nil
	}

	// 之前已经处理过的 tag 直接复用之前的 tag 信息
	dtag, err := t.store.DecidedTag().Get(ctx, &model.DecidedTag{Tag: tag.Name}, nil)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if oriTag == nil {
				err = t.store.Tag().Create(ctx, tag, nil)
				if err != nil {
					return fmt.Errorf("create tag error: %w", err)
				}
			} else {
				tag.ID = oriTag.ID
			}
			err = t.store.DecidedTag().Create(ctx, &model.DecidedTag{
				Tag:   tag.Name,
				TagID: tag.ID,
			}, nil)
			if err != nil {
				zaplog.L().Error("store.DecidedTag().Create()", zap.Error(err))
			}
			return nil
		}
		return fmt.Errorf("get decided tag error: %w", err)
	}
	refTag, err := t.store.Tag().Get(ctx, &model.Tag{ID: dtag.TagID}, nil)
	if err != nil {
		return nil
	}
	*tag = *refTag

	return nil
}

func tagAssociationTable(mediaType string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(mediaType)) {
	case "game", "games":
		return model.GameTag{}.TableName(), true
	case "asmr":
		return model.ASMRTag{}.TableName(), true
	case "comic", "comics":
		return model.ComicTag{}.TableName(), true
	default:
		return "", false
	}
}

// ListByMedia 从指定媒体类型对应的标签关联表中提取实际被使用的标签。
func (t *tag) ListByMedia(ctx context.Context, mediaType, ns, key string, page, pageSize int) ([]*model.Tag, int64, error) {
	table, ok := tagAssociationTable(mediaType)
	if !ok {
		return nil, 0, fmt.Errorf("invalid media type: %s", mediaType)
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 10
	}
	example := &model.Tag{NS: strings.TrimSpace(ns), Key: strings.TrimSpace(key)}
	join := fmt.Sprintf("INNER JOIN %s ON %s.tag_id = tags.id", table, table)

	list := make([]*model.Tag, 0)
	if err := t.store.Tag().ListComplexDB(ctx, example, nil, nil).
		Joins(join).
		Select("DISTINCT tags.*").
		Order("tags.created_at desc").
		Order("tags.id desc").
		Limit(pageSize).
		Offset((page - 1) * pageSize).
		Find(&list).Error; err != nil {
		return nil, 0, fmt.Errorf("list tags by media error: %w", err)
	}

	var total int64
	if err := t.store.Tag().ListComplexDB(ctx, example, nil, nil).
		Joins(join).
		Select("COUNT(DISTINCT tags.id)").
		Scan(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count tags by media error: %w", err)
	}
	return list, total, nil
}

func NewTag(store db.IStore) *tag {
	return &tag{store: store}
}
