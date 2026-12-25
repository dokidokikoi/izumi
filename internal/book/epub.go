package book

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"net/url"
	"path"
	"strings"
)

const maxEPUBTextBytes = 8 << 20

type epubContainer struct {
	Rootfiles []struct {
		FullPath  string `xml:"full-path,attr"`
		MediaType string `xml:"media-type,attr"`
	} `xml:"rootfiles>rootfile"`
}

type epubPackage struct {
	Metadata struct {
		Titles       []string `xml:"title"`
		Creators     []string `xml:"creator"`
		Descriptions []string `xml:"description"`
		Languages    []string `xml:"language"`
		Publishers   []string `xml:"publisher"`
		Identifiers  []string `xml:"identifier"`
		Metas        []struct {
			Name     string `xml:"name,attr"`
			Content  string `xml:"content,attr"`
			Property string `xml:"property,attr"`
			Value    string `xml:",chardata"`
		} `xml:"meta"`
	} `xml:"metadata"`
	Manifest struct {
		Items []struct {
			ID         string `xml:"id,attr"`
			Href       string `xml:"href,attr"`
			MediaType  string `xml:"media-type,attr"`
			Properties string `xml:"properties,attr"`
		} `xml:"item"`
	} `xml:"manifest"`
	Spine struct {
		ItemRefs []struct {
			IDRef string `xml:"idref,attr"`
		} `xml:"itemref"`
	} `xml:"spine"`
}

func inspectEPUB(filePath string, info *BookInfo) error {
	zr, err := zip.OpenReader(filePath)
	if err != nil {
		return err
	}
	defer zr.Close()

	opfPath := ""
	if cf, err := findZipEntry(zr, "META-INF/container.xml"); err == nil {
		data, rerr := readZipEntryLimited(cf, maxEPUBTextBytes)
		if rerr == nil {
			var container epubContainer
			if xml.Unmarshal(data, &container) == nil {
				for _, rf := range container.Rootfiles {
					if strings.TrimSpace(rf.FullPath) != "" {
						opfPath = strings.TrimSpace(rf.FullPath)
						break
					}
				}
			}
		}
	}
	if opfPath == "" {
		// 回退：找到压缩包内第一个 .opf 文件。
		for _, f := range zr.File {
			if strings.EqualFold(path.Ext(f.Name), ".opf") {
				opfPath = f.Name
				break
			}
		}
	}
	if opfPath == "" {
		return errors.New("epub 缺少 opf 文件")
	}
	opfFile, err := findZipEntry(zr, opfPath)
	if err != nil {
		return err
	}
	opfData, err := readZipEntryLimited(opfFile, maxEPUBTextBytes)
	if err != nil {
		return err
	}
	var pkg epubPackage
	if err := xml.Unmarshal(opfData, &pkg); err != nil {
		return err
	}

	md := pkg.Metadata
	if len(md.Titles) > 0 {
		info.Title = firstNonEmpty(md.Titles)
	}
	if len(md.Creators) > 0 {
		info.Author = joinUnique(md.Creators, ", ")
	}
	if len(md.Descriptions) > 0 {
		info.Description = firstNonEmpty(md.Descriptions)
	}
	if len(md.Languages) > 0 {
		info.Language = firstNonEmpty(md.Languages)
	}
	if len(md.Publishers) > 0 {
		info.Publisher = firstNonEmpty(md.Publishers)
	}
	info.ISBN = extractISBN(md.Identifiers)
	if len(pkg.Spine.ItemRefs) > 0 {
		info.PageCount = len(pkg.Spine.ItemRefs)
	} else {
		info.PageCount = len(pkg.Manifest.Items)
	}

	coverHref := findEPUBCoverHref(md.Metas, pkg.Manifest.Items)
	if coverHref != "" {
		coverPath := resolveEPUBPath(opfPath, coverHref)
		if cf, err := findZipEntry(zr, coverPath); err == nil {
			data, rerr := readZipEntryLimited(cf, maxCoverBytes)
			if rerr == nil {
				info.CoverJPEG = normalizeCover(data)
			}
		}
	}
	return nil
}

func findEPUBCoverHref(metas []struct {
	Name     string `xml:"name,attr"`
	Content  string `xml:"content,attr"`
	Property string `xml:"property,attr"`
	Value    string `xml:",chardata"`
}, items []struct {
	ID         string `xml:"id,attr"`
	Href       string `xml:"href,attr"`
	MediaType  string `xml:"media-type,attr"`
	Properties string `xml:"properties,attr"`
}) string {
	// 1. EPUB3 properties="cover-image"
	for _, it := range items {
		if hasToken(it.Properties, "cover-image") && it.Href != "" {
			return it.Href
		}
	}
	// 2. EPUB2 <meta name="cover" content="item-id">
	coverID := ""
	for _, m := range metas {
		if strings.EqualFold(strings.TrimSpace(m.Name), "cover") && strings.TrimSpace(m.Content) != "" {
			coverID = strings.TrimSpace(m.Content)
			break
		}
	}
	if coverID != "" {
		for _, it := range items {
			if it.ID == coverID && it.Href != "" {
				return it.Href
			}
		}
	}
	// 3. id 或文件名包含 cover 的图片
	for _, it := range items {
		if it.Href == "" || (it.MediaType != "" && !strings.HasPrefix(it.MediaType, "image/")) {
			continue
		}
		id := strings.ToLower(it.ID)
		href := strings.ToLower(it.Href)
		if id == "cover" || id == "cover-image" || strings.Contains(href, "cover") {
			return it.Href
		}
	}
	return ""
}

func hasToken(value, token string) bool {
	for _, part := range strings.Fields(value) {
		if part == token {
			return true
		}
	}
	return false
}

func resolveEPUBPath(opfPath, href string) string {
	if idx := strings.IndexAny(href, "#?"); idx >= 0 {
		href = href[:idx]
	}
	if decoded, err := url.PathUnescape(href); err == nil {
		href = decoded
	}
	href = strings.TrimPrefix(href, "/")
	return path.Clean(path.Join(path.Dir(opfPath), href))
}

func firstNonEmpty(list []string) string {
	for _, s := range list {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func joinUnique(list []string, sep string) string {
	seen := make(map[string]struct{}, len(list))
	out := make([]string, 0, len(list))
	for _, s := range list {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		key := strings.ToLower(s)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, s)
	}
	return strings.Join(out, sep)
}

func extractISBN(identifiers []string) string {
	fallback := ""
	for _, raw := range identifiers {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		lower := strings.ToLower(v)
		if strings.Contains(lower, "isbn") {
			v = strings.TrimSpace(v[strings.Index(strings.ToLower(v), "isbn")+4:])
			v = strings.TrimLeft(v, ":- ")
			if v != "" {
				return v
			}
		}
		if fallback == "" {
			digits := 0
			for _, r := range v {
				if r >= '0' && r <= '9' || r == '-' || r == 'X' || r == 'x' {
					digits++
				}
			}
			if digits == len(v) && (len(strings.ReplaceAll(v, "-", "")) == 10 || len(strings.ReplaceAll(v, "-", "")) == 13) {
				fallback = v
			}
		}
	}
	return fallback
}

func findZipEntry(zr *zip.ReadCloser, name string) (*zip.File, error) {
	name = strings.TrimPrefix(path.Clean("/"+name), "/")
	for _, f := range zr.File {
		if strings.EqualFold(f.Name, name) {
			return f, nil
		}
	}
	return nil, osErrNotExist
}

var osErrNotExist = errors.New("file not found in archive")

func readZipEntryLimited(f *zip.File, limit int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return readAllLimited(rc, limit)
}
