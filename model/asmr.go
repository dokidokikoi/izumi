package model

import (
	"time"

	"github.com/lib/pq"
	"gorm.io/datatypes"
)

type ASMR struct {
	ID          uint    `gorm:"primaryKey" json:"id"`
	Cover       string  `json:"cover"`
	Price       int64   `json:"price"`
	Currency    string  `json:"currency"`
	Rate        float64 `json:"rate"`
	RateCnt     int     `json:"rate_cnt"`
	Duration    int64   `json:"duration"`
	BrandID     uint    `json:"brand_id"`
	AgeCategory string  `json:"age_category"`

	Brand Brand       `gorm:"foreignKey:BrandID" json:"brand"`
	Works []*ASMRWork `gorm:"foreignKey:ASMRID" json:"works"`
	Staff []*Person   `gorm:"many2many:asmr_staff" json:"staff"`
	Tags  []*Tag      `gorm:"many2many:asmr_tag" json:"tags"`

	CreatedAt time.Time `gorm:"autoCreateTime:milli" json:"created_at"`
	UpdatedAt time.Time `gorm:"autoUpdateTime:milli"`
}

func (ASMR) TableName() string {
	return "asmr"
}

type ASMRWork struct {
	ID          uint                            `gorm:"primaryKey" json:"id"`
	RelIDs      pq.StringArray                  `gorm:"type:text[];index:asmr_rel_ids,type:gin" json:"rel_ids"`
	Title       string                          `json:"title"`
	Description string                          `json:"description"`
	Language    string                          `json:"Language"`
	ReleaseDate time.Time                       `json:"release_date"`
	SaleCnt     int                             `json:"sale_cnt"`
	Links       datatypes.JSONSlice[Link]       `gorm:"type:jsonb" json:"links"`
	Path        string                          `json:"path"`
	WorkTree    datatypes.JSONSlice[FileEntity] `gorm:"type:jsonb" json:"work_tree"`

	ASMRID uint `json:"asmr_id"`

	CreatedAt time.Time `gorm:"autoCreateTime:milli" json:"created_at"`
	UpdatedAt time.Time `gorm:"autoUpdateTime:milli"`
}

func (ASMRWork) TableName() string {
	return "asmr_work"
}

type ASMRTag struct {
	ASMRID uint `gorm:"primaryKey" json:"asmr_id"`
	TagID  uint `gorm:"primaryKey" json:"tag_id"`
}

func (ASMRTag) TableName() string {
	return "asmr_tag"
}

type ASMRStaff struct {
	ASMRID    uint                                `gorm:"primaryKey"`
	PersonID  uint                                `gorm:"primaryKey"`
	Relations datatypes.JSONSlice[PersonRelation] `gorm:"type:text[]"`
}

func (ASMRStaff) TableName() string {
	return "asmr_staff"
}

type FileEntity struct {
	Name     string       `json:"name"`
	Type     string       `json:"type"`
	Children []FileEntity `json:"children"`
}
