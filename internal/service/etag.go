package service

import (
	"context"
	"fmt"
	"izumi/db"
	"izumi/model"
	"izumi/scraper/ehtag"

	meta "github.com/dokidokikoi/go-common/meta/option"
	"github.com/pkg/errors"
	"gorm.io/gorm"
)

type IEtag interface {
	// SyncEtags 拉取 EhTagTranslation 数据库并同步到 etags 表
	// （新增缺失条目、更新变化的译名/介绍）。
	SyncEtags(ctx context.Context) (*EtagSyncResult, error)
	// Decide 手动匹配：将 tag 更新为规范 etag 的 ns/key/name/intro。
	// 若规范 etag 已存在对应 tags 行，则把两者合并，保留当前 tag 的 ID，
	// 避免重复创建标签并迁移所有关联引用。
	Decide(ctx context.Context, tagID uint, raw, ns, key string) (*model.Tag, error)
}

var _ IEtag = (*etagSrv)(nil)

// 同步批量写入的分片大小，避免单条 SQL 参数过多。
const etagBatchSize = 500

type etagSrv struct {
	store db.IStore
}

type EtagSyncResult struct {
	Created int64 `json:"created"`
	Updated int64 `json:"updated"`
	Total   int   `json:"total"`
}

func (s *etagSrv) SyncEtags(ctx context.Context) (*EtagSyncResult, error) {
	database, err := ehtag.Fetch(ctx)
	if err != nil {
		return nil, err
	}

	existing, err := s.store.Etag().List(ctx, &model.Etag{}, nil)
	if err != nil {
		return nil, fmt.Errorf("list etags error: %w", err)
	}
	type etagKey struct{ ns, key string }
	existMap := make(map[etagKey]*model.Etag, len(existing))
	for _, e := range existing {
		existMap[etagKey{e.NS, e.Key}] = e
	}

	result := &EtagSyncResult{}
	var (
		creates []*model.Etag
		updates []*model.Etag
	)
	for _, entries := range database {
		for _, entry := range entries {
			result.Total++
			old, ok := existMap[etagKey{entry.NS, entry.Key}]
			if !ok {
				creates = append(creates, &model.Etag{
					NS:    entry.NS,
					Key:   entry.Key,
					Name:  entry.Name,
					Intro: entry.Intro,
				})
				continue
			}
			if old.Name != entry.Name || old.Intro != entry.Intro {
				old.Name = entry.Name
				old.Intro = entry.Intro
				updates = append(updates, old)
			}
		}
	}

	for i := 0; i < len(creates); i += etagBatchSize {
		end := min(i+etagBatchSize, len(creates))
		if err := s.store.Etag().Creates(ctx, creates[i:end], nil); err != nil {
			return nil, fmt.Errorf("create etags error: %w", err)
		}
		result.Created += int64(end - i)
	}
	if len(updates) > 0 {
		errs := s.store.Etag().UpdateCollection(ctx, updates, nil)
		for _, e := range errs {
			if e != nil {
				return nil, fmt.Errorf("update etags error: %w", err)
			}
		}
		result.Updated = int64(len(updates))
	}
	return result, nil
}

func (s *etagSrv) Decide(ctx context.Context, tagID uint, raw, ns, key string) (*model.Tag, error) {
	et, err := s.store.Etag().Get(ctx, &model.Etag{NS: ns, Key: key}, nil)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("etag %s:%s not found, sync etags first", ns, key)
		}
		return nil, fmt.Errorf("get etag error: %w", err)
	}

	target, err := s.resolveDecideTarget(ctx, tagID, raw)
	if err != nil {
		return nil, err
	}

	canonical, err := s.store.Tag().Get(ctx, &model.Tag{NS: et.NS, Key: et.Key}, nil)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("get canonical tag error: %w", err)
	}

	tx := s.store.Transaction().Begin()
	if canonical != nil && canonical.ID != target.ID {
		if err := mergeTagTx(ctx, tx, canonical.ID, target.ID); err != nil {
			_ = tx.Transaction().Rollback()
			return nil, err
		}
	}
	// 用规范 etag 信息覆盖目标 tag；Select 确保 Intro 空串也能写入。
	if err := tx.Tag().Update(ctx, &model.Tag{
		ID:    target.ID,
		NS:    et.NS,
		Key:   et.Key,
		Name:  et.Name,
		Intro: et.Intro,
	}, &meta.UpdateOption{Select: []string{"ns", "key", "name", "intro"}}); err != nil {
		_ = tx.Transaction().Rollback()
		return nil, fmt.Errorf("update tag error: %w", err)
	}
	if err := tx.Transaction().Commit(); err != nil {
		return nil, err
	}

	saved, err := s.store.Tag().Get(ctx, &model.Tag{ID: target.ID}, nil)
	if err != nil {
		return nil, fmt.Errorf("get updated tag error: %w", err)
	}
	return saved, nil
}

// resolveDecideTarget 优先按 tagID 定位，其次兼容旧请求按 decided_tags.raw 定位。
func (s *etagSrv) resolveDecideTarget(ctx context.Context, tagID uint, raw string) (*model.Tag, error) {
	if tagID == 0 {
		if raw == "" {
			return nil, fmt.Errorf("tag_id 与 tag 至少提供一个")
		}
		dtag, err := s.store.DecidedTag().Get(ctx, &model.DecidedTag{Tag: raw}, nil)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, fmt.Errorf("decided tag %q not found", raw)
			}
			return nil, fmt.Errorf("get decided tag error: %w", err)
		}
		tagID = dtag.TagID
	}
	tag, err := s.store.Tag().Get(ctx, &model.Tag{ID: tagID}, nil)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("tag %d not found", tagID)
		}
		return nil, fmt.Errorf("get tag error: %w", err)
	}
	return tag, nil
}

// mergeTagTx 将 fromID 的标签合并到 toID：迁移所有关联表与 decided_tags，
// 删除 fromID 的 tags 行，随后由调用方把 toID 更新为规范 etag 信息。
func mergeTagTx(ctx context.Context, tx db.IStore, fromID, toID uint) error {
	if fromID == toID || fromID == 0 || toID == 0 {
		return nil
	}
	if err := moveTagRefs(ctx, tx.GameTag(), "game_tag", "game_id", fromID, toID); err != nil {
		return fmt.Errorf("merge game_tag error: %w", err)
	}
	if err := moveTagRefs(ctx, tx.AsmrTag(), "asmr_tag", "asmr_id", fromID, toID); err != nil {
		return fmt.Errorf("merge asmr_tag error: %w", err)
	}
	if err := moveTagRefs(ctx, tx.ComicTag(), "comic_tag", "comic_id", fromID, toID); err != nil {
		return fmt.Errorf("merge comic_tag error: %w", err)
	}
	if err := moveTagRefs(ctx, tx.CharacterTag(), "character_tag", "character_id", fromID, toID); err != nil {
		return fmt.Errorf("merge character_tag error: %w", err)
	}
	if err := moveTagRefs(ctx, tx.PersonTag(), "person_tag", "person_id", fromID, toID); err != nil {
		return fmt.Errorf("merge person_tag error: %w", err)
	}
	// 可能有多个 decided_tag 指向同一个旧 tag，需要全部迁移到保留的 tag ID。
	if err := tx.DecidedTag().UpdateByWhere(ctx, &meta.WhereNode{
		Conditions: []*meta.Condition{{Field: "tag_id", Operator: meta.EQUAL, Value: fromID}},
	}, &model.DecidedTag{TagID: toID}, nil); err != nil {
		return fmt.Errorf("merge decided_tags error: %w", err)
	}
	if err := tx.Tag().Delete(ctx, &model.Tag{ID: fromID}, nil); err != nil {
		return fmt.Errorf("delete merged tag error: %w", err)
	}
	return nil
}

// moveTagRefs 把多对多关联表中指向 fromID 的引用迁移到 toID；
// 同一父实体已关联 toID 时先删除 fromID 的重复行，避免联合主键冲突。
func moveTagRefs[T any](ctx context.Context, repo db.IRepo[T], table, parentCol string, fromID, toID uint) error {
	var example T
	deleteSQL := fmt.Sprintf(
		"DELETE FROM %s WHERE tag_id = ? AND %s IN (SELECT %s FROM %s WHERE tag_id = ?)",
		table, parentCol, parentCol, table,
	)
	if err := repo.ListComplexDB(ctx, &example, nil, nil).Exec(deleteSQL, fromID, toID).Error; err != nil {
		return err
	}
	updateSQL := fmt.Sprintf("UPDATE %s SET tag_id = ? WHERE tag_id = ?", table)
	return repo.ListComplexDB(ctx, &example, nil, nil).Exec(updateSQL, toID, fromID).Error
}

func NewEtag(store db.IStore) *etagSrv {
	return &etagSrv{store: store}
}
