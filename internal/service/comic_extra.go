package service

import (
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"izumi/config"
	"izumi/internal/opf"
	"izumi/model"

	"github.com/PuerkitoBio/goquery"
	zaplog "github.com/dokidokikoi/go-common/log/zap"
	"go.uber.org/zap"
)

func comicIsScraped(c *model.Comic) bool {
	return c != nil && (c.Scraped || c.ScrapedAt != nil)
}

func comicStem(path string) string {
	base := filepath.Base(path)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

func comicOPFPath(c *model.Comic) string {
	return filepath.Join(filepath.Dir(c.Path), comicStem(c.Path)+".opf")
}

func comicCoverSidecarPath(c *model.Comic) string {
	return filepath.Join(filepath.Dir(c.Path), comicStem(c.Path)+".jpg")
}

func comicOPFExists(c *model.Comic) bool {
	if c == nil || c.Path == "" {
		return false
	}
	_, err := os.Stat(comicOPFPath(c))
	return err == nil
}

func (s *comicSrv) ensureComicSidecars(c *model.Comic) error {
	if c == nil || c.Cover == "" || c.Path == "" {
		return nil
	}
	return copyCoverSidecar(c.Cover, comicCoverSidecarPath(c))
}

// writeComicOPF 生成 OPF，并把封面复制为与压缩包同名的 .jpg。
func (s *comicSrv) writeComicOPF(c *model.Comic) error {
	if c == nil || c.Path == "" {
		return fmt.Errorf("comic path is empty")
	}
	coverHref := ""
	if c.Cover != "" {
		dst := comicCoverSidecarPath(c)
		if err := copyCoverSidecar(c.Cover, dst); err != nil {
			zaplog.L().With(zap.String("comic", c.Name), zap.String("cover", c.Cover), zap.Error(err)).Error("copy comic cover sidecar")
		} else {
			coverHref = filepath.Base(dst)
		}
	}
	book := comicOPFBook(c, coverHref)
	return opf.Write(comicOPFPath(c), book)
}

// copyCoverSidecar 把 DataDir 中的封面复制到压缩包旁；内容一致时跳过。
func copyCoverSidecar(coverName, dst string) error {
	src := filepath.Join(config.DataDir, filepath.Base(coverName))
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if old, err := os.ReadFile(dst); err == nil && string(old) == string(data) {
		return nil
	}
	return atomicWriteFile(dst, data, 0o644)
}

func atomicWriteFile(dst string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(dst)+".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(name)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, perm); err != nil {
		return err
	}
	if err := os.Rename(name, dst); err != nil {
		return err
	}
	ok = true
	return nil
}

// comicOPFBook 按 Calibre metadata.opf 的结构组装本地 OPF 元数据。
func comicOPFBook(c *model.Comic, coverHref string) opf.Book {
	title := strings.TrimSpace(c.Name)
	if title == "" {
		title = comicStem(c.Path)
	}
	var creators, subjects []string
	seenCreator := map[string]struct{}{}
	seenSubject := map[string]struct{}{}
	publisher := ""
	series := strings.TrimSpace(c.Series)
	for _, tag := range c.Tags {
		if tag == nil {
			continue
		}
		if tag.NS == model.NS_LANUGAGE {
			continue
		}
		name := strings.TrimSpace(tag.Name)
		if name == "" {
			continue
		}
		subjectKey := strings.ToLower(name)
		if _, ok := seenSubject[subjectKey]; !ok {
			seenSubject[subjectKey] = struct{}{}
			subjects = append(subjects, name)
		}
		switch tag.NS {
		case model.NS_ARTIST:
			if _, ok := seenCreator[name]; !ok {
				seenCreator[name] = struct{}{}
				creators = append(creators, name)
			}
		case model.NS_GROUP:
			if publisher == "" {
				publisher = name
			}
		}
	}
	if publisher == "" && series != "" {
		publisher = series
	}

	var identifiers []opf.Identifier
	for _, rel := range c.RelIDs {
		scheme, value, ok := strings.Cut(rel, ":")
		if !ok || value == "" || scheme == model.REL_ID_CUSTOM {
			continue
		}
		identifiers = append(identifiers, opf.Identifier{
			Scheme: strings.ToUpper(scheme),
			Value:  value,
		})
	}

	rating := 0
	if c.Rating > 0 {
		rating = int(math.Round(c.Rating))
		if rating < 0 {
			rating = 0
		}
		if rating > 10 {
			rating = 10
		}
	}

	ts := c.UpdatedAt
	if c.ScrapedAt != nil {
		ts = *c.ScrapedAt
	}
	timestamp := ""
	if !ts.IsZero() {
		timestamp = ts.UTC().Format("2006-01-02T15:04:05.000000-07:00")
	}

	date := "0101-01-01T00:00:00+00:00"
	if !c.IssueDate.IsZero() {
		date = c.IssueDate.UTC().Format("2006-01-02T15:04:05-07:00")
	}

	lang := strings.TrimSpace(c.Language)
	if lang == "" {
		lang = "und"
	}

	return opf.Book{
		UUID:        c.UUID,
		Title:       title,
		TitleSort:   title,
		Creators:    creators,
		Publisher:   publisher,
		Subjects:    subjects,
		Description: plainText(c.Story),
		Language:    lang,
		Date:        date,
		Identifiers: identifiers,
		Rating:      rating,
		Timestamp:   timestamp,
		CoverHref:   escapeOPFHref(coverHref),
	}
}

// escapeOPFHref 把本地文件名转成 OPF/URI 安全的相对路径（空格、方括号等会被百分号编码）。
func escapeOPFHref(href string) string {
	if href == "" {
		return ""
	}
	return (&url.URL{Path: href}).String()
}

// plainText 把数据源返回的 HTML 简介转为纯文本，避免 OPF 中出现转义后的标签。
func plainText(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(s))
	if err != nil {
		return s
	}
	return strings.Join(strings.Fields(doc.Text()), " ")
}
