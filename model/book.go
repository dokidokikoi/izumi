package model

import (
	"time"

	"github.com/lib/pq"
)

// Book 表示一本电子书。一个本地文件（EPUB/PDF/MOBI/AZW3 等）对应一条记录，
// 文件信息与解析出的元数据、阅读进度统一存放在同一行。
type Book struct {
	ID uint `gorm:"primaryKey" json:"id"`
	// UUID 用于后续扩展与外部标识。
	UUID string `gorm:"type:char(36);uniqueIndex:uk_book_uuid" json:"uuid"`
	// Path 是书籍文件绝对路径；PathHash 是 md5(Path)，用于规避长路径唯一索引问题。
	Path     string `gorm:"type:text" json:"path"`
	PathHash string `gorm:"type:char(32);uniqueIndex:uk_book_path" json:"-"`
	// LibraryPath 是所属书库（book_library 根目录）的绝对路径。
	LibraryPath string    `gorm:"type:text;index:idx_book_library" json:"library_path"`
	FileName    string    `gorm:"type:varchar(512)" json:"file_name"`
	Format      string    `gorm:"type:varchar(16);index:idx_book_format" json:"format"`
	Size        int64     `json:"size"`
	PageCount   int       `json:"page_count"`
	ModTime     time.Time `json:"mod_time"`

	Title       string         `gorm:"type:varchar(512);index:idx_book_title" json:"title"`
	Author      string         `gorm:"type:varchar(512);index:idx_book_author" json:"author"`
	Alias       pq.StringArray `gorm:"type:text[]" json:"alias"`
	Publisher   string         `gorm:"type:varchar(255)" json:"publisher"`
	Language    string         `gorm:"type:varchar(64)" json:"language"`
	ISBN        string         `gorm:"type:varchar(64)" json:"isbn"`
	Description string         `gorm:"type:text" json:"description"`
	Cover       string         `gorm:"type:varchar(512)" json:"cover"`

	// 阅读进度：Progress 为 0-100 的百分比；Location 保存格式相关的精确定位
	// （EPUB 为 CFI，PDF 为页码，TXT 为滚动百分比）。
	Progress   float64    `gorm:"default:0" json:"progress"`
	Location   string     `gorm:"type:text" json:"location"`
	LastReadAt *time.Time `json:"last_read_at"`

	CreatedAt time.Time `gorm:"autoCreateTime:milli" json:"created_at"`
	UpdatedAt time.Time `gorm:"autoUpdateTime:milli" json:"updated_at"`
}

func (Book) TableName() string {
	return "books"
}

// BookQueue 是阅读队列（书单）。系统内置一个默认的“待阅读”队列（IsDefault=true），初始为空。
type BookQueue struct {
	ID          uint   `gorm:"primaryKey" json:"id"`
	Name        string `gorm:"type:varchar(128);not null" json:"name"`
	Description string `gorm:"type:varchar(512)" json:"description"`
	IsDefault   bool   `gorm:"default:false;index" json:"is_default"`
	Sort        int    `gorm:"column:sort;default:0" json:"sort"`

	CreatedAt time.Time `gorm:"autoCreateTime:milli" json:"created_at"`
	UpdatedAt time.Time `gorm:"autoUpdateTime:milli" json:"updated_at"`
}

func (BookQueue) TableName() string {
	return "book_queues"
}

// BookQueueItem 是队列中的一条书籍，Sort 决定队列内阅读顺序。
type BookQueueItem struct {
	ID      uint `gorm:"primaryKey" json:"id"`
	QueueID uint `gorm:"uniqueIndex:uk_book_queue_item;index:idx_book_queue_item_queue" json:"queue_id"`
	BookID  uint `gorm:"uniqueIndex:uk_book_queue_item;index" json:"book_id"`
	Sort    int  `gorm:"column:sort;default:0" json:"sort"`

	CreatedAt time.Time `gorm:"autoCreateTime:milli" json:"created_at"`
}

func (BookQueueItem) TableName() string {
	return "book_queue_items"
}
