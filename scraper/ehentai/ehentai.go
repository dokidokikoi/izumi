package ehentai

import (
	"bytes"
	"encoding/json"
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

	"github.com/PuerkitoBio/goquery"
	zaplog "github.com/dokidokikoi/go-common/log/zap"
	"github.com/pkg/errors"
	"go.uber.org/zap"
)

const (
	Name          = "ehentai"
	EHentaiDomain = "https://e-hentai.org"
	ehentaiAPI    = "https://api.e-hentai.org/api.php"
)

var galleryPattern = regexp.MustCompile(`/g/(\d+)/([0-9a-zA-Z]+)`)

type EHentai struct {
	sync.RWMutex
	name    string
	Headers map[string]string
	Proxy   string
	logger  *zap.Logger
	http    *httpx.Client
}

func NewEHentai(header map[string]string, proxy string) *EHentai {
	if header == nil {
		header = map[string]string{}
	}
	return &EHentai{
		name:    Name,
		Headers: header,
		Proxy:   proxy,
		logger:  zaplog.L().Named(Name),
		http:    httpx.New(Name, proxy),
	}
}

func (e *EHentai) GetName() string { return e.name }

func (e *EHentai) SetHeader(header map[string]string) {
	e.Lock()
	maps.Copy(e.Headers, header)
	e.Unlock()
}

func (e *EHentai) SetProxy(proxy string) {
	e.Lock()
	e.Proxy = proxy
	e.Unlock()
	e.http.SetProxy(proxy)
}

func (e *EHentai) DoReq(method, uri string, header map[string]string, body any) ([]byte, error) {
	headers := map[string]string{}
	e.RLock()
	maps.Copy(headers, e.Headers)
	e.RUnlock()
	maps.Copy(headers, header)

	resp, err := e.http.Do(method, uri, headers, body)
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

func (e *EHentai) SearchComic(keyword string, page int) ([]*scraper.SearchItem, error) {
	if page < 1 {
		page = 1
	}
	q := url.Values{}
	q.Set("f_search", keyword)
	q.Set("page", strconv.Itoa(page-1))
	data, err := e.DoReq(http.MethodGet, EHentaiDomain+"/?"+q.Encode(), nil, nil)
	if err != nil {
		return nil, err
	}
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	table := doc.Find("table.gltc")
	if table.Length() == 0 {
		if strings.Contains(string(data), "No hits found") {
			return []*scraper.SearchItem{}, nil
		}
		return nil, errors.New("e-hentai 搜索页解析失败（可能被限制或页面结构变化）")
	}

	items := []*scraper.SearchItem{}
	table.Find("tr").Each(func(i int, row *goquery.Selection) {
		nameNode := row.Find("td.glname")
		if nameNode.Length() == 0 {
			return
		}
		href := nameNode.Find("a").First().AttrOr("href", "")
		if href == "" {
			return
		}
		href = absURL(href)
		m := galleryPattern.FindStringSubmatch(href)
		if len(m) < 3 {
			return
		}
		title := strings.TrimSpace(nameNode.Find("div.glink").First().Text())
		if title == "" {
			title = strings.TrimSpace(nameNode.Text())
		}
		cover := row.Find("td.gl2c img").First()
		coverURL := cover.AttrOr("data-src", "")
		if coverURL == "" {
			coverURL = cover.AttrOr("src", "")
		}
		summary := []string{}
		row.Find("div.gt").Each(func(_ int, s *goquery.Selection) {
			if t := strings.TrimSpace(s.Text()); t != "" {
				summary = append(summary, t)
			}
		})
		items = append(items, &scraper.SearchItem{
			Name:        title,
			Key:         m[1] + "/" + m[2],
			URl:         href,
			Summary:     strings.Join(summary, " "),
			Cover:       absURL(coverURL),
			ScraperName: e.name,
		})
	})
	return items, nil
}

type ehentaiDetail struct {
	GID          int64    `json:"gid"`
	Token        string   `json:"token"`
	ArchiverKey  string   `json:"archiver_key"`
	Title        string   `json:"title"`
	TitleJpn     string   `json:"title_jpn"`
	Category     string   `json:"category"`
	Thumb        string   `json:"thumb"`
	Uploader     string   `json:"uploader"`
	Posted       string   `json:"posted"`
	FileCount    string   `json:"filecount"`
	FileSize     int64    `json:"filesize"`
	Expunged     bool     `json:"expunged"`
	Rating       string   `json:"rating"`
	TorrentCount string   `json:"torrentcount"`
	Tags         []string `json:"tags"`
	Error        string   `json:"error"`
}

func (e *EHentai) GetComicItem(uri string) (*scraper.ComicItem, error) {
	m := galleryPattern.FindStringSubmatch(uri)
	if len(m) < 3 {
		return nil, errors.Errorf("无法从 URL 解析 e-hentai gid/token: %s", uri)
	}
	gid, token := m[1], m[2]
	data, err := e.DoReq(http.MethodPost, ehentaiAPI, map[string]string{"Accept": "application/json"}, map[string]any{
		"method":    "gdata",
		"gidlist":   [][]string{{gid, token}},
		"namespace": 1,
	})
	if err != nil {
		return nil, err
	}
	var result struct {
		Gmetadata []ehentaiDetail `json:"gmetadata"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	if len(result.Gmetadata) == 0 {
		return nil, errors.New("e-hentai 未返回元数据")
	}
	d := result.Gmetadata[0]
	if d.Error != "" {
		return nil, errors.New(d.Error)
	}
	galleryURL := uri
	if id, _ := strconv.ParseInt(gid, 10, 64); id > 0 {
		galleryURL = EHentaiDomain + "/g/" + gid + "/" + token + "/"
	}
	coverURL := absURL(d.Thumb)
	vo := handler.ComicVo{
		RelIDs:    []string{Name + ":" + gid + "_" + token},
		Name:      strings.TrimSpace(d.Title),
		Alias:     uniqueNonEmpty(d.TitleJpn),
		Type:      strings.ToLower(strings.TrimSpace(d.Category)),
		Uploader:  strings.TrimSpace(d.Uploader),
		PageCount: atoi(d.FileCount),
		Rating:    parseRating(d.Rating),
		Cover:     coverURL,
		Links: []model.Link{{
			Name: Name,
			Url:  galleryURL,
			Type: model.LinkTypeSource,
		}},
	}
	if ts, err := strconv.ParseInt(strings.TrimSpace(d.Posted), 10, 64); err == nil && ts > 0 {
		vo.IssueDate = time.Unix(ts, 0).UTC()
	}
	for _, raw := range d.Tags {
		ns, value, ok := strings.Cut(raw, ":")
		if !ok || strings.TrimSpace(value) == "" {
			continue
		}
		ns = strings.ToLower(strings.TrimSpace(ns))
		value = strings.TrimSpace(value)
		if ns == model.NS_LANUGAGE {
			//			if vo.Language == "" {
			//				vo.Language = scraper.LanguageCode(value)
			//			}
			continue
		}
		if ns == model.NS_PARODY && vo.Series == "" {
			vo.Series = value
		}
		vo.Tags = append(vo.Tags, scraper.NewTag(ehentaiTagNS(ns), scraper.TagKey(value), value))
	}
	other := map[string]any{
		"gid":          d.GID,
		"token":        d.Token,
		"archiver_key": d.ArchiverKey,
		"category":     d.Category,
		"filecount":    d.FileCount,
		"filesize":     d.FileSize,
		"expunged":     d.Expunged,
		"rating":       d.Rating,
		"torrentcount": d.TorrentCount,
		"posted":       d.Posted,
		"uploader":     d.Uploader,
		"cover":        coverURL,
		"url":          galleryURL,
	}
	if b, err := json.Marshal(other); err == nil {
		vo.OtherInfo = string(b)
	}
	return &scraper.ComicItem{ComicVo: vo, ScraperName: e.name}, nil
}

func ehentaiTagNS(ns string) string {
	switch ns {
	case model.NS_RECLASS, model.NS_PARODY, model.NS_CHARACTER,
		model.NS_GROUP, model.NS_ARTIST, model.NS_COSPLAYER, model.NS_MALE,
		model.NS_FEMALE, model.NS_MIXED, model.NS_OTHER, model.NS_LOCATION:
		return ns
	default:
		return model.NS_RECLASS
	}
}

func absURL(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "//") {
		return "https:" + s
	}
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		return s
	}
	return EHentaiDomain + "/" + strings.TrimLeft(s, "/")
}

func parseRating(s string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	v *= 2 // e-hentai 为 5 分制，统一到 0..10
	if v < 0 {
		v = 0
	}
	if v > 10 {
		v = 10
	}
	return v
}

func atoi(s string) int {
	v, _ := strconv.Atoi(strings.TrimSpace(s))
	return v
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
