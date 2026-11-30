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
}

type Tag struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
}

type VA struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
