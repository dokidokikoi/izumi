package dlsite

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"izumi/config"
	"izumi/constant"
	"izumi/internal/handler"
	"izumi/model"
	"izumi/scraper"
	"izumi/scraper/httpx"
	"izumi/utils"

	"github.com/PuerkitoBio/goquery"
	zaplog "github.com/dokidokikoi/go-common/log/zap"
	"github.com/dokidokikoi/go-common/tools"
	"github.com/pkg/errors"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"
)

const Name = "dlsite"

const (
	DefaultHeader_SecChUa         = `"Google Chrome";v="125", "Chromium";v="125", "Not.A/Brand";v="24"`
	DefaultHeader_SecChUaPlatform = `"macOS"`
	DefaultHeader_SecChUaMobile   = "?0"
	DefaultHeader_Cookie          = "_im_vid=01HYF9KCRA1MT8HSM4EWETGX8S; _gid=GA1.2.1781699859.1717215574; getchu_adalt_flag=getchu.com; ITEM_HISTORY=1282568%7C1273918; _ga_BSNR8334HV=GS1.1.1717222828.5.1.1717225315.53.0.0; _ga_JBMY6G3QFS=GS1.1.1717222828.5.1.1717225315.53.0.0; _ga=GA1.2.1343565952.1716352800; _gat=1"
)

var (
	DlSiteDomain = "https://www.dlsite.com/"
	// DlSiteSearchUrl = []string{"https://www.dlsite.com/maniax/fsr/=/language/jp/sex_category%5B0%5D/male/keyword/", "keyword", "/work_category%5B0%5D/doujin/work_category%5B1%5D/books/work_category%5B2%5D/pc/work_category%5B3%5D/app/order%5B0%5D/trend/options_and_or/and/per_page/30/page/", "page", "/from/fs.header"}
	DlSiteSearchUrl = []string{"https://www.dlsite.com/maniax/fsr/=/language/jp/sex_category%5B0%5D/male/keyword/", "keyword", "/ana_flg/all/order%5B0%5D/trend/work_type_category%5B0%5D/game/work_type_category_name%5B0%5D/%E3%82%B2%E3%83%BC%E3%83%A0/options_and_or/and/options%5B0%5D/JPN/options%5B1%5D/CHI_HANS/options%5B2%5D/CHI_HANT/options%5B3%5D/NM/options_name%5B0%5D/%E6%97%A5%E6%9C%AC%E8%AA%9E%E4%BD%9C%E5%93%81/options_name%5B1%5D/%E7%B0%A1%E4%BD%93%E5%AD%97%E4%BD%9C%E5%93%81/options_name%5B2%5D/%E7%B9%81%E4%BD%93%E5%AD%97%E4%BD%9C%E5%93%81/options_name%5B3%5D/%E8%A8%80%E8%AA%9E%E4%B8%8D%E5%95%8F%E4%BD%9C%E5%93%81/per_page/30/page/", "page", "/show_type/1/from/fs.detail"}
	DlSitePriceUrl  = "https://www.dlsite.com/pro/product/info/ajax?product_id=%s&cdn_cache_min=1"
	DlSiteVideoApi  = "https://chobit.cc/api/v1/dlsite/embed?workno=%s&_=%d"
	DlSiteItemUrl   = "https://www.dlsite.com/maniax/work/=/product_id/%s.html"
)

type DlSite struct {
	sync.RWMutex
	name      string
	Domain    string
	SearchUri string
	Headers   map[string]string
	Proxy     string
	logger    *zap.Logger
	http      *httpx.Client
}

func NewDlSite(header map[string]string, proxy string) *DlSite {
	if header == nil {
		header = map[string]string{}
	}
	return &DlSite{
		name:      Name,
		Domain:    DlSiteDomain,
		SearchUri: "",
		Headers:   header,
		Proxy:     proxy,
		logger:    zaplog.L().Named(Name),
		http:      httpx.New(Name, proxy),
	}
}

func (ds *DlSite) GetName() string {
	return ds.name
}

func (ds *DlSite) SetHeader(header map[string]string) {
	ds.Lock()
	maps.Copy(ds.Headers, header)
	ds.Unlock()
}

func (ds *DlSite) SetProxy(proxy string) {
	ds.Lock()
	ds.Proxy = proxy
	ds.Unlock()
	ds.http.SetProxy(proxy)
}

func BuildDlSiteSearchURL(keyword string, page int) string {
	parts := make([]string, len(DlSiteSearchUrl))
	copy(parts, DlSiteSearchUrl)
	parts[1] = strings.ReplaceAll(strings.TrimSpace(keyword), " ", "+")
	parts[3] = strconv.Itoa(page)
	return strings.Join(parts, "")
}

func (ds *DlSite) SearchGame(keyword string, page int) ([]*scraper.SearchItem, error) {
	uri := BuildDlSiteSearchURL(keyword, page)
	u, err := url.Parse(uri)
	if err != nil {
		return nil, err
	}

	data, err := ds.DoReq(http.MethodGet, u.String(), nil, nil)
	if err != nil {
		return nil, err
	}

	root, err := goquery.NewDocumentFromReader(bytes.NewBuffer(data))
	if err != nil {
		return nil, err
	}

	var items []*scraper.SearchItem
	root.Find("#search_result_list table.n_worklist tr").Each(func(i int, s *goquery.Selection) {
		url := s.Find("div.work_thumb img").First().AttrOr(":src", "")
		idxs := []int{}
		for i := range url {
			if url[i] == '\'' {
				idxs = append(idxs, i)
			}
		}
		for i := 0; i < len(idxs); i += 2 {
			if idxs[i]+3 >= len(url) {
				break
			}
			if url[idxs[i]+1:idxs[i]+3] == "//" {
				url = url[idxs[i]+1 : idxs[i+1]]
			}
		}

		if url != "" && strings.Contains(url, "//") {
			url = "https:" + strings.TrimSpace(url)
		} else {
			url = ""
		}
		items = append(items, &scraper.SearchItem{
			Name:  s.Find("dt.work_name a").Text(),
			URl:   s.Find("dt.work_name a").First().AttrOr("href", ""),
			Cover: url,

			ScraperName: ds.name,
		})
	})

	return items, nil
}

func (ds *DlSite) DoReq(method, uri string, header map[string]string, body interface{}) ([]byte, error) {
	h := map[string]string{}
	ds.RLock()
	maps.Copy(h, ds.Headers)
	ds.RUnlock()
	maps.Copy(h, header)

	query := tools.GenQueryParams(body)
	if query != "" {
		uri += "?" + query
	}

	rsp, err := ds.http.Do(method, uri, h, body)
	if err != nil {
		return nil, err
	}
	if rsp.StatusCode()/100 != 2 {
		return nil, errors.Errorf("status code: %d, body: %s", rsp.StatusCode(), rsp.String())
	}

	return rsp.Bytes(), nil
}

func (ds *DlSite) GetGameItem(uri string) (*scraper.GameItem, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return nil, err
	}
	query := u.Query()
	query.Add("locale", "zh_CN")
	u.RawQuery = query.Encode()
	data, err := ds.DoReq(http.MethodGet, u.String(), nil, nil)
	if err != nil {
		return nil, err
	}

	root, err := goquery.NewDocumentFromReader(bytes.NewBuffer(data))
	if err != nil {
		return nil, err
	}
	item := &scraper.GameItem{GameVo: handler.GameVo{Links: []model.Link{{Name: Name, Url: uri, Type: model.LinkTypeSource}}}, ScraperName: ds.name}

	id := GetIDFromUri(uri)
	if id != "" {
		item.RelIDs = append(item.RelIDs, fmt.Sprintf("%s:%s", Name, id))
	}

	group := errgroup.Group{}
	item.Name = root.Find("#work_name").Text()
	group.Go(func() error {
		cover, imgs, coverErr := ds.GetItemCover(root)
		item.Cover, item.Images = cover, imgs
		if coverErr != nil {
			ds.logger.Error("获取封面失败", zap.String("scraper", ds.name), zap.String("uri", uri), zap.Error(coverErr))
		}
		return nil
	})
	group.Go(func() error {
		brands, brandsErr := ds.GetItemBrands(root)
		item.Brands = brands
		if brandsErr != nil {
			ds.logger.Error("获取开发商失败", zap.String("scraper", ds.name), zap.String("uri", uri), zap.Error(brandsErr))
		}
		characters, staff, charErr := ds.GetItemCharacter(root)
		item.Characters, item.Staff = characters, staff
		if charErr != nil {
			ds.logger.Error("获取角色失败", zap.String("scraper", ds.name), zap.String("uri", uri), zap.Error(charErr))
		}
		return nil
	})

	var images []string
	group.Go(func() error {
		story, imgs, storyErr := ds.GetItemStory(root)
		item.Story, images = story, imgs
		if storyErr != nil {
			ds.logger.Error("获取故事失败", zap.String("scraper", ds.name), zap.String("uri", uri), zap.Error(storyErr))
		}
		links, linkErr := ds.GetItemlink(root, id)
		if linkErr != nil {
			ds.logger.Error("获取链接失败", zap.String("scraper", ds.name), zap.String("uri", uri), zap.Error(linkErr))
		}
		item.Links = append(item.Links, links...)
		return nil
	})

	group.Wait()

	cImageSet := tools.NewSet[string]()
	for _, char := range item.Characters {
		cImageSet.Add(char.Images...)
	}
	for _, image := range images {
		if !cImageSet.Has(image) {
			cImageSet.Add(image)
			item.Images = append(item.Images, image)
		}
	}

	nameSet := map[string]int{}
	for i, s := range item.Staff {
		nameSet[s.Name] = i
	}
	addStaffNameF := func(text string, rs []model.PersonRelation) {
		idx := strings.Index(text, "(")
		if idx > 0 {
			text = text[:idx]
		}
		name := tools.TrimBlankChar(text)
		if idx, ok := nameSet[name]; ok {
			item.Staff[idx].Relation = append(item.Staff[idx].Relation, model.PRelationWriter)
		} else {
			item.Staff = append(item.Staff, handler.StaffVo{
				Name:     name,
				Relation: rs,
			})
		}
	}

	root.Find("div.c-productInfoPc > dl div.c-productInfo__item").Each(func(i int, s *goquery.Selection) {
		label := tools.TrimBlankChar(s.Find("dt").Text())
		if slices.Contains([]string{"贩卖日", "販売日", "发售日"}, label) {
			item.IssueDate = tools.Str2Time(s.Find("dd a").First().Text())
		} else if slices.Contains([]string{"剧情", "シナリオ"}, label) {
			s.Find("dd span").Each(func(i int, s *goquery.Selection) {
				addStaffNameF(s.Find("a").First().Text(), []model.PersonRelation{model.PRelationWriter})
			})
		} else if slices.Contains([]string{"插画", "イラスト"}, label) {
			s.Find("dd span").Each(func(i int, s *goquery.Selection) {
				addStaffNameF(s.Find("a").First().Text(), []model.PersonRelation{model.PRelationPainter})
			})
		} else if slices.Contains([]string{"声优", "声優"}, label) {
			s.Find("dd span").Each(func(i int, s *goquery.Selection) {
				addStaffNameF(s.Find("a").First().Text(), []model.PersonRelation{model.PRelationCV})
			})
		} else if slices.Contains([]string{"音乐", "音楽"}, label) {
			s.Find("dd span").Each(func(i int, s *goquery.Selection) {
				addStaffNameF(s.Find("a").First().Text(), []model.PersonRelation{model.PRelationMusic})
			})
		} else if slices.Contains([]string{"分类"}, label) {
			s.Find("dd a").Each(func(i int, s *goquery.Selection) {
				item.Tags = append(item.Tags, &model.Tag{
					Name: tools.TrimBlankChar(s.Text()),
				})
			})
		}
	})

	data, err = ds.DoReq(http.MethodGet, fmt.Sprintf(DlSitePriceUrl, id), nil, nil)
	if err != nil {
		return item, nil
	}
	m := map[string]map[string]any{}
	err = json.Unmarshal(data, &m)
	if err != nil {
		return item, nil
	}
	tmp, ok := m[id]
	if ok {
		item.Price, _ = tmp["price_str"].(string)
		category, _ := tmp["work_type"].(string)
		item.Category = &model.Category{
			Name: category,
		}
	}

	return item, nil
}

func (ds *DlSite) GetItemCover(node *goquery.Document) (string, []string, error) {
	images := []string{}
	node.Find("#work_visual div.work_slider div.keen-slider__slide").Each(func(i int, s *goquery.Selection) {
		url := strings.TrimSpace(s.Find("img").AttrOr("src", ""))
		if !strings.HasPrefix(url, "https:") {
			url = "https:" + strings.TrimSpace(url)
		}
		images = append(images, url)
	})

	res := utils.SaveBunchTmpFile(func(url string) ([]byte, error) {
		return ds.DoReq(http.MethodGet, url, nil, nil)
	}, images)
	images = images[:0]
	for _, v := range res {
		images = append(images, v)
	}
	if len(images) < 1 {
		return "", nil, nil
	}
	return images[0], images[1:], nil
}

func (ds *DlSite) GetItemBrands(node *goquery.Document) ([]*model.Brand, error) {
	brands := []*model.Brand{}
	node.Find("div.c-productInfoPc dl").First().Each(func(i int, s *goquery.Selection) {
		title := s.Find("dt").Text()
		if strings.Contains(title, "品牌名") || strings.Contains(title, "社团名") {
			brands = append(brands, &model.Brand{
				Name: tools.TrimBlankChar(s.Find("dd a.c-productInfo__makerName").Text()),
			})
		}
	})
	return brands, nil
}

func (ds *DlSite) GetItemStory(node *goquery.Document) (string, []string, error) {
	story, err := node.Find("div.c-productInfo__inner").Html()
	if err != nil {
		return "", nil, err
	}

	images := []string{}
	node.Find("div.c-productInfo__inner img").Each(func(i int, s *goquery.Selection) {
		image := s.AttrOr("src", "")
		if image != "" {
			if !strings.HasSuffix(image, "https") {
				image = "https:" + image
			}
			images = append(images, image)
		}
	})

	res := utils.SaveBunchTmpFile(func(url string) ([]byte, error) {
		return ds.DoReq(http.MethodGet, url, nil, nil)
	}, images)
	images = images[:0]
	for k, v := range res {
		images = append(images, strings.TrimPrefix(v, config.TmpDir))
		story = strings.ReplaceAll(story, strings.TrimPrefix(k, "https:"), filepath.Join("/api/file", strings.TrimPrefix(v, config.TmpDir)))
	}

	return tools.TrimBlankChar(story), images, nil
}

func (ds *DlSite) GetItemlink(node *goquery.Document, id string) ([]model.Link, error) {
	data, err := ds.DoReq(http.MethodGet, fmt.Sprintf(DlSiteVideoApi, id, time.Now().UnixMilli()), nil, nil)
	if err != nil {
		return nil, err
	}
	str := string(data)
	str = strings.Replace(str, "response(", "", 1)
	str = str[:len(str)-1]
	links := []model.Link{}
	for _, a := range gjson.Get(str, "works").Array() {
		url := a.Get("embed_url").String()
		if a.Get("file_type").String() == "video" {
			data, err = ds.DoReq(http.MethodGet, a.Get("embed_url").String(), nil, nil)
			if err != nil {
				return links, err
			}
			root, err := goquery.NewDocumentFromReader(bytes.NewBuffer(data))
			if err != nil {
				return nil, err
			}
			url = root.Find("meta[itemprop=contentUrl]").AttrOr("content", "")
		}

		links = append(links, model.Link{
			Name: a.Get("work_name").String(),
			Url:  url,
			Type: model.LinkTypeMv,
		})
	}

	return links, nil
}

func (ds *DlSite) GetItemCharacter(node *goquery.Document) ([]handler.CharacterVo, []handler.StaffVo, error) {
	characters := []handler.CharacterVo{}
	staff := []handler.StaffVo{}

	imageUrls := []string{}
	node.Find("div.c-productInfo__inner section.c-productContent").Each(func(i int, s *goquery.Selection) {
		title := tools.TrimBlankChar(s.Find("h3.headline__title").Text())
		if !slices.Contains([]string{"登場キャラクター", "登場人物"}, title) {
			return
		}
		s.Find("ul li").Each(func(i int, s *goquery.Selection) {
			url := strings.TrimSpace(s.Find("picture img").AttrOr("src", ""))
			if !strings.HasPrefix(url, "https:") {
				url = "https:" + url
			}
			if url != "" {
				imageUrls = append(imageUrls, url)
			}
			text, _ := s.Find("div.c-productContent__text").Html()
			idx := strings.Index(text, "●")
			name := bytes.Buffer{}
			if idx > -1 {
				idx += 3
				for ; idx < len(text)-3; idx++ {
					if text[idx:idx+3] == "（" || text[idx:idx+3] == "<br" {
						break
					}
					name.WriteByte(text[idx])
				}
			}
			cName := tools.TrimBlankChar(name.String())

			idx = strings.Index(text, "（CV：")
			name.Reset()
			if idx > -1 {
				idx += 8
				for ; idx < len(text)-3; idx++ {
					if text[idx:idx+3] == "）" {
						break
					}
					name.WriteByte(text[idx])
				}
			}
			character := handler.CharacterVo{
				Name:    cName,
				Cover:   url,
				Summary: tools.TrimBlankChar(text),
			}
			if name.Len() > 0 {
				character.CV = handler.StaffVo{
					Name: tools.TrimBlankChar(name.String()),
				}
				staff = append(staff, handler.StaffVo{
					Name:     tools.TrimBlankChar(name.String()),
					Relation: []model.PersonRelation{model.PRelationCV},
				})
			}
			characters = append(characters, character)
		})
	})

	res := utils.SaveBunchTmpFile(func(uri string) ([]byte, error) {
		return ds.DoReq(http.MethodGet, uri, nil, nil)
	}, imageUrls)
	for _, c := range characters {
		c.Cover = strings.TrimPrefix(res[c.Cover], config.TmpDir)
	}

	return characters, staff, nil
}

func Lang2Code(lang string) string {
	switch lang {
	case "中文(简体字)", "简体中文", "簡体中文", "中国語(簡体字)", "CHI_HANS":
		return constant.LANG_ZH_CN
	case "繁体中文", "中文(繁体字)", "中国語(繁体字)", "CHI_HANT":
		return constant.LANG_ZH_TW
	case "日语", "日本語", "JPN":
		return constant.LANG_JA
	case "英語", "英语", "ENG":
		return constant.LANG_EN
	case "韓国語", "韩语", "KO_KR":
		return constant.LANG_KO
	default:
		return constant.LANG_UNKNOW
	}
}

func GetIDFromUri(uri string) string {
	id := ""
	arr := strings.Split(uri, "/")
	if len(arr) > 2 {
		id = arr[len(arr)-1]
		if len(id) > 5 {
			id = id[:len(id)-5]
		}
	}
	return id
}

func GetRelID(id string) (string, error) {
	client := http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	uri := fmt.Sprintf(DlSiteItemUrl, id)
	req, err := http.NewRequest(http.MethodGet, uri, nil)
	if err != nil {
		return "", err
	}
	req.Header.Add("User-Agnet", config.DefaultUserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusFound {
		return "", nil
	}
	loc := resp.Header.Get("location")
	return GetIDFromUri(loc), nil
}
