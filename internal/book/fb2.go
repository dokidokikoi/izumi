package book

import (
	"archive/zip"
	"encoding/xml"
	"os"
	"path"
	"strings"

	"izumi/internal/comic"
)

type fb2Book struct {
	Description struct {
		TitleInfo struct {
			BookTitle string `xml:"book-title"`
			Lang      string `xml:"lang"`
			Authors   []struct {
				FirstName  string `xml:"first-name"`
				MiddleName string `xml:"middle-name"`
				LastName   string `xml:"last-name"`
				Nickname   string `xml:"nickname"`
			} `xml:"author"`
			Annotation string `xml:"annotation"`
		} `xml:"title-info"`
		PublishInfo struct {
			Publisher string `xml:"publisher"`
			ISBN      string `xml:"isbn"`
		} `xml:"publish-info"`
	} `xml:"description"`
}

func inspectFB2(filePath string, info *BookInfo) error {
	var data []byte
	var err error
	lower := strings.ToLower(filePath)
	if strings.HasSuffix(lower, ".fbz") || strings.HasSuffix(lower, ".fb2.zip") {
		zr, zerr := zip.OpenReader(filePath)
		if zerr != nil {
			return zerr
		}
		defer zr.Close()
		var target *zip.File
		for _, f := range zr.File {
			if strings.EqualFold(path.Ext(f.Name), ".fb2") {
				target = f
				break
			}
		}
		if target == nil && len(zr.File) > 0 {
			target = zr.File[0]
		}
		if target == nil {
			return os.ErrNotExist
		}
		data, err = readZipEntryLimited(target, maxEPUBTextBytes)
	} else {
		f, oerr := os.Open(filePath)
		if oerr != nil {
			return oerr
		}
		defer f.Close()
		data, err = readAllLimited(f, maxEPUBTextBytes)
	}
	if err != nil {
		return err
	}
	var fb2 fb2Book
	if err := xml.Unmarshal(data, &fb2); err != nil {
		return err
	}
	ti := fb2.Description.TitleInfo
	info.Title = ti.BookTitle
	info.Language = ti.Lang
	info.Description = ti.Annotation
	info.Publisher = fb2.Description.PublishInfo.Publisher
	info.ISBN = fb2.Description.PublishInfo.ISBN
	authors := make([]string, 0, len(ti.Authors))
	for _, a := range ti.Authors {
		name := strings.TrimSpace(strings.Join([]string{a.FirstName, a.MiddleName, a.LastName}, " "))
		if name == "" {
			name = a.Nickname
		}
		if name != "" {
			authors = append(authors, name)
		}
	}
	info.Author = joinUnique(authors, ", ")
	return nil
}

func inspectCBZ(filePath string, info *BookInfo) {
	archiveInfo, err := comic.ProcessArchive(filePath, comic.CoverOptions{
		MaxWidth:    coverMaxWidth,
		JPEGQuality: coverJPEGQuality,
	})
	if err != nil {
		return
	}
	info.PageCount = archiveInfo.PageCount
	info.CoverJPEG = normalizeCover(archiveInfo.CoverJPEG)
}
