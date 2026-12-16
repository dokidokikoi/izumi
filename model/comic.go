package model

import (
	"time"

	"github.com/lib/pq"
	"gorm.io/datatypes"
)

// Comic 表示一部漫画（当前实现中一个 ZIP/CBZ 压缩包对应一条独立记录）。
// 本地文件信息（Path/FileName/Size/PageCount/Cover）与数据源元数据合并后放在同一行。
type Comic struct {
	ID uint `gorm:"primaryKey" json:"id"`
	// UUID 在首次扫描时生成，作为 OPF 的稳定 uuid 标识。
	UUID string `gorm:"type:char(36);uniqueIndex:uk_comic_uuid" json:"uuid"`
	// RelIDs 保存各数据源标识，例如 nhentai:123、ehentai:456、hitomi:789、dlsite:RJ123456。
	RelIDs pq.StringArray `gorm:"type:text[];index:comic_rel_ids,type:gin" json:"rel_ids"`
	// Path 是压缩包绝对路径；PathHash 是 md5(Path)，用于唯一索引，避免长路径索引问题。
	Path     string `gorm:"type:text" json:"path"`
	PathHash string `gorm:"type:char(32);uniqueIndex:uk_comic_path" json:"-"`
	// LibraryPath 是所属漫画库（manga_library 根目录）的绝对路径，分类名取该目录名。
	LibraryPath string    `gorm:"type:text;index:idx_comic_library" json:"library_path"`
	FileName    string    `gorm:"type:varchar(512)" json:"file_name"`
	Format      string    `gorm:"type:varchar(16)" json:"format"`
	Size        int64     `json:"size"`
	PageCount   int       `json:"page_count"`
	ModTime     time.Time `json:"mod_time"`

	Name      string                    `gorm:"type:varchar(512);index:idx_comic_name" json:"name"`
	Alias     pq.StringArray            `gorm:"type:text[]" json:"alias"`
	Cover     string                    `gorm:"type:varchar(512)" json:"cover"`
	Type      string                    `gorm:"type:varchar(64)" json:"type"`
	Language  string                    `gorm:"type:varchar(32)" json:"language"`
	Series    string                    `gorm:"type:varchar(512)" json:"series"`
	IssueDate time.Time                 `json:"issue_date"`
	Story     string                    `json:"story"`
	Uploader  string                    `gorm:"type:varchar(255)" json:"uploader"`
	Rating    float64                   `json:"rating"`
	Favorites int                       `json:"favorites"`
	Links     datatypes.JSONSlice[Link] `gorm:"type:jsonb" json:"links"`
	OtherInfo string                    `gorm:"type:text" json:"other_info"`
	// ScrapedAt 首次成功合并后设置；扫描时不得覆盖已刮削的元数据。
	ScrapedAt *time.Time `json:"scraped_at"`
	// Scraped 是 ScrapedAt 的布尔投影，便于查询过滤。
	Scraped bool `gorm:"default:false;index" json:"scraped"`
	// 阅读进度：页码从 0 开始；LastReadAt 为空表示尚未阅读。
	LastReadPage int        `gorm:"default:0" json:"last_read_page"`
	LastReadAt   *time.Time `json:"last_read_at"`

	CreatedAt time.Time `gorm:"autoCreateTime:milli" json:"created_at"`
	UpdatedAt time.Time `gorm:"autoUpdateTime:milli" json:"updated_at"`

	Tags []*Tag `gorm:"many2many:comic_tag" json:"tags"`
}

func (Comic) TableName() string {
	return "comics"
}

type ComicTag struct {
	ComicID uint `gorm:"primaryKey"`
	TagID   uint `gorm:"primaryKey"`
}

func (ComicTag) TableName() string {
	return "comic_tag"
}
