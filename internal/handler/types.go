package handler

import (
	"strings"
	"time"

	"izumi/model"
)

type GameListReq struct {
	Keyword        string      `json:"keyword"`
	TagIDs         []uint      `json:"tags"`
	Series         uint        `json:"series"`
	Category       uint        `json:"category"`
	Staff          uint        `json:"staff"`
	Character      uint        `json:"character"`
	Brand          uint        `json:"brand"`
	SizeRange      []int64     `json:"size_range"`
	IssueDateRange []time.Time `json:"issue_date_range"`
	CreatedAtRange []time.Time `json:"created_at_range"`
	FullText       bool        `json:"full_text"`
	Page           int         `json:"page"`
	PageSize       int         `json:"page_size"`
	OrderBy        string      `json:"order_by"`
}

type GameInlineVo struct {
	ID        uint      `json:"id"`
	JanCode   string    `json:"jan_code"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	Alias     []string  `json:"alias"`
	Cover     string    `json:"cover"`
	IssueDate time.Time `json:"issue_date"`
	Story     string    `json:"story"`
}

type GameVo struct {
	ID            uint                 `json:"id"`
	RelIDs        []string             `json:"rel_ids"`
	Name          string               `json:"name"`
	Alias         []string             `json:"alias"`
	Cover         string               `json:"cover"`
	Images        []string             `json:"images"`
	Category      *model.Category      `json:"category"`
	Series        []*model.Series      `json:"series"`
	Brands        []*model.Brand       `json:"brands"`
	Price         string               `json:"price"`
	IssueDate     time.Time            `json:"issue_date"`
	Story         string               `json:"story"`
	Platform      string               `json:"platform"`
	Tags          []*model.Tag         `json:"tags"`
	Characters    []CharacterVo        `json:"characters"`
	Links         []model.Link         `json:"links"`
	OtherInfo     string               `json:"other_info"`
	Staff         []StaffVo            `json:"staff"`
	CreatedAt     time.Time            `json:"created_at"`
	UpdatedAt     time.Time            `json:"updated_at"`
	DownloadInfos []model.DownloadInfo `json:"download_info"`

	// 仅用于 info 文件
	Version  string      `json:"version,omitempty"`
	Size     int64       `json:"size,omitempty"`
	Language model.Array `json:"language,omitempty"`
	Comment  string      `json:"comment,omitempty"`
}

// ComicVo 是漫画的读/写模型。一个压缩包对应一条 Comic 记录，
// 因此本地文件信息（Path/FileName/Format/Size/PageCount/Cover）与刮削元数据都在同一结构里。
type ComicVo struct {
	ID          uint      `json:"id"`
	UUID        string    `json:"uuid"`
	RelIDs      []string  `json:"rel_ids"`
	Path        string    `json:"path"`
	LibraryPath string    `json:"library_path"`
	FileName    string    `json:"file_name"`
	Format      string    `json:"format"`
	Size        int64     `json:"size"`
	PageCount   int       `json:"page_count"`
	ModTime     time.Time `json:"mod_time"`

	Name      string       `json:"name"`
	Alias     []string     `json:"alias"`
	Cover     string       `json:"cover"`
	Type      string       `json:"type"`
	Language  string       `json:"language"`
	Series    string       `json:"series"`
	IssueDate time.Time    `json:"issue_date"`
	Story     string       `json:"story"`
	Uploader  string       `json:"uploader"`
	Rating    float64      `json:"rating"`
	Favorites int          `json:"favorites"`
	Tags      []*model.Tag `json:"tags"`
	Links     []model.Link `json:"links"`
	OtherInfo string       `json:"other_info"`
	Scraped   bool         `json:"scraped"`
	ScrapedAt *time.Time   `json:"scraped_at"`
	// 阅读进度（页码从 0 开始；LastReadAt 为空表示未阅读）。
	LastReadPage int        `json:"last_read_page"`
	LastReadAt   *time.Time `json:"last_read_at"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type ComicListReq struct {
	Keyword        string      `json:"keyword"`
	Tags           []uint      `json:"tags"`
	Type           string      `json:"type"`
	Language       string      `json:"language"`
	Library        string      `json:"library"`
	IssueDateRange []time.Time `json:"issue_date_range"`
	CreatedAtRange []time.Time `json:"created_at_range"`
	FullText       bool        `json:"full_text"`
	Scraped        *bool       `json:"scraped"`
	Page           int         `json:"page"`
	PageSize       int         `json:"page_size"`
	OrderBy        string      `json:"order_by"`
}

// ComicLibraryVo 是漫画库大分类（一个 manga_library 根目录）。
type ComicLibraryVo struct {
	Path       string `json:"path"`
	Name       string `json:"name"`
	ComicCount int64  `json:"comic_count"`
	CoverIDs   []uint `json:"cover_ids"`
}

// ComicUpdateReq 是漫画元数据的编辑请求，仅包含可手动修改的字段。
type ComicUpdateReq struct {
	Name      *string       `json:"name"`
	Alias     *[]string     `json:"alias"`
	Type      *string       `json:"type"`
	Language  *string       `json:"language"`
	Series    *string       `json:"series"`
	IssueDate *string       `json:"issue_date"`
	Story     *string       `json:"story"`
	Uploader  *string       `json:"uploader"`
	Rating    *float64      `json:"rating"`
	Favorites *int          `json:"favorites"`
	Tags      *[]model.Tag  `json:"tags"`
	Links     *[]model.Link `json:"links"`
}

func Vo2Comic(vo ComicVo) model.Comic {
	return model.Comic{
		ID:           vo.ID,
		UUID:         vo.UUID,
		RelIDs:       vo.RelIDs,
		Path:         strings.TrimSpace(vo.Path),
		LibraryPath:  strings.TrimSpace(vo.LibraryPath),
		FileName:     vo.FileName,
		Format:       vo.Format,
		Size:         vo.Size,
		PageCount:    vo.PageCount,
		ModTime:      vo.ModTime,
		Name:         strings.TrimSpace(vo.Name),
		Alias:        vo.Alias,
		Cover:        vo.Cover,
		Type:         strings.TrimSpace(vo.Type),
		Language:     strings.TrimSpace(vo.Language),
		Series:       strings.TrimSpace(vo.Series),
		IssueDate:    vo.IssueDate,
		Story:        strings.TrimSpace(vo.Story),
		Uploader:     strings.TrimSpace(vo.Uploader),
		Rating:       vo.Rating,
		Favorites:    vo.Favorites,
		Tags:         vo.Tags,
		Links:        vo.Links,
		OtherInfo:    strings.TrimSpace(vo.OtherInfo),
		ScrapedAt:    vo.ScrapedAt,
		Scraped:      vo.Scraped,
		LastReadPage: vo.LastReadPage,
		LastReadAt:   vo.LastReadAt,
	}
}

func Comic2Vo(c model.Comic) ComicVo {
	return ComicVo{
		ID:           c.ID,
		UUID:         c.UUID,
		RelIDs:       c.RelIDs,
		Path:         c.Path,
		LibraryPath:  c.LibraryPath,
		FileName:     c.FileName,
		Format:       c.Format,
		Size:         c.Size,
		PageCount:    c.PageCount,
		ModTime:      c.ModTime,
		Name:         c.Name,
		Alias:        c.Alias,
		Cover:        c.Cover,
		Type:         c.Type,
		Language:     c.Language,
		Series:       c.Series,
		IssueDate:    c.IssueDate,
		Story:        c.Story,
		Uploader:     c.Uploader,
		Rating:       c.Rating,
		Favorites:    c.Favorites,
		Tags:         filterComicTags(c.Tags),
		Links:        c.Links,
		OtherInfo:    c.OtherInfo,
		Scraped:      c.Scraped || c.ScrapedAt != nil,
		ScrapedAt:    c.ScrapedAt,
		LastReadPage: c.LastReadPage,
		LastReadAt:   c.LastReadAt,
		CreatedAt:    c.CreatedAt,
		UpdatedAt:    c.UpdatedAt,
	}
}

// filterComicTags 语言由 Comic.Language 字段单独维护，不保存数据源的 language 命名空间标签。
func filterComicTags(tags []*model.Tag) []*model.Tag {
	if len(tags) == 0 {
		return tags
	}
	out := make([]*model.Tag, 0, len(tags))
	for _, t := range tags {
		if t == nil || t.NS == model.NS_LANUGAGE {
			continue
		}
		out = append(out, t)
	}
	return out
}

func Vo2Game(game GameVo) model.Game {
	return model.Game{
		ID:       game.ID,
		RelIDs:   game.RelIDs,
		Name:     strings.TrimSpace(game.Name),
		Alias:    game.Alias,
		Cover:    game.Cover,
		Images:   game.Images,
		Category: game.Category,
		CategoryID: func() uint {
			if game.Category != nil {
				return game.Category.ID
			}
			return 0
		}(),
		Series:    game.Series,
		Brands:    game.Brands,
		Price:     game.Price,
		IssueDate: game.IssueDate,
		Story:     strings.TrimSpace(game.Story),
		Tags:      game.Tags,
		Links:     game.Links,
		OtherInfo: strings.TrimSpace(game.OtherInfo),
	}
}

func Game2Vo(game model.Game, characters []CharacterVo, staff []StaffVo) GameVo {
	return GameVo{
		ID:         game.ID,
		RelIDs:     game.RelIDs,
		Name:       game.Name,
		Alias:      game.Alias,
		Cover:      game.Cover,
		Images:     game.Images,
		Category:   game.Category,
		Series:     game.Series,
		Brands:     game.Brands,
		Price:      game.Price,
		IssueDate:  game.IssueDate,
		Story:      game.Story,
		Tags:       game.Tags,
		Characters: characters,
		Links:      game.Links,
		OtherInfo:  game.OtherInfo,
		Staff:      staff,
		CreatedAt:  game.CreatedAt,
		UpdatedAt:  game.UpdatedAt,
	}
}

type StaffVo struct {
	ID        uint                   `json:"id"`
	RelIDs    []string               `json:"rel_ids"`
	Name      string                 `json:"name"`
	Alias     []string               `json:"alias"`
	Cover     string                 `json:"cover"`
	Images    []string               `json:"images"`
	Tags      []model.Tag            `json:"tags"`
	Summary   string                 `json:"summary"`
	Gender    model.Gender           `json:"gender"`
	Relation  []model.PersonRelation `json:"relation"`
	Links     []model.Link           `json:"links"`
	CreatedAt time.Time              `json:"created_at"`
}

func Vo2Person(staff StaffVo) model.Person {
	return model.Person{
		ID:      staff.ID,
		RelIDs:  staff.RelIDs,
		Name:    staff.Name,
		Alias:   staff.Alias,
		Cover:   staff.Cover,
		Images:  staff.Images,
		Summary: staff.Summary,
		Gender:  staff.Gender,
		Links:   staff.Links,
	}
}

func Person2Vo(person model.Person, relation []model.PersonRelation) StaffVo {
	return StaffVo{
		ID:       person.ID,
		RelIDs:   person.RelIDs,
		Name:     person.Name,
		Alias:    person.Alias,
		Cover:    person.Cover,
		Images:   person.Images,
		Summary:  person.Summary,
		Gender:   person.Gender,
		Links:    person.Links,
		Relation: relation,
	}
}

type CharacterVo struct {
	ID           uint                    `json:"id"`
	RelIDs       []string                `json:"rel_ids"`
	Name         string                  `json:"name"`
	Alias        []string                `json:"alias"`
	Gender       model.Gender            `json:"gender"`
	Rlation      model.CharacterRelation `json:"relation"`
	Summary      string                  `json:"summary"`
	Cover        string                  `json:"cover"`
	Images       []string                `json:"images"`
	CV           StaffVo                 `json:"cv"`
	Tags         []model.Tag             `json:"tags"`
	CreatedAt    time.Time               `json:"created_at"`
	Games        []CharacterGameVo       `json:"games,omitempty"`
	Weight       int8                    `json:"weight"`
	PersonalInfo model.PersonalInfo      `json:"personal_info"`
}

func Vo2Character(character CharacterVo) model.Character {
	return model.Character{
		ID:           character.ID,
		RelIDs:       character.RelIDs,
		Name:         character.Name,
		Alias:        character.Alias,
		Gender:       character.Gender,
		Summary:      character.Summary,
		Cover:        character.Cover,
		Images:       character.Images,
		CV:           Vo2Person(character.CV),
		PersonID:     character.CV.ID,
		Weight:       character.Weight,
		PersonalInfo: character.PersonalInfo,
	}
}

func Character2Vo(character model.Character, relation model.CharacterRelation, games []CharacterGameVo) CharacterVo {
	return CharacterVo{
		ID:           character.ID,
		RelIDs:       character.RelIDs,
		Name:         character.Name,
		Alias:        character.Alias,
		Gender:       character.Gender,
		Rlation:      relation,
		Summary:      character.Summary,
		Cover:        character.Cover,
		Images:       character.Images,
		CV:           Person2Vo(character.CV, nil),
		CreatedAt:    character.CreatedAt,
		Weight:       character.Weight,
		PersonalInfo: character.PersonalInfo,
		Games:        games,
	}
}

type CharacterGameVo struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
}

type PersonListReq struct {
	Keyword        string       `json:"keyword"`
	Tags           []uint       `json:"tags"`
	CreatedAtRange []time.Time  `json:"created_at_range"`
	Gender         model.Gender `json:"gender"`
	FullText       bool         `json:"full_text"`

	Page     int    `json:"page"`
	PageSize int    `json:"page_size"`
	OrderBy  string `json:"order_by"`
}

type CharacterSearchReq struct {
	Keyword        string       `json:"keyword"`
	Tags           []uint       `json:"tags"`
	CreatedAtRange []time.Time  `json:"created_at_range"`
	Gender         model.Gender `json:"gender"`
	CV             uint         `json:"cv"`
	FullText       bool         `json:"full_text"`

	Page     int    `json:"page"`
	PageSize int    `json:"page_size"`
	OrderBy  string `json:"order_by"`
}

type ScraperSearchReq struct {
	Name      string `json:"name"`
	Keyword   string `json:"keyword"`
	Page      int    `json:"page"`
	RequestID string `json:"request_id"`
}

type ScraperDetailReq struct {
	RequestID string           `json:"request_id"`
	Objs      []model.ScrapObj `json:"objs"`
}

type ScraperGetReq struct {
	RequestID string `form:"request_id"`
}

// GameRescrapeReq 是游戏重新刮削请求：
// 可直接传 objs（scraper 名称 + URL），也可传 links 由后端按域名识别，
// 两者都为空时使用游戏当前的相关链接。
type GameRescrapeReq struct {
	GameID uint             `json:"game_id"`
	Objs   []model.ScrapObj `json:"objs"`
	Links  []model.Link     `json:"links"`
}

type UpdateProxyReq struct {
	Key    string `json:"key" binding:"required"`
	Policy string `json:"policy" binding:"required"`
}

type LsReq struct {
	Path        string `form:"path"`
	OnlyNoScrap bool   `form:"only_no_scrap"`
}

type SeriesVo struct {
	ID        uint      `json:"id"`
	Name      string    `json:"name"`
	Games     int64     `json:"games"`
	CreatedAt time.Time `json:"created_at"`
}

type ASMRVo struct {
	ID          uint    `gorm:"primaryKey" json:"id"`
	Cover       string  `json:"cover"`
	Price       int64   `json:"price"`
	Currency    string  `json:"currency"`
	Rate        float64 `json:"rate"`
	RateCnt     int     `json:"rate_cnt"`
	Duration    int64   `json:"duration"`
	AgeCategory string  `json:"age_category"`

	BrandID uint `json:"brand_id"`

	Brand *model.Brand      `gorm:"foreignKey:BrandID" json:"brand"`
	Works []*model.ASMRWork `gorm:"foreignKey:ASMRID" json:"works"`
	Staff []*StaffVo        `gorm:"many2many:asmr_staff" json:"staff"`
	Tags  []*model.Tag      `gorm:"many2many:asmr_tag" json:"tags"`
}

func ASMRVo2Info(vo *ASMRVo) model.ASMR {
	if vo == nil {
		return model.ASMR{}
	}
	return model.ASMR{
		Cover:       vo.Cover,
		Price:       vo.Price,
		Currency:    vo.Currency,
		Rate:        vo.Rate,
		RateCnt:     vo.RateCnt,
		Duration:    vo.Duration,
		AgeCategory: vo.AgeCategory,
	}
}

func ASMR2Vo(asmr *model.ASMR, asmrStaff []*model.ASMRStaff) ASMRVo {
	if asmr == nil {
		return ASMRVo{}
	}
	staffM := map[uint]*model.ASMRStaff{}
	for _, s := range asmrStaff {
		staffM[s.PersonID] = s
	}
	staffVos := []*StaffVo{}
	for _, s := range asmr.Staff {
		relations := []model.PersonRelation{}
		as, ok := staffM[s.ID]
		if ok {
			relations = as.Relations
		}
		staffVos = append(staffVos, &StaffVo{
			ID:       s.ID,
			Name:     s.Name,
			Relation: relations,
		})
	}
	return ASMRVo{
		ID:          asmr.ID,
		Cover:       asmr.Cover,
		Price:       asmr.Price,
		Currency:    asmr.Currency,
		Rate:        asmr.Rate,
		RateCnt:     asmr.RateCnt,
		Duration:    asmr.Duration,
		Brand:       &asmr.Brand,
		Works:       asmr.Works,
		Tags:        asmr.Tags,
		AgeCategory: asmr.AgeCategory,
		Staff:       staffVos,
	}
}

type AsmrListReq struct {
	Keyword          string      `json:"keyword"`
	FullText         bool        `json:"full_text"`
	TagIDs           []uint      `json:"tags"`
	Series           uint        `json:"series"`
	Staff            string      `json:"staff"`
	Brand            uint        `json:"brand"`
	ReleaseDateRange []time.Time `json:"issue_date_range"`
	CreatedAtRange   []time.Time `json:"created_at_range"`
	Page             int         `json:"page"`
	PageSize         int         `json:"page_size"`
	OrderBy          string      `json:"order_by"`
}

type AsmrLoadReq struct {
	Path string `json:"path"`
}
