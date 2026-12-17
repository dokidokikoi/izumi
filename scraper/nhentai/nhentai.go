package nhentai

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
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

const (
	Name          = "nhentai"
	NHentaiDomain = "https://nhentai.net"
	nhentaiAPI    = NHentaiDomain + "/api/v2"
)

var (
	detailIDPattern = regexp.MustCompile(`/g/(\d+)`)
	anyIntPattern   = regexp.MustCompile(`\d+`)
)

type NHentai struct {
	sync.RWMutex
	name    string
	Headers map[string]string
	Proxy   string
	logger  *zap.Logger
	http    *httpx.Client
}

func NewNHentai(header map[string]string, proxy string) *NHentai {
	if header == nil {
		header = map[string]string{}
	}
	return &NHentai{
		name:    Name,
		Headers: header,
		Proxy:   proxy,
		logger:  zaplog.L().Named(Name),
		http:    httpx.New(Name, proxy),
	}
}

func (h *NHentai) GetName() string { return h.name }

func (h *NHentai) SetHeader(header map[string]string) {
	h.Lock()
	maps.Copy(h.Headers, header)
	h.Unlock()
}

func (h *NHentai) SetProxy(proxy string) {
	h.Lock()
	h.Proxy = proxy
	h.Unlock()
	h.http.SetProxy(proxy)
}

func (h *NHentai) DoReq(method, uri string, header map[string]string, body any) ([]byte, error) {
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

type (
	nhentaiSearchItem struct {
		ID              int64   `json:"id"`
		MediaID         string  `json:"media_id"`
		EnglishTitle    string  `json:"english_title"`
		JapaneseTitle   string  `json:"japanese_title"`
		Thumbnail       string  `json:"thumbnail"`
		ThumbnailWidth  int64   `json:"thumbnail_width"`
		ThumbnailHeight int64   `json:"thumbnail_height"`
		NumPages        int     `json:"num_pages"`
		TagIDs          []int64 `json:"tag_ids"`
		Blacklisted     bool    `json:"blacklisted"`
	}
	nhentaiSearchResp struct {
		Result  []nhentaiSearchItem `json:"result"`
		NumPage int                 `json:"num_pages"`
		PerPage int                 `json:"per_page"`
		Total   int                 `json:"total"`
		Error   string              `json:"error"`
	}
	nhentaiDetailResp struct {
		ID        int64  `json:"id"`
		MediaID   string `json:"media_id"`
		Scanlator string `json:"scanlator"`
		Title     struct {
			English  string `json:"english"`
			Japanese string `json:"japanese"`
			Pretty   string `json:"pretty"`
		} `json:"title"`
		Cover struct {
			Path string `json:"path"`
		} `json:"cover"`
		Thumbnail struct {
			Path string `json:"path"`
		} `json:"thumbnail"`
		Tags []struct {
			ID    int64  `json:"id"`
			Type  string `json:"type"`
			Name  string `json:"name"`
			Slug  string `json:"slug"`
			URL   string `json:"url"`
			Count int    `json:"count"`
		} `json:"tags"`
		UploadDate   int64  `json:"upload_date"`
		NumPages     int    `json:"num_pages"`
		NumFavorites int    `json:"num_favorites"`
		Error        string `json:"error"`
	}
)

func (h *NHentai) SearchComic(keyword string, page int) ([]*scraper.SearchItem, error) {
	if page < 1 {
		page = 1
	}
	q := url.Values{}
	q.Set("query", keyword)
	q.Set("sort", "date")
	q.Set("page", strconv.Itoa(page))
	data, err := h.DoReq(http.MethodGet, nhentaiAPI+"/search?"+q.Encode(), nil, nil)
	if err != nil {
		return nil, err
	}
	var result nhentaiSearchResp
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	if result.Error != "" {
		return nil, errors.New(result.Error)
	}
	items := make([]*scraper.SearchItem, 0, len(result.Result))
	for _, r := range result.Result {
		if r.Blacklisted {
			continue
		}
		name := strings.TrimSpace(r.EnglishTitle)
		if name == "" {
			name = strings.TrimSpace(r.JapaneseTitle)
		}
		items = append(items, &scraper.SearchItem{
			Name:        name,
			Key:         strconv.FormatInt(r.ID, 10),
			URl:         fmt.Sprintf("%s/g/%d/", NHentaiDomain, r.ID),
			Summary:     fmt.Sprintf("pages=%d", r.NumPages),
			Cover:       nhentaiImageURL(r.Thumbnail),
			ScraperName: h.name,
		})
	}
	return items, nil
}

func (h *NHentai) GetComicItem(uri string) (*scraper.ComicItem, error) {
	id := extractID(uri)
	if id == "" {
		return nil, errors.Errorf("无法从 URL 解析 nhentai id: %s", uri)
	}
	data, err := h.DoReq(http.MethodGet, nhentaiAPI+"/galleries/"+id, nil, nil)
	if err != nil {
		return nil, err
	}
	var detail nhentaiDetailResp
	if err := json.Unmarshal(data, &detail); err != nil {
		return nil, err
	}
	if detail.Error != "" {
		return nil, errors.New(detail.Error)
	}
	galleryURL := fmt.Sprintf("%s/g/%d/", NHentaiDomain, detail.ID)
	coverURL := nhentaiImageURL(detail.Cover.Path)
	vo := handler.ComicVo{
		RelIDs:    []string{fmt.Sprintf("%s:%d", Name, detail.ID)},
		Name:      firstNonEmpty(detail.Title.Japanese, detail.Title.English, detail.Title.Pretty),
		Alias:     uniqueStrings(detail.Title.Japanese, detail.Title.Pretty, detail.Title.English),
		PageCount: detail.NumPages,
		Favorites: detail.NumFavorites,
		Cover:     coverURL,
		Links: []model.Link{{
			Name: Name,
			Url:  galleryURL,
			Type: model.LinkTypeSource,
		}},
	}
	if detail.UploadDate > 0 {
		vo.IssueDate = time.Unix(detail.UploadDate, 0).UTC()
	}
	for _, tag := range detail.Tags {
		name := strings.TrimSpace(tag.Name)
		key := scraper.TagKey(name)
		if key == "" {
			key = scraper.TagKey(tag.Slug)
		}
		switch tag.Type {
		case "category":
			vo.Type = strings.ToLower(name)
		case "parody":
			vo.Tags = append(vo.Tags, scraper.NewTag(model.NS_PARODY, key, name))
			if vo.Series == "" {
				vo.Series = name
			}
		case "language":
			if !strings.EqualFold(name, "translated") && vo.Language == "" {
				vo.Language = scraper.LanguageCode(name)
			}
			continue
		default:
			vo.Tags = append(vo.Tags, scraper.NewTag(nhentaiTagNS(tag.Type), key, name))
		}
	}
	vo.Alias = removeString(vo.Alias, vo.Name)

	other := map[string]any{
		"id":            detail.ID,
		"media_id":      detail.MediaID,
		"scanlator":     detail.Scanlator,
		"upload_date":   detail.UploadDate,
		"num_pages":     detail.NumPages,
		"num_favorites": detail.NumFavorites,
		"cover":         coverURL,
		"url":           galleryURL,
	}
	if b, err := json.Marshal(other); err == nil {
		vo.OtherInfo = string(b)
	}
	return &scraper.ComicItem{ComicVo: vo, ScraperName: h.name}, nil
}

func nhentaiTagNS(typ string) string {
	switch typ {
	case "artist":
		return model.NS_ARTIST
	case "group":
		return model.NS_GROUP
	case "parody":
		return model.NS_PARODY
	case "character":
		return model.NS_CHARACTER
	case "language":
		return model.NS_LANUGAGE
	default:
		return model.NS_RECLASS
	}
}

func extractID(uri string) string {
	if m := detailIDPattern.FindStringSubmatch(uri); len(m) > 1 {
		return m[1]
	}
	if m := anyIntPattern.FindAllString(uri, -1); len(m) > 0 {
		return m[len(m)-1]
	}
	return ""
}

func nhentaiImageURL(path string) string {
	path = strings.TrimSpace(path)
	if path == "" || strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path
	}
	return "https://t.nhentai.net/" + strings.TrimLeft(path, "/")
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func uniqueStrings(values ...string) []string {
	seen := map[string]struct{}{}
	res := make([]string, 0, len(values))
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

func removeString(values []string, target string) []string {
	res := values[:0]
	for _, v := range values {
		if !strings.EqualFold(strings.TrimSpace(v), strings.TrimSpace(target)) {
			res = append(res, v)
		}
	}
	return res
}
