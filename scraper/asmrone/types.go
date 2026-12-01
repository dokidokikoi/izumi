package asmrone

type WorkInfo struct {
	ID                        uint                `json:"id"`
	AgeCategoryString         string              `json:"age_category_string"`
	CircleID                  uint                `json:"circle_id"`
	CreateDate                string              `json:"create_date"`
	DlCount                   int                 `json:"dl_count"`
	Duration                  int64               `json:"duration"`
	HasSubtitle               bool                `json:"has_subtitle"`
	LanguageEditions          []LanguageEdition   `json:"language_editions"`
	OtherLanguageEditionsInDB []LanguageEditionDB `json:"other_language_editions_in_db"`
	SourceID                  string              `json:"source_id"`
	Tags                      []Tag               `json:"tags"`
	Title                     string              `json:"title"`
	VAS                       []VA                `json:"vas"`
	ThumbnailCoverUrl         string              `json:"thumbnailCoverUrl"`
	RateAverage2dp            float64             `json:"rate_average_2dp"`
	RateCount                 int                 `json:"rate_count"`
	Release                   string              `json:"release"`
	ReviewBount               int                 `json:"review_count"`
	MainCoverUrl              string              `json:"mainCoverUrl"`
	Price                     int64               `json:"price"`
	Circle                    Circle              `json:"circle"`
	TranslationInfo           TranslationInfo     `json:"translation_info"`
}

type Circle struct {
	Name     string `json:"name"`
	SourceID string `json:"source_id"`
}

type LanguageEdition struct {
	EditionID    uint   `json:"edition_id"`
	EditionType  string `json:"edition_type"`
	DisplayOrder int    `json:"display_order"`
	Label        string `json:"label"`
	Lang         string `json:"lang"`
	WorkNo       string `json:"workno"`
}

type LanguageEditionDB struct {
	SourceID string `json:"source_id"`
	Lang     string `json:"lang"`
	Title    string `json:"title"`
}

type Tag struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
}

type VA struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type TranslationInfo struct {
	Lang           *string `json:"lang"`
	OriginalWorkno *string `json:"original_workno"`
}
