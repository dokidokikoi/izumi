package service

import (
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"izumi/config"
	"izumi/internal/opf"
	"izumi/model"
	"izumi/scraper"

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

func comicOPFPathForArchive(path string) string {
	return filepath.Join(filepath.Dir(path), comicStem(path)+".opf")
}

func comicOPFPath(c *model.Comic) string {
	return comicOPFPathForArchive(c.Path)
}

// readComicOPFForArchive 读取压缩包旁的 OPF 元数据文件。
func readComicOPFForArchive(path string) (*opf.Package, error) {
	return opf.ReadOPF(comicOPFPathForArchive(path))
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
	book := comicOPFPackage(c, coverHref)
	return opf.WriteOPF(comicOPFPath(c), book)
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

// comicOPFPackage 按 Calibre metadata.opf 的结构组装本地 OPF 元数据。
func comicOPFPackage(c *model.Comic, coverHref string) *opf.Package {
	titles := []string{}
	title := strings.TrimSpace(c.Name)
	if title == "" {
		title = comicStem(c.Path)
	}
	seenTitle := map[string]struct{}{}
	if title != "" {
		titles = append(titles, title)
		seenTitle[strings.ToLower(title)] = struct{}{}
	}
	for _, alias := range c.Alias {
		alias = strings.TrimSpace(alias)
		if alias == "" {
			continue
		}
		key := strings.ToLower(alias)
		if _, ok := seenTitle[key]; ok {
			continue
		}
		seenTitle[key] = struct{}{}
		titles = append(titles, alias)
	}
	var subjects []string
	creators := []opf.Person{}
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
			subjects = append(subjects, tag.NS+":"+tag.Key)
		}
		switch tag.NS {
		case model.NS_ARTIST:
			if _, ok := seenCreator[name]; !ok {
				seenCreator[name] = struct{}{}
				creators = append(creators, opf.Person{
					FileAs: name,
					Role:   "aut",
					Value:  name,
				})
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
	identifiers = append(identifiers, opf.Identifier{
		ID:     "uuid_id",
		Scheme: "uuid",
		Value:  c.UUID,
	})
	for _, rel := range c.RelIDs {
		scheme, value, ok := strings.Cut(rel, ":")
		if !ok || value == "" || scheme == model.REL_ID_CUSTOM {
			continue
		}
		identifiers = append(identifiers, opf.Identifier{
			ID:     strings.ToLower(scheme) + "_id",
			Scheme: strings.ToLower(scheme),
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

	publishers := []string{}
	if publisher = strings.TrimSpace(publisher); publisher != "" {
		publishers = append(publishers, publisher)
	}
	descriptions := []opf.Description{}
	if story := strings.TrimSpace(c.Story); story != "" {
		descriptions = append(descriptions, opf.Description{Value: story})
	}

	return &opf.Package{
		UniqueIdentifier: "uuid_id",
		Guide: opf.Guide{References: []opf.Reference{
			{
				Type:  "cover",
				Title: "封面",
				Href:  escapeOPFHref(coverHref),
			},
		}},
		Metadata: opf.Metadata{
			Identifiers:  identifiers,
			Titles:       titles,
			Category:     []string{c.Type},
			Creators:     creators,
			Publishers:   publishers,
			Subjects:     subjects,
			Descriptions: descriptions,
			Languages:    []string{lang},
			Dates:        []string{date},
			Metas: []opf.Meta{
				{
					Name:    "calibre:rating",
					Content: strconv.Itoa(rating),
				},
				{
					Name:    "calibre:timestamp",
					Content: timestamp,
				},
			},
		},
	}
}

// applyComicOPF 把 OPF 元数据加载到新扫描的 Comic 记录，并返回需要入库的标签。
// 本地文件字段（Path/FileName/Format/Size/PageCount/Cover）与本地名称保持不变。
func applyComicOPF(c *model.Comic, pkg *opf.Package) []*model.Tag {
	if c == nil || pkg == nil {
		return nil
	}
	md := pkg.Metadata

	// 标识符 -> UUID / RelIDs
	relIDs := make([]string, 0, len(md.Identifiers))
	seenRel := make(map[string]struct{}, len(md.Identifiers))
	uuidValue := ""
	for _, id := range md.Identifiers {
		scheme := strings.ToLower(strings.TrimSpace(id.Scheme))
		value := strings.TrimSpace(id.Value)
		if value == "" {
			continue
		}
		if scheme == "" && strings.EqualFold(strings.TrimSpace(id.ID), strings.TrimSpace(pkg.UniqueIdentifier)) {
			scheme = "uuid"
		}
		switch scheme {
		case "uuid":
			if uuidValue == "" {
				uuidValue = value
			}
		case "", "calibre", model.REL_ID_CUSTOM:
			continue
		default:
			rel := scheme + ":" + value
			if _, ok := seenRel[rel]; ok {
				continue
			}
			seenRel[rel] = struct{}{}
			relIDs = append(relIDs, rel)
		}
	}
	if uuidValue != "" {
		c.UUID = uuidValue
	}
	c.RelIDs = relIDs
	c.Links = comicLinksFromRelIDs(relIDs)
	if len(c.RelIDs) > 0 {
		c.Scraped = true
	}

	// 标题：本地名称保持压缩包文件名，其余标题写入别名。
	titleSeen := map[string]struct{}{}
	if localName := strings.TrimSpace(c.Name); localName != "" {
		titleSeen[strings.ToLower(localName)] = struct{}{}
	}
	titles := make([]string, 0, len(md.Titles))
	for _, raw := range md.Titles {
		title := strings.TrimSpace(raw)
		if title == "" {
			continue
		}
		key := strings.ToLower(title)
		if _, ok := titleSeen[key]; ok {
			continue
		}
		titleSeen[key] = struct{}{}
		titles = append(titles, title)
	}
	if strings.TrimSpace(c.Name) == "" && len(titles) > 0 {
		c.Name = titles[0]
		titles = titles[1:]
	}
	c.Alias = titles

	if len(pkg.Metadata.Category) > 0 {
		c.Type = pkg.Metadata.Category[0]
	}

	// 语言
	for _, raw := range md.Languages {
		lang := strings.TrimSpace(raw)
		if lang == "" || strings.EqualFold(lang, "und") || strings.EqualFold(lang, "unknow") {
			continue
		}
		c.Language = lang
		break
	}

	// 出版日期（忽略占位值 0101-01-01）
	for _, raw := range md.Dates {
		raw = strings.TrimSpace(raw)
		if raw == "" || strings.HasPrefix(raw, "0101-01-01") {
			continue
		}
		t, err := parseComicDate(raw)
		if err == nil && !t.IsZero() {
			c.IssueDate = t
			break
		}
	}

	// 简介
	for _, desc := range md.Descriptions {
		if story := strings.TrimSpace(desc.Value); story != "" {
			c.Story = story
			break
		}
	}

	// 自定义元数据：评分与时间
	scrapedAt := time.Time{}
	for _, metaItem := range md.Metas {
		name := strings.ToLower(strings.TrimSpace(metaItem.Name))
		content := strings.TrimSpace(metaItem.Content)
		if content == "" {
			content = strings.TrimSpace(metaItem.Value)
		}
		if content == "" {
			continue
		}
		switch name {
		case "calibre:rating":
			if v, err := strconv.ParseFloat(content, 64); err == nil {
				if v < 0 {
					v = 0
				}
				if v > 10 {
					v = 10
				}
				c.Rating = v
			}
		case "calibre:timestamp":
			if t, err := parseComicDate(content); err == nil && !t.IsZero() {
				scrapedAt = t
			}
		}
	}
	ts := time.Now()
	if !scrapedAt.IsZero() {
		ts = scrapedAt
	}
	c.ScrapedAt = &ts

	// 标签：subjects + creators
	tags := make([]*model.Tag, 0, len(md.Subjects)+len(md.Creators))
	tagSeen := map[string]struct{}{}
	addTag := func(t *model.Tag) *model.Tag {
		t = normalizeComicTag(t)
		if t == nil {
			return nil
		}
		key := t.NS + ":" + t.Key
		if _, ok := tagSeen[key]; ok {
			return nil
		}
		tagSeen[key] = struct{}{}
		tags = append(tags, t)
		return t
	}
	var artistTags []*model.Tag
	for _, raw := range md.Subjects {
		t := addTag(parseComicOPFSubject(raw))
		if t != nil && t.NS == model.NS_ARTIST {
			artistTags = append(artistTags, t)
		}
	}
	// creators 对应 artist 标签：优先复用 subjects 中同 key/同名的 artist 标签，
	// 否则复用 writer 写入的、仅由 key 还原名称的占位 artist 标签，避免重复。
	usedArtist := make(map[*model.Tag]bool, len(artistTags))
	for _, person := range md.Creators {
		name := strings.TrimSpace(person.Value)
		if name == "" {
			name = strings.TrimSpace(person.FileAs)
		}
		if name == "" {
			continue
		}
		nameKey := scraper.TagKey(name)
		var target *model.Tag
		for _, t := range artistTags {
			if usedArtist[t] {
				continue
			}
			if t.Key == nameKey || strings.EqualFold(t.Name, name) {
				target = t
				break
			}
		}
		if target == nil {
			for _, t := range artistTags {
				if usedArtist[t] {
					continue
				}
				if t.Name == strings.ReplaceAll(t.Key, "_", " ") {
					target = t
					break
				}
			}
		}
		if target != nil {
			target.Name = name
			usedArtist[target] = true
			continue
		}
		addTag(scraper.NewTag(model.NS_ARTIST, nameKey, name))
	}

	publisher := ""
	for _, raw := range md.Publishers {
		if v := strings.TrimSpace(raw); v != "" {
			publisher = v
			break
		}
	}
	var groupTags []*model.Tag
	for _, t := range tags {
		if t.NS == model.NS_GROUP {
			groupTags = append(groupTags, t)
		}
	}
	if publisher != "" && len(groupTags) == 1 {
		gt := groupTags[0]
		if gt.Key == scraper.TagKey(publisher) || gt.Name == strings.ReplaceAll(gt.Key, "_", " ") {
			gt.Name = publisher
		}
	}

	for _, t := range tags {
		if t.NS == model.NS_PARODY {
			if strings.TrimSpace(c.Series) == "" {
				c.Series = t.Name
			}
			break
		}
	}
	if strings.TrimSpace(c.Series) == "" && len(groupTags) == 0 && publisher != "" {
		// writer 在没有 group 标签时把 Series 写入 Publisher。
		c.Series = publisher
	}
	return tags
}

// parseComicOPFSubject 解析 subject：新格式为 ns:key，旧格式为纯标签名。
func parseComicOPFSubject(raw string) *model.Tag {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if ns, key, ok := strings.Cut(raw, ":"); ok {
		ns = strings.ToLower(strings.TrimSpace(ns))
		key = strings.TrimSpace(key)
		if key != "" && isComicTagNamespace(ns) {
			return scraper.NewTag(ns, key, strings.ReplaceAll(key, "_", " "))
		}
	}
	return scraper.NewTag(model.NS_OTHER, scraper.TagKey(raw), raw)
}

func isComicTagNamespace(ns string) bool {
	switch ns {
	case model.NS_RECLASS, model.NS_LANUGAGE, model.NS_PARODY, model.NS_CHARACTER,
		model.NS_GROUP, model.NS_ARTIST, model.NS_COSPLAYER, model.NS_MALE,
		model.NS_FEMALE, model.NS_MIXED, model.NS_OTHER, model.NS_LOCATION:
		return true
	default:
		return false
	}
}

// comicLinksFromRelIDs 根据来源 ID 拼出数据源链接。
func comicLinksFromRelIDs(relIDs []string) []model.Link {
	links := make([]model.Link, 0, len(relIDs))
	seen := map[string]struct{}{}
	for _, rel := range relIDs {
		scheme, value, ok := strings.Cut(rel, ":")
		if !ok {
			continue
		}
		scheme = strings.ToLower(strings.TrimSpace(scheme))
		value = strings.TrimSpace(value)
		if scheme == "" || value == "" || scheme == model.REL_ID_CUSTOM {
			continue
		}
		uri, name := comicSourceLink(scheme, value)
		if uri == "" {
			continue
		}
		if _, ok := seen[uri]; ok {
			continue
		}
		seen[uri] = struct{}{}
		links = append(links, model.Link{
			Name: name,
			Url:  uri,
			Type: model.LinkTypeSource,
		})
	}
	return links
}

func comicSourceLink(scheme, value string) (string, string) {
	switch scheme {
	case "ehentai", "e-hentai":
		parts := strings.Split(value, "_")
		if len(parts) >= 2 && parts[0] != "" && parts[1] != "" {
			return "https://e-hentai.org/g/" + parts[0] + "/" + parts[1] + "/", "ehentai"
		}
		return "https://e-hentai.org/g/" + value + "/", "ehentai"
	case "nhentai":
		return "https://nhentai.net/g/" + strings.Trim(value, "/") + "/", "nhentai"
	case "hitomi":
		id := strings.TrimSuffix(strings.Trim(value, "/"), ".html")
		return "https://hitomi.la/galleries/" + id + ".html", "hitomi"
	case "dlsite":
		return "https://www.dlsite.com/maniax/work/=/product_id/" + value + ".html", "dlsite"
	default:
		return "", ""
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
