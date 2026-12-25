package service

import (
	"encoding/json"
	"strings"

	"izumi/internal/handler"
	"izumi/model"
	"izumi/scraper"
	"izumi/scraper/bangumi"
	"izumi/scraper/dlsite"
	"izumi/scraper/getchu"
	"izumi/scraper/ggbases"
	"izumi/scraper/twodfan"
	"izumi/scraper/vndb"
	"izumi/utils"

	"github.com/abadojack/whatlanggo"
	zaplog "github.com/dokidokikoi/go-common/log/zap"
	"github.com/dokidokikoi/go-common/tools"
	"go.uber.org/zap"
)

// groupScrapItems 把抓取任务的结果按 scraper 名分组返回。
func GroupScrapItems(list []*model.Task) (map[string][]scraper.GameItem, error) {
	itemM := map[string][]scraper.GameItem{}
	for _, l := range list {
		var item scraper.GameItem
		if err := json.Unmarshal([]byte(l.Result), &item); err != nil {
			zaplog.L().Error("system scrap task error", zap.Error(err))
			continue
		}
		itemM[item.ScraperName] = append(itemM[item.ScraperName], item)
	}
	return itemM, nil
}

// mergeScrapReults 合并其它来源的别名、标签、图片、角色、制作人员等信息。
// 第二个返回值表示是否拿到有效的数据。
func MergeScrapResults(itemM map[string][]scraper.GameItem) (handler.GameVo, bool) {
	var gVo *handler.GameVo
	for _, name := range []string{vndb.Name, bangumi.Name, dlsite.Name, getchu.Name, twodfan.Name, ggbases.Name} {
		items, ok := itemM[name]
		if ok && len(items) > 0 {
			gVo = &items[0].GameVo
			itemM[name] = itemM[name][1:]
			break
		}
	}
	if gVo == nil {
		return handler.GameVo{}, false
	}

	staff := []handler.StaffVo{}
	characters := []handler.CharacterVo{}
	relIDSet := tools.NewSet[string]()
	for _, c := range gVo.Characters {
		if len(c.RelIDs) == 0 {
			characters = append(characters, c)
			continue
		}
		if !relIDSet.Has(c.RelIDs[0]) {
			characters = append(characters, c)
			relIDSet.Add(c.RelIDs[0])
		}
	}
	for _, s := range gVo.Staff {
		if len(s.RelIDs) == 0 {
			staff = append(staff, s)
			continue
		}
		if !relIDSet.Has(s.RelIDs[0]) {
			staff = append(staff, s)
			relIDSet.Add(s.RelIDs[0])
		}
	}
	gVo.Characters, gVo.Staff = characters, staff

	// 建立名称（小写去空格）到下标的索引，用于跨来源匹配角色 / 制作人员
	aliaSet := tools.NewSet(gVo.Alias...)
	tagSet := tools.NewSet[string]()
	for _, t := range gVo.Tags {
		tagSet.Add(t.Name)
	}
	nameIdx := buildMatchIndex(gVo.Characters, func(c handler.CharacterVo) []string { return append(c.Alias, c.Name) })
	staffIdx := buildMatchIndex(gVo.Staff, func(s handler.StaffVo) []string { return append(s.Alias, s.Name) })

	for _, item := range itemM {
		for _, i := range item {
			mergeItem(gVo, i, aliaSet, tagSet, nameIdx, staffIdx)
		}
	}
	gVo.Alias = aliaSet.Slice()

	// story 来源优先级：twodfan > dlsite（这两个来源的简介更完整）
	pickStory := func(name string) (string, bool) {
		if vs, ok := itemM[name]; ok {
			for _, v := range vs {
				if v.Story != "" {
					return v.Story, true
				}
			}
		}
		return "", false
	}
	if s, ok := pickStory(dlsite.Name); ok {
		gVo.Story = s
	}
	if s, ok := pickStory(twodfan.Name); ok {
		gVo.Story = s
	}

	links := []model.Link{}
	linkSet := tools.NewSet[string]()
	for _, link := range gVo.Links {
		if !linkSet.Has(link.Url) {
			linkSet.Add(link.Url)
			links = append(links, link)
		}
	}
	gVo.Links = links

	// 仅保留有明确职责关系的制作人员
	gVo.Staff = filterRelatedStaff(gVo.Staff)
	gVo.Images = tools.NewSet(gVo.Images...).Slice()
	gVo.RelIDs = tools.NewSet(gVo.RelIDs...).Slice()
	return *gVo, true
}

// mergeItem 把单个其它来源的数据合并进主 GameVo。
func mergeItem(
	gVo *handler.GameVo, i scraper.GameItem,
	aliaSet, tagSet *tools.Set[string],
	characterM, staffM *matchIndex,
) {
	gVo.RelIDs = append(gVo.RelIDs, i.RelIDs...)
	for _, a := range i.Alias {
		aliaSet.Add(a)
	}
	for _, t := range i.Tags {
		if !tagSet.Has(t.Name) {
			tagSet.Add(t.Name)
			gVo.Tags = append(gVo.Tags, t)
		}
	}
	gVo.Images = append(gVo.Images, i.Images...)
	gVo.Links = append(gVo.Links, i.Links...)
	if len(gVo.Brands) == 0 {
		gVo.Brands = append(gVo.Brands, i.Brands...)
	}
	if (gVo.Category == nil || gVo.Category.Name == "") && i.Category != nil && i.Category.Name != "" {
		gVo.Category = &model.Category{Name: lettersOnly(strings.ToUpper(i.Category.Name))}
	}
	if gVo.IssueDate.IsZero() {
		gVo.IssueDate = i.IssueDate
	}
	if gVo.Price == "" {
		gVo.Price = i.Price
	}
	mergeStory(&gVo.Story, i.Story)
	for _, c := range i.Characters {
		mergeCharacter(gVo, c, characterM)
	}
	for _, s := range i.Staff {
		mergeStaff(gVo, s, staffM)
	}
}

// mergeCharacter 把单个角色并入主 GameVo：能唯一匹配则补全字段，否则作为新角色追加。
func mergeCharacter(gVo *handler.GameVo, c handler.CharacterVo, idx *matchIndex) {
	names := []string{utils.ToLowerNoSpace(c.Name)}
	for _, alias := range c.Alias {
		names = append(names, utils.ToLowerNoSpace(alias))
	}

	for _, name := range names {
		if m, ok := idx.get(name); ok && len(m) >= 1 {
			for k := range m {
				gVo.Characters[k].RelIDs = append(gVo.Characters[k].RelIDs, c.RelIDs...)
				gVo.Characters[k].Images = append(gVo.Characters[k].Images, c.Images...)
				if c.Cover != "" {
					gVo.Characters[k].Images = append(gVo.Characters[k].Images, c.Cover)
				}
				if gVo.Characters[k].Gender == model.UnKnown {
					gVo.Characters[k].Gender = c.Gender
				}
				if gVo.Characters[k].Rlation == "" {
					gVo.Characters[k].Rlation = c.Rlation
				}
				mergeStory(&gVo.Characters[k].Summary, c.Summary)
			}
			return
		}
	}
	for _, name := range names {
		idx.addNew(name, len(gVo.Characters))
	}
	gVo.Characters = append(gVo.Characters, c)
}

// mergeStaff 把单个制作人员并入主 GameVo：能唯一匹配则补全字段，否则作为新制作人员追加。
func mergeStaff(gVo *handler.GameVo, s handler.StaffVo, idx *matchIndex) {
	names := []string{utils.ToLowerNoSpace(s.Name)}
	for _, alias := range s.Alias {
		names = append(names, utils.ToLowerNoSpace(alias))
	}

	for _, name := range names {
		if m, ok := idx.get(name); ok && len(m) >= 1 {
			for k := range m {
				gVo.Staff[k].RelIDs = append(gVo.Staff[k].RelIDs, s.RelIDs...)
				if gVo.Staff[k].Cover == "" {
					gVo.Staff[k].Cover = s.Cover
				} else if s.Cover != "" {
					gVo.Staff[k].Images = append(gVo.Staff[k].Images, s.Cover)
				}
				gVo.Staff[k].Images = append(gVo.Staff[k].Images, s.Images...)
				gVo.Staff[k].Links = append(gVo.Staff[k].Links, s.Links...)
				if gVo.Staff[k].Gender == model.UnKnown {
					gVo.Staff[k].Gender = s.Gender
				}
				if len(gVo.Staff[k].Relation) == 0 {
					gVo.Staff[k].Relation = s.Relation
				}
				mergeStory(&gVo.Staff[k].Summary, s.Summary)
			}
			return
		}
	}

	for _, name := range names {
		idx.addNew(name, len(gVo.Staff))
	}
	gVo.Staff = append(gVo.Staff, s)
}

// mergeStory 用 dst 补全/替换 src：src 为空时直接采用 dst；两者都有时按 needReplace 决定。
func mergeStory(src *string, dst string) {
	if *src == "" {
		*src = dst
		return
	}
	if dst != "" && needReplace(*src, dst) {
		*src = dst
	}
}

// filterRelatedStaff 仅保留至少有一个明确职责关系（非 PRelationUnknown）的制作人员。
func filterRelatedStaff(staff []handler.StaffVo) []handler.StaffVo {
	staffs := make([]handler.StaffVo, 0, len(staff))
	for _, s := range staff {
		for _, r := range s.Relation {
			if r != model.PRelationUnknown {
				staffs = append(staffs, s)
				break
			}
		}
	}
	return staffs
}

// lettersOnly 仅保留字符串中的大写字母（输入应已 ToUpper）。
func lettersOnly(s string) string {
	b := strings.Builder{}
	for _, r := range s {
		if r >= 'A' && r <= 'Z' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// matchIndex 维护「名称（小写去空格）-> 该名称命中的下标集合」。
// 用于跨来源匹配角色 / 制作人员：一个名称可能对应多个下标（重名）。
type matchIndex struct {
	m map[string]map[int]struct{}
}

func newMatchIndex() *matchIndex {
	return &matchIndex{m: map[string]map[int]struct{}{}}
}

func (mi *matchIndex) add(name string, idx int) {
	if mi.m[name] == nil {
		mi.m[name] = map[int]struct{}{}
	}
	mi.m[name][idx] = struct{}{}
}

func (mi *matchIndex) get(name string) (map[int]struct{}, bool) {
	m, ok := mi.m[name]
	return m, ok
}

// addNew 为一个新追加的下标建立索引（add 的语义别名，提升调用处可读性）。
func (mi *matchIndex) addNew(name string, idx int) { mi.add(name, idx) }

// buildFrom 用一组元素及其别名/主名初始化索引。
func buildMatchIndex[T any](items []T, namesOf func(T) []string) *matchIndex {
	mi := newMatchIndex()
	for i, it := range items {
		for _, n := range namesOf(it) {
			mi.add(utils.ToLowerNoSpace(n), i)
		}
	}
	return mi
}

func needReplace(src, dst string) bool {
	srcLang := whatlanggo.DetectLang(src).Iso6391()
	dstlang := whatlanggo.DetectLang(dst).Iso6391()
	if srcLang == "zh" {
		if dstlang == "zh" {
			return len(src) < len(dst)
		}
		return false
	}
	if dstlang == "zh" {
		return true
	}
	if srcLang == "ja" {
		if dstlang == "ja" {
			return len(src) < len(dst)
		}
		return false
	}
	if dstlang == "ja" {
		return true
	}
	return false
}
