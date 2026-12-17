package hitomi

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"izumi/internal/handler"
	"izumi/model"
	"izumi/scraper"
	"izumi/scraper/httpx"

	zaplog "github.com/dokidokikoi/go-common/log/zap"
	"github.com/pkg/errors"
	"go.uber.org/zap"
)

const Name = "hitomi"

// HeliotropeDomain 是 Hitomi 的公共镜像 API；改成 var 便于测试或切换镜像。
var HeliotropeDomain = "https://heliotrope.saebasol.org"

var digitsPattern = regexp.MustCompile(`\d+`)

type Hitomi struct {
	sync.RWMutex
	name    string
	Headers map[string]string
	Proxy   string
	logger  *zap.Logger
	http    *httpx.Client
}

func NewHitomi(header map[string]string, proxy string) *Hitomi {
	if header == nil {
		header = map[string]string{}
	}
	return &Hitomi{
		name:    Name,
		Headers: header,
		Proxy:   proxy,
		logger:  zaplog.L().Named(Name),
		http:    httpx.New(Name, proxy),
	}
}

func (h *Hitomi) GetName() string { return h.name }

func (h *Hitomi) SetHeader(header map[string]string) {
	h.Lock()
	maps.Copy(h.Headers, header)
	h.Unlock()
}

func (h *Hitomi) SetProxy(proxy string) {
	h.Lock()
	h.Proxy = proxy
	h.Unlock()
	h.http.SetProxy(proxy)
}

func (h *Hitomi) DoReq(method, uri string, header map[string]string, body any) ([]byte, error) {
	headers := map[string]string{"Accept": "application/json"}
	h.RLock()
	maps.Copy(headers, h.Headers)
	h.RUnlock()
	maps.Copy(headers, header)

	resp, err := h.http.Do(method, uri, headers, body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode()/100 != 2 {
		s := resp.String()
		if len(s) > 512 {
			s = s[:512]
		}
		return nil, errors.Errorf("status code: %d, body: %s", resp.StatusCode(), s)
	}
	return resp.Bytes(), nil
}

type Info struct {
	ID         int64    `json:"id"`
	Title      string   `json:"title"`
	Artists    []string `json:"artists"`
	Groups     []string `json:"groups"`
	Type       string   `json:"type"`
	Language   string   `json:"language"`
	Series     []string `json:"series"`
	Characters []string `json:"characters"`
	Tags       []string `json:"tags"`
	Date       string   `json:"date"`
}

type searchResp struct {
	Count   int    `json:"count"`
	Results []Info `json:"results"`
}

func (h *Hitomi) SearchComic(keyword string, page int) ([]*scraper.SearchItem, error) {
	if page < 1 {
		page = 1
	}
	uri := fmt.Sprintf("%s/api/hitomi/search?offset=%d", HeliotropeDomain, page)
	data, err := h.DoReq(http.MethodPost, uri, nil, map[string]any{"query": []string{keyword}})
	if err != nil {
		return nil, err
	}
	var resp searchResp
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, err
	}
	items := make([]*scraper.SearchItem, 0, len(resp.Results))
	for i := range resp.Results {
		info := &resp.Results[i]
		summary := []string{}
		if len(info.Artists) > 0 {
			summary = append(summary, "artists="+strings.Join(info.Artists, ","))
		}
		if len(info.Groups) > 0 {
			summary = append(summary, "groups="+strings.Join(info.Groups, ","))
		}
		if info.Type != "" {
			summary = append(summary, "type="+info.Type)
		}
		if info.Language != "" {
			summary = append(summary, "language="+info.Language)
		}
		items = append(items, &scraper.SearchItem{
			Name:        strings.TrimSpace(info.Title),
			Key:         strconv.FormatInt(info.ID, 10),
			URl:         fmt.Sprintf("https://hitomi.la/galleries/%d.html", info.ID),
			Summary:     strings.Join(summary, " "),
			ScraperName: h.name,
		})
	}
	return items, nil
}

type rawGalleryInfo struct {
	Date              string  `json:"date"`
	GalleryURL        string  `json:"galleryurl"`
	ID                int64   `json:"id"`
	JapaneseTitle     *string `json:"japanese_title"`
	LanguageLocalname string  `json:"language_localname"`
	LanguageURL       string  `json:"language_url"`
	Language          string  `json:"language"`
	Title             string  `json:"title"`
	Type              string  `json:"type"`
	Video             *string `json:"video"`
	VideoFilename     *string `json:"videofilename"`
	Blocked           bool    `json:"blocked"`
	DatePublished     *string `json:"datepublished"`
	Artists           []struct {
		Artist string `json:"artist"`
		URL    string `json:"url"`
	} `json:"artists"`
	Characters []struct {
		Character string `json:"character"`
		URL       string `json:"url"`
	} `json:"characters"`
	Files []struct {
		HasAVIF bool   `json:"hasavif"`
		Hash    string `json:"hash"`
		Height  int    `json:"height"`
		Name    string `json:"name"`
		Width   int    `json:"width"`
		HasJXL  bool   `json:"hasjxl"`
		HasWebP bool   `json:"haswebp"`
		Single  bool   `json:"single"`
	} `json:"files"`
	Groups []struct {
		Group string `json:"group"`
		URL   string `json:"url"`
	} `json:"groups"`
	Languages []struct {
		GalleryID         int64  `json:"galleryid"`
		LanguageLocalname string `json:"language_localname"`
		Name              string `json:"name"`
		URL               string `json:"url"`
	} `json:"languages"`
	Parodys []struct {
		Parody string `json:"parody"`
		URL    string `json:"url"`
	} `json:"parodys"`
	Related      []int64 `json:"related"`
	SceneIndexes []int   `json:"scene_indexes"`
	Tags         []struct {
		Tag    string `json:"tag"`
		URL    string `json:"url"`
		Female bool   `json:"female"`
		Male   bool   `json:"male"`
	} `json:"tags"`
}

func (h *Hitomi) GetComicItem(uri string) (*scraper.ComicItem, error) {
	id := extractID(uri)
	if id == "" {
		return nil, errors.Errorf("无法从 URL 解析 hitomi id: %s", uri)
	}
	if item, err := h.getGalleryInfo(id); err == nil {
		return item, nil
	} else {
		h.logger.Debug("hitomi galleryinfo failed, fallback to info", zap.String("id", id), zap.Error(err))
	}
	return h.getInfo(id)
}

func (h *Hitomi) getGalleryInfo(id string) (*scraper.ComicItem, error) {
	data, err := h.DoReq(http.MethodGet, HeliotropeDomain+"/api/hitomi/galleryinfo/"+id, nil, nil)
	if err != nil {
		return nil, err
	}
	var g rawGalleryInfo
	if err := json.Unmarshal(data, &g); err != nil {
		return nil, err
	}
	pageURL := strings.TrimRight(HeliotropeDomain, "/") + "/api/hitomi/galleryinfo/" + id
	sourceCover := h.thumbnailURL(id)
	vo := handler.ComicVo{
		RelIDs:    []string{Name + ":" + id},
		Name:      strings.TrimSpace(g.Title),
		PageCount: len(g.Files),
		Cover:     sourceCover,
		Links: []model.Link{{
			Name: Name,
			Url:  galleryWebURL(g.GalleryURL, g.ID),
			Type: model.LinkTypeSource,
		}},
	}
	if g.JapaneseTitle != nil {
		vo.Alias = uniqueNonEmpty(*g.JapaneseTitle)
	}
	vo.Type = strings.ToLower(strings.TrimSpace(g.Type))
	vo.Language = scraper.LanguageCode(g.Language)
	if d := parseDate(g.DatePublished, "2006-01-02"); !d.IsZero() {
		vo.IssueDate = d
	} else if d := parseDate(&g.Date, "2006-01-02T15:04:05"); !d.IsZero() {
		vo.IssueDate = d
	}
	for _, a := range g.Artists {
		vo.Tags = append(vo.Tags, scraper.NewTag(model.NS_ARTIST, scraper.TagKey(a.Artist), a.Artist))
	}
	for _, gr := range g.Groups {
		vo.Tags = append(vo.Tags, scraper.NewTag(model.NS_GROUP, scraper.TagKey(gr.Group), gr.Group))
	}
	for _, p := range g.Parodys {
		vo.Tags = append(vo.Tags, scraper.NewTag(model.NS_PARODY, scraper.TagKey(p.Parody), p.Parody))
		if vo.Series == "" {
			vo.Series = strings.TrimSpace(p.Parody)
		}
	}
	for _, c := range g.Characters {
		vo.Tags = append(vo.Tags, scraper.NewTag(model.NS_CHARACTER, scraper.TagKey(c.Character), c.Character))
	}
	for _, t := range g.Tags {
		ns := model.NS_OTHER
		if t.Female {
			ns = model.NS_FEMALE
		} else if t.Male {
			ns = model.NS_MALE
		}
		name := strings.ReplaceAll(t.Tag, "_", " ")
		vo.Tags = append(vo.Tags, scraper.NewTag(ns, scraper.TagKey(t.Tag), name))
	}
	firstHash := ""
	if len(g.Files) > 0 {
		firstHash = g.Files[0].Hash
	}
	other := map[string]any{
		"id":                 g.ID,
		"galleryurl":         g.GalleryURL,
		"galleryinfo_api":    pageURL,
		"date":               g.Date,
		"datepublished":      stringPtr(g.DatePublished),
		"language":           g.Language,
		"language_localname": g.LanguageLocalname,
		"blocked":            g.Blocked,
		"video":              stringPtr(g.Video),
		"videofilename":      stringPtr(g.VideoFilename),
		"page_count":         len(g.Files),
		"first_file_hash":    firstHash,
		"languages":          g.Languages,
		"related":            g.Related,
		"scene_indexes":      g.SceneIndexes,
		"cover":              sourceCover,
		"url":                galleryWebURL(g.GalleryURL, g.ID),
	}
	if b, err := json.Marshal(other); err == nil {
		vo.OtherInfo = string(b)
	}
	return &scraper.ComicItem{ComicVo: vo, ScraperName: h.name}, nil
}

func (h *Hitomi) getInfo(id string) (*scraper.ComicItem, error) {
	data, err := h.DoReq(http.MethodGet, HeliotropeDomain+"/api/hitomi/info/"+id, nil, nil)
	if err != nil {
		return nil, err
	}
	var info Info
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, err
	}
	sourceCover := h.thumbnailURL(id)
	vo := handler.ComicVo{
		RelIDs: []string{Name + ":" + id},
		Name:   strings.TrimSpace(info.Title),
		Cover:  sourceCover,
		Links: []model.Link{{
			Name: Name,
			Url:  fmt.Sprintf("https://hitomi.la/galleries/%d.html", info.ID),
			Type: model.LinkTypeSource,
		}},
	}
	vo.Type = strings.ToLower(strings.TrimSpace(info.Type))
	//vo.Language = scraper.LanguageCode(info.Language)
	if d := parseDate(&info.Date, "2006-01-02T15:04:05"); !d.IsZero() {
		vo.IssueDate = d
	}
	for _, a := range info.Artists {
		vo.Tags = append(vo.Tags, scraper.NewTag(model.NS_ARTIST, scraper.TagKey(a), a))
	}
	for _, g := range info.Groups {
		vo.Tags = append(vo.Tags, scraper.NewTag(model.NS_GROUP, scraper.TagKey(g), g))
	}
	for _, s := range info.Series {
		vo.Tags = append(vo.Tags, scraper.NewTag(model.NS_PARODY, scraper.TagKey(s), s))
		if vo.Series == "" {
			vo.Series = strings.TrimSpace(s)
		}
	}
	for _, c := range info.Characters {
		vo.Tags = append(vo.Tags, scraper.NewTag(model.NS_CHARACTER, scraper.TagKey(c), c))
	}
	for _, raw := range info.Tags {
		parts := strings.SplitN(raw, ":", 2)
		ns := model.NS_RECLASS
		value := raw
		if len(parts) == 2 {
			value = parts[1]
			switch parts[0] {
			case "female":
				ns = model.NS_FEMALE
			case "male":
				ns = model.NS_MALE
			}
		}
		name := strings.ReplaceAll(value, "_", " ")
		vo.Tags = append(vo.Tags, scraper.NewTag(ns, scraper.TagKey(value), name))
	}
	other := map[string]any{
		"id":       info.ID,
		"date":     info.Date,
		"type":     info.Type,
		"language": info.Language,
		"cover":    sourceCover,
		"url":      fmt.Sprintf("https://hitomi.la/galleries/%d.html", info.ID),
		"fallback": "info",
	}
	if b, err := json.Marshal(other); err == nil {
		vo.OtherInfo = string(b)
	}
	return &scraper.ComicItem{ComicVo: vo, ScraperName: h.name}, nil
}

func (h *Hitomi) thumbnailURL(id string) string {
	uri := fmt.Sprintf("%s/api/hitomi/thumbnail/%s?size=big&single=true", HeliotropeDomain, id)
	data, err := h.DoReq(http.MethodGet, uri, nil, nil)
	if err != nil {
		return ""
	}
	var items []struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(data, &items); err != nil || len(items) == 0 {
		return ""
	}
	return strings.TrimSpace(items[0].URL)
}

func extractID(uri string) string {
	ids := digitsPattern.FindAllString(uri, -1)
	if len(ids) == 0 {
		return ""
	}
	return ids[len(ids)-1]
}

func galleryWebURL(relative string, id int64) string {
	relative = strings.TrimSpace(relative)
	if relative == "" {
		return fmt.Sprintf("https://hitomi.la/galleries/%d.html", id)
	}
	if strings.HasPrefix(relative, "http://") || strings.HasPrefix(relative, "https://") {
		return relative
	}
	return "https://hitomi.la/" + strings.TrimLeft(relative, "/")
}

func parseDate(value *string, layout string) time.Time {
	if value == nil || strings.TrimSpace(*value) == "" {
		return time.Time{}
	}
	t, err := time.Parse(layout, strings.TrimSpace(*value))
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

func stringPtr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func uniqueNonEmpty(values ...string) []string {
	seen := map[string]struct{}{}
	res := []string{}
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if _, ok := seen[strings.ToLower(v)]; ok {
			continue
		}
		seen[strings.ToLower(v)] = struct{}{}
		res = append(res, v)
	}
	return res
}
