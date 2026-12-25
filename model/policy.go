package model

import (
	"encoding/json"
	"time"
)

type Policy struct {
	ID        uint      `gorm:"primaryKey"`
	Key       string    `gorm:"type:varchar(32)"`
	Policy    string    `gorm:"type:json"`
	CreatedAt time.Time `gorm:"autoCreateTime:milli"`
	UpdatedAt time.Time `gorm:"autoUpdateTime:milli"`
}

func (Policy) TableName() string {
	return "policies"
}

func Parse[T SystemPolicy | PlatformPolicy | LanguagePolicy | ScraperPolicy | UserPolicy](str string) (*T, error) {
	t := new(T)
	err := json.Unmarshal([]byte(str), t)
	if err != nil {
		return nil, err
	}
	return t, nil
}

type SystemPolicy struct {
	GameLibrary   []string `json:"game_library"`
	AsmrLibrary   []string `json:"asmr_library"`
	MangaLibrary  []string `json:"manga_library"`
	BookLibrary   []string `json:"book_library"`
	ScrapNameExts []string `json:"scrap_name_exts"` // 用于从游戏目录内文件名提取游戏名的后缀（按优先级），如 [".exe", ".app"]
}

func (SystemPolicy) Key() string {
	return "system"
}

type PlatformPolicy []string

func (PlatformPolicy) Key() string {
	return "platform"
}

type LanguagePolicy []string

func (LanguagePolicy) Key() string {
	return "language"
}

type (
	ScraperPolicy    map[string]ScraperSubPolicy
	ScraperSubPolicy struct {
		Header map[string]string `json:"header"`
		Proxy  string            `json:"proxy"`
	}
)

func (ScraperPolicy) Key() string {
	return "scraper"
}

type PlayList struct {
	Name  string  `gorm:"type:varchar(32)"`
	Games []*Game `gorm:"many2many:play_list_game;" json:"games"`
}
type UserPolicy struct {
	PlayList []PlayList `json:"play_list"`
}

func (UserPolicy) Key() string {
	return "user"
}
