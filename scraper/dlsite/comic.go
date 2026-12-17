package dlsite

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"izumi/internal/handler"
	"izumi/model"
	"izumi/scraper"

	"github.com/PuerkitoBio/goquery"
	"github.com/dokidokikoi/go-common/tools"
)

var (
	dlSiteProductPattern  = regexp.MustCompile(`product_id/([A-Za-z]{2}\d+)`)
	thumbCandidatePattern = regexp.MustCompile(`(?i)(?:https?:)?//[^'"\s,\]]+\.(?:jpg|jpeg|png|webp)`)
	pageCountPattern      = regexp.MustCompile(`\d+`)
	storyPageCountPattern = regexp.MustCompile(`(?:本文|页数|頁數|ページ数|ページ數)\s*[:：]?\s*(\d+)\s*(?:ページ|页|頁|p|P)?`)
)

// SearchComic 搜索 DLsite 漫画（work_type_category=comic）。
func (ds *DlSite) SearchComic(keyword string, page int) ([]*scraper.SearchItem, error) {
	if page < 1 {
		page = 1
	}
	uri := buildDlSiteComicSearchURL(keyword, page)
	data, err := ds.DoReq(http.MethodGet, uri, nil, nil)
	if err != nil {
		return nil, err
	}
	root, err := goquery.NewDocumentFromReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	items := []*scraper.SearchItem{}
	root.Find("#search_result_list table.n_worklist tr").Each(func(i int, row *goquery.Selection) {
		link := row.Find("dt.work_name a").First()
		if link.Length() == 0 {
			link = row.Find("a[href*='/product_id/']").First()
		}
		href := absDlSiteURL(link.AttrOr("href", ""))
		if href == "" {
			return
		}
		id := row.AttrOr("data-list_item_product_id", "")
		if id == "" {
			id = productIDFromURL(href)
		}
		name := strings.TrimSpace(link.Text())
		if name == "" {
			name = strings.TrimSpace(row.Find("div[data-work_name]").AttrOr("data-work_name", ""))
		}
		cover := row.AttrOr(":thumb-candidates", "")
		if cover == "" {
			cover = row.Find("div.work_thumb img").First().AttrOr(":src", "")
		}
		if cover == "" {
			cover = row.Find("div.work_thumb img").First().AttrOr("src", "")
		}
		items = append(items, &scraper.SearchItem{
			Name:        name,
			Key:         id,
			URl:         href,
			Summary:     strings.TrimSpace(row.Find("dd.maker_name").Text()),
			Cover:       firstThumbCandidate(cover),
			ScraperName: ds.name,
		})
	})
	return items, nil
}

// GetComicItem 解析 DLsite 漫画/同人志商品页，映射为漫画元数据；不下载源图片。
func (ds *DlSite) GetComicItem(uri string) (*scraper.ComicItem, error) {
	uri = absDlSiteURL(uri)
	u, err := url.Parse(uri)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("locale", "zh_CN")
	u.RawQuery = q.Encode()
	data, err := ds.DoReq(http.MethodGet, u.String(), nil, nil)
	if err != nil {
		return nil, err
	}
	root, err := goquery.NewDocumentFromReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	id := productIDFromURL(uri)
	vo := handler.ComicVo{
		Links: []model.Link{{Name: Name, Url: uri, Type: model.LinkTypeSource}},
	}
	if id != "" {
		vo.RelIDs = []string{fmt.Sprintf("%s:%s", Name, id)}
	}
	vo.Name = strings.TrimSpace(root.Find("#work_name").First().Text())
	vo.Cover = firstThumbCandidate(dlSiteComicCoverCandidate(root))
	vo.Story = dlSiteComicStory(root)

	group := ""
	artists := []string{}
	series := ""
	languages := []string{}
	genres := []string{}
	workType := ""

	root.Find("div.c-productInfoPc > dl div.c-productInfo__item, div.c-productInfo__item").Each(func(_ int, item *goquery.Selection) {
		label := strings.TrimSpace(item.Find("dt").First().Text())
		if label == "" {
			label = strings.TrimSpace(item.Find("div.c-productInfo__key").First().Text())
		}
		value := item.Find("dd").First()
		if value.Length() == 0 {
			value = item.Find("div.c-productInfo__value").First()
		}
		text := strings.TrimSpace(value.Text())
		switch {
		case containsAny(label, "贩卖日", "販売日", "发售日", "発売日"):
			if vo.IssueDate.IsZero() {
				vo.IssueDate = tools.Str2Time(strings.TrimSpace(value.Find("a").First().Text()))
				if vo.IssueDate.IsZero() {
					vo.IssueDate = tools.Str2Time(text)
				}
			}
		case containsAny(label, "作者", "著者", "作者名", "作家"):
			artists = append(artists, dlSiteValues(value, text)...)
		case containsAny(label, "插画", "イラスト"):
			artists = append(artists, dlSiteValues(value, text)...)
		case containsAny(label, "出版社名", "ブランド名", "サークル名", "品牌名"):
			if group == "" {
				group = strings.TrimSpace(value.Find("a").First().Text())
				if group == "" {
					group = text
				}
			}
		case containsAny(label, "系列名", "シリーズ名", "系列"):
			if series == "" {
				series = strings.TrimSpace(value.Find("a").First().Text())
				if series == "" {
					series = text
				}
			}
		case containsAny(label, "作品形式", "类型", "類型"):
			if workType == "" {
				workType = text
			}
			if strings.Contains(text, "单行本") {
				vo.Tags = append(vo.Tags, &model.Tag{
					NS:   model.NS_OTHER,
					Key:  "tankoubon",
					Name: "单行本",
				})
			} else if strings.Contains(text, "Webtoon") {
				vo.Tags = append(vo.Tags, &model.Tag{
					NS:   model.NS_OTHER,
					Key:  "webtoon",
					Name: "条漫",
				})
			}
		case containsAny(label, "支持的语言", "対応言語", "语言", "言語"):
			languages = append(languages, splitDlSiteValues(text)...)
		case containsAny(label, "页数", "ページ数", "頁數"):
			if vo.PageCount == 0 {
				vo.PageCount = firstInt(text)
			}
		case containsAny(label, "分类", "ジャンル", "标签", "タグ"):
			genres = append(genres, dlSiteValues(value, text)...)
		}
	})
	if group == "" {
		group = strings.TrimSpace(root.Find("a.c-productInfo__makerName").First().Text())
	}
	if vo.PageCount == 0 {
		vo.PageCount = dlSitePageCountFromStory(vo.Story)
	}
	if id != "" {
		if wt := ds.comicPriceInfo(&vo, id, uri); workType == "" {
			workType = wt
		}
	}
	if workType != "" {
		vo.Type = mapDlSiteWorkType(workType)
	}
	vo.Series = series
	if series != "" {
		vo.Tags = append(vo.Tags, scraper.NewTag(model.NS_PARODY, scraper.TagKey(series), series))
	}
	if group != "" {
		vo.Tags = append(vo.Tags, scraper.NewTag(model.NS_GROUP, scraper.TagKey(group), group))
	}
	for _, a := range dedupeDlSite(artists) {
		vo.Tags = append(vo.Tags, scraper.NewTag(model.NS_ARTIST, scraper.TagKey(a), a))
	}
	for _, g := range dedupeDlSite(genres) {
		vo.Tags = append(vo.Tags, scraper.NewTag(model.NS_OTHER, scraper.TagKey(g), g))
	}
	for _, lang := range dedupeDlSite(languages) {
		code := Lang2Code(lang)
		if code == "unknow" {
			code = scraper.LanguageCode(lang)
		}
		if vo.Language == "" && code != "" && code != "unknow" {
			vo.Language = code
		}
	}
	return &scraper.ComicItem{ComicVo: vo, ScraperName: ds.name}, nil
}

// comicPriceInfo 调用价格/评分 AJAX，并把额外字段写入 OtherInfo；返回 work_type。
func (ds *DlSite) comicPriceInfo(vo *handler.ComicVo, id, uri string) string {
	other := map[string]any{
		"id":  id,
		"url": uri,
	}
	data, err := ds.DoReq(http.MethodGet, fmt.Sprintf(DlSitePriceUrl, id), nil, nil)
	if err == nil {
		m := map[string]map[string]any{}
		if json.Unmarshal(data, &m) == nil {
			if info, ok := m[id]; ok {
				for _, key := range []string{"price_str", "work_type", "site_id", "rate_average", "rate_count", "wishlist_count", "dl_count", "maker_id"} {
					if v, ok := info[key]; ok {
						other[key] = v
					}
				}
				if s, ok := info["price_str"].(string); ok && s != "" {
					other["price"] = s
				}
				if v, ok := info["rate_average"].(float64); ok {
					vo.Rating = clampRating(v * 2)
				}
			}
		}
	}
	if vo.Cover != "" {
		other["cover"] = vo.Cover
	}
	if vo.PageCount > 0 {
		other["page_count"] = vo.PageCount
	}
	if b, err := json.Marshal(other); err == nil {
		vo.OtherInfo = string(b)
	}
	if workType, ok := other["work_type"].(string); ok {
		return workType
	}
	return ""
}

func buildDlSiteComicSearchURL(keyword string, page int) string {
	return fmt.Sprintf(
		"https://www.dlsite.com/maniax/fsr/=/language/jp/keyword/%s/ana_flg/all/order%%5B0%%5D/trend/work_type_category%%5B0%%5D/comic/options_and_or/and/per_page/30/page/%d/show_type/1/from/fs.detail",
		url.QueryEscape(strings.TrimSpace(keyword)), page,
	)
}

func absDlSiteURL(s string) string {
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
	return "https://www.dlsite.com" + "/" + strings.TrimLeft(s, "/")
}

func productIDFromURL(uri string) string {
	if m := dlSiteProductPattern.FindStringSubmatch(uri); len(m) > 1 {
		return m[1]
	}
	return GetIDFromUri(uri)
}

func firstThumbCandidate(s string) string {
	if u := thumbCandidatePattern.FindString(s); u != "" {
		return absDlSiteURL(u)
	}
	return ""
}

func dlSiteComicCoverCandidate(root *goquery.Document) string {
	if s := root.Find("meta[property='og:image']").First().AttrOr("content", ""); s != "" {
		return s
	}
	for _, selector := range []string{"#work_visual img", "div.work_slider img", "div.keen-slider__slide img", "div.work_thumb img"} {
		sel := root.Find(selector).First()
		if sel.Length() == 0 {
			continue
		}
		if s := sel.AttrOr(":src", ""); s != "" {
			return s
		}
		if s := sel.AttrOr("data-src", ""); s != "" {
			return s
		}
		if s := sel.AttrOr("src", ""); s != "" {
			return s
		}
	}
	if s := root.Find("[\\:thumb-candidates]").First().AttrOr(":thumb-candidates", ""); s != "" {
		return s
	}
	return ""
}

func dlSiteComicStory(root *goquery.Document) string {
	if h, err := root.Find("div.c-productInfo__inner").First().Html(); err == nil && strings.TrimSpace(h) != "" {
		return tools.TrimBlankChar(h)
	}
	if h, err := root.Find("dd.work_text").First().Html(); err == nil && strings.TrimSpace(h) != "" {
		return tools.TrimBlankChar(h)
	}
	return ""
}

func dlSiteValues(value *goquery.Selection, text string) []string {
	var res []string
	value.Find("a").Each(func(_ int, a *goquery.Selection) {
		if t := strings.TrimSpace(a.Text()); t != "" {
			res = append(res, t)
		}
	})
	if len(res) == 0 && text != "" {
		res = append(res, splitDlSiteValues(text)...)
	}
	return res
}

func splitDlSiteValues(s string) []string {
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == '、' || r == '/' || r == ';' || r == '|' || r == '　'
	})
	res := make([]string, 0, len(fields))
	for _, f := range fields {
		if v := strings.TrimSpace(f); v != "" {
			res = append(res, v)
		}
	}
	return res
}

func dedupeDlSite(values []string) []string {
	seen := map[string]struct{}{}
	res := make([]string, 0, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		key := strings.ToLower(v)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		res = append(res, v)
	}
	return res
}

func firstInt(s string) int {
	if v := pageCountPattern.FindString(s); v != "" {
		n, _ := strconv.Atoi(v)
		return n
	}
	return 0
}

func dlSitePageCountFromStory(story string) int {
	if m := storyPageCountPattern.FindStringSubmatch(story); len(m) > 1 {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 0
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func mapDlSiteWorkType(s string) string {
	lower := strings.ToLower(strings.TrimSpace(s))
	switch {
	case strings.Contains(lower, "mng"), strings.Contains(lower, "漫画"), strings.Contains(lower, "comic"), strings.Contains(lower, "同人志"), strings.Contains(lower, "同人誌"):
		return "manga"
	case strings.Contains(lower, "插画"), strings.Contains(lower, "イラスト"):
		return "illustration"
	case strings.Contains(lower, "游戏"), strings.Contains(lower, "ゲーム"):
		return "game"
	default:
		return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), " ", "_"))
	}
}

func clampRating(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 10 {
		return 10
	}
	return v
}
