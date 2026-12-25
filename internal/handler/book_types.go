package handler

import (
	"time"

	"izumi/model"
)

// BookVo 是书籍的读写模型。
type BookVo struct {
	ID          uint      `json:"id"`
	UUID        string    `json:"uuid"`
	Path        string    `json:"path"`
	LibraryPath string    `json:"library_path"`
	FileName    string    `json:"file_name"`
	Format      string    `json:"format"`
	Size        int64     `json:"size"`
	PageCount   int       `json:"page_count"`
	ModTime     time.Time `json:"mod_time"`

	Title       string   `json:"title"`
	Author      string   `json:"author"`
	Alias       []string `json:"alias"`
	Publisher   string   `json:"publisher"`
	Language    string   `json:"language"`
	ISBN        string   `json:"isbn"`
	Description string   `json:"description"`
	Cover       string   `json:"cover"`

	Progress   float64    `json:"progress"`
	Location   string     `json:"location"`
	LastReadAt *time.Time `json:"last_read_at"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func Book2Vo(b model.Book) BookVo {
	return BookVo{
		ID:          b.ID,
		UUID:        b.UUID,
		Path:        b.Path,
		LibraryPath: b.LibraryPath,
		FileName:    b.FileName,
		Format:      b.Format,
		Size:        b.Size,
		PageCount:   b.PageCount,
		ModTime:     b.ModTime,
		Title:       b.Title,
		Author:      b.Author,
		Alias:       []string(b.Alias),
		Publisher:   b.Publisher,
		Language:    b.Language,
		ISBN:        b.ISBN,
		Description: b.Description,
		Cover:       b.Cover,
		Progress:    b.Progress,
		Location:    b.Location,
		LastReadAt:  b.LastReadAt,
		CreatedAt:   b.CreatedAt,
		UpdatedAt:   b.UpdatedAt,
	}
}

type BookListReq struct {
	Keyword      string `json:"keyword"`
	Format       string `json:"format"`
	Library      string `json:"library"`
	QueueID      uint   `json:"queue_id"`
	ReadingState string `json:"reading_state"`
	FullText     bool   `json:"full_text"`
	Page         int    `json:"page"`
	PageSize     int    `json:"page_size"`
	OrderBy      string `json:"order_by"`
}

type BookUpdateReq struct {
	Title       *string   `json:"title"`
	Author      *string   `json:"author"`
	Alias       *[]string `json:"alias"`
	Publisher   *string   `json:"publisher"`
	Language    *string   `json:"language"`
	ISBN        *string   `json:"isbn"`
	Description *string   `json:"description"`
}

type BookProgressReq struct {
	Progress *float64 `json:"progress"`
	Location *string  `json:"location"`
}

type BookLoadReq struct {
	Path string `json:"path" binding:"required"`
}

// BookLibraryVo 是书库大分类（一个 book_library 根目录）。
type BookLibraryVo struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	BookCount int64  `json:"book_count"`
	CoverIDs  []uint `json:"cover_ids"`
}

// BookQueueVo 是阅读队列摘要。
type BookQueueVo struct {
	ID          uint      `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	IsDefault   bool      `json:"is_default"`
	Sort        int       `json:"sort"`
	ItemCount   int64     `json:"item_count"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// BookQueueItemVo 是队列中的书籍条目。
type BookQueueItemVo struct {
	ID        uint      `json:"id"`
	QueueID   uint      `json:"queue_id"`
	BookID    uint      `json:"book_id"`
	Sort      int       `json:"sort"`
	Book      BookVo    `json:"book"`
	CreatedAt time.Time `json:"created_at"`
}

// BookQueueDetailVo 是队列详情：队列信息 + 有序书籍条目。
type BookQueueDetailVo struct {
	Queue BookQueueVo       `json:"queue"`
	Items []BookQueueItemVo `json:"items"`
}

type BookQueueReq struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type BookQueueUpdateReq struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
}

type BookQueueBooksReq struct {
	BookID  uint   `json:"book_id"`
	BookIDs []uint `json:"book_ids"`
}

type BookQueueReorderReq struct {
	BookIDs []uint `json:"book_ids"`
}
