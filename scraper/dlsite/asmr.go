package dlsite

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"

	"izumi/constant"
	"izumi/internal/handler"
	"izumi/model"

	"github.com/PuerkitoBio/goquery"
	zaplog "github.com/dokidokikoi/go-common/log/zap"
	"github.com/dokidokikoi/go-common/tools"
	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"
)

type JsonDL struct {
	Type        string `json:"@type"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Sku         string `json:"sku"`
	Offers      struct {
		PriceCurrency string `json:"priceCurrency"`
		Price         string `json:"price"`
	} `json:"offers"`
	Image []string `json:"image"`
}

func (ds *DlSite) GetASMRItem(id string) (*handler.ASMRVo, error) {
	uri := fmt.Sprintf(DlSiteItemUrl, id)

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

	asmr := &handler.ASMRVo{}
	work := &model.ASMRWork{RelIDs: []string{id}, Links: []model.Link{{Name: Name, Type: model.LinkTypeOfficial, Url: uri}}}

	images := []string{}
	root.Find("div.work_slider_container div.slider_body div.keen-slider__slide").Each(func(i int, s *goquery.Selection) {
		image := tools.TrimBlankChar(s.Find("img").AttrOr("src", ""))
		if !strings.HasPrefix(image, "https") {
			image = "https:" + image
		}
		images = append(images, image)
	})
	if len(images) > 0 {
		asmr.Cover = images[0]
	}

	brandName := tools.TrimBlankChar(root.Find("div.c-productHeaderPc__info div.c-productInfo__maker a").Text())
	brandUri := tools.TrimBlankChar(root.Find("div.c-productHeaderPc__info div.c-productInfo__maker a").AttrOr("href", ""))
	brandID := GetIDFromUri(brandUri)
	strings.Split(brandUri, "/")
	asmr.Brand = &model.Brand{
		Name: brandName,
	}
	if brandID != "" {
		asmr.Brand.RelIDs = append(asmr.Brand.RelIDs, brandID)
	}

	saleCntM := map[string]int{}
	root.Find("div.c-productStatsPc dl.c-productStatsPc__row").First().Find("div.c-productStatsItemPc").Each(func(i int, s *goquery.Selection) {
		label := s.Find("dt").Text()
		if strings.Contains(label, "总售出数") {
			s.Find("dd table tr").Each(func(i int, s *goquery.Selection) {
				sales := []string{}
				s.Find("td").Each(func(i int, s *goquery.Selection) {
					sales = append(sales, tools.TrimBlankChar(s.Text()))
				})
				if len(sales) > 1 {
					cnt, _ := strconv.ParseInt(sales[1], 10, 64)
					saleCntM[Lang2Code(sales[0])] = int(cnt)
				}
			})
		}
		if strings.Contains(label, "评价") {
			asmr.Rate, _ = strconv.ParseFloat(tools.TrimBlankChar(s.Find("dd span").First().Text()), 64)
			cntStr := tools.TrimBlankChar(s.Find("dd span:nth-child(3)").Text())
			if len(cntStr) > 1 {
				cntStr = cntStr[1 : len(cntStr)-1]
			}
			cnt, _ := strconv.ParseInt(cntStr, 10, 64)
			asmr.RateCnt = int(cnt)
		}
	})

	root.Find("div.c-purchaseSide__main div.c-purchaseBox__priceInfo div.c-purchaseBox__item").Each(func(i int, s *goquery.Selection) {
		asmr.Price, _ = strconv.ParseInt(strings.ReplaceAll(tools.TrimBlankChar(s.Find("span.app-price_base").Text()), ",", ""), 10, 64)
		currency := tools.TrimBlankChar(s.Find("span.app-price_suffix").Text())
		if len(currency) > 6 {
			currency = currency[6:]
		}
		asmr.Currency = currency
	})

	work.Title = tools.TrimBlankChar(root.Find("#work_name").Text())
	nameSet := map[string]int{}
	addStaffNameF := func(text string, rs []model.PersonRelation) {
		idx := strings.Index(text, "(")
		if idx > 0 {
			text = text[:idx]
		}
		name := tools.TrimBlankChar(text)
		if idx, ok := nameSet[name]; ok {
			asmr.Staff[idx].Relation = append(asmr.Staff[idx].Relation, model.PRelationWriter)
		} else {
			asmr.Staff = append(asmr.Staff, &handler.StaffVo{
				Name:     name,
				Relation: rs,
			})
		}
	}

	root.Find("div.c-productInfoPc > dl div.c-productInfo__item").Each(func(i int, s *goquery.Selection) {
		label := tools.TrimBlankChar(s.Find("dt").Text())
		if slices.Contains([]string{"贩卖日", "販売日", "发售日"}, label) {
			work.ReleaseDate = tools.Str2Time(s.Find("dd a").First().Text())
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
		} else if slices.Contains([]string{"分类", "ジャンル"}, label) {
			s.Find("dd a").Each(func(i int, s *goquery.Selection) {
				asmr.Tags = append(asmr.Tags, &model.Tag{
					Name: tools.TrimBlankChar(s.Text()),
				})
			})
		} else if slices.Contains([]string{"対応言語", "支持的语言"}, label) {
			lang := tools.TrimBlankChar(s.Find("dd a").First().Text())
			work.Language = Lang2Code(lang)
		} else if slices.Contains([]string{"年龄指定", "年齢指定"}, label) {
			ageCategory := tools.TrimBlankChar(s.Find("dd span").Text())
			asmr.AgeCategory = ds.ageCategory(ageCategory)
		}
	})

	var lock sync.Mutex
	group := errgroup.Group{}
	root.Find("div.c-workEdition p.c-workEdition__label").Each(func(i int, s *goquery.Selection) {
		label := tools.TrimBlankChar(s.Text())
		if !slices.Contains([]string{"言語の選択", "语言选择"}, label) {
			return
		}
		current := s.Next().Find("a.c-workEdition__item--active").Text()
		s.Next().Find("a").Each(func(i int, s *goquery.Selection) {
			if s.Text() == current {
				return
			}

			uri := s.AttrOr("href", "")
			arr := strings.Split(uri, "/")
			path := arr[len(arr)-1]
			if len(path) < 6 {
				return
			}
			workID := path[:len(path)-5]

			group.Go(func() error {
				work, err := ds.GetASMRWork(workID)
				if err != nil {
					zaplog.L().With(zap.Error(err), zap.String("workID", workID)).Error("ds.GetASMRWork()")
				}

				if work != nil {
					lock.Lock()
					asmr.Works = append(asmr.Works, work)
					lock.Unlock()
				}
				return nil
			})
		})
	})

	group.Wait()

	js := ds.getJsonDL(root)
	if js != nil {
		if js.Offers.Price != "" {
			price, err := strconv.ParseInt(js.Offers.Price, 10, 64)
			if err == nil {
				asmr.Price = price
				asmr.Currency = js.Offers.PriceCurrency
			}
		}
		if len(js.Image) > 0 {
			asmr.Cover = js.Image[0]
		}
		work.Description = js.Description
	}

	asmr.Works = append(asmr.Works, work)
	for _, w := range asmr.Works {
		w.SaleCnt = saleCntM[w.Language]
	}

	return asmr, nil
}

func (ds *DlSite) GetASMRWork(id string) (*model.ASMRWork, error) {
	uri := fmt.Sprintf(DlSiteItemUrl, id)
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

	work := model.ASMRWork{RelIDs: []string{id}, Links: []model.Link{{Name: Name, Type: model.LinkTypeOfficial, Url: uri}}}

	work.Title = tools.TrimBlankChar(root.Find("#work_name").Text())
	root.Find("div.c-productInfoPc > dl div.c-productInfo__item").Each(func(i int, s *goquery.Selection) {
		label := tools.TrimBlankChar(s.Find("dt").Text())
		if slices.Contains([]string{"贩卖日", "販売日", "发售日"}, label) {
			work.ReleaseDate = tools.Str2Time(s.Find("dd a").First().Text())
		} else if slices.Contains([]string{"対応言語", "支持的语言"}, label) {
			lang := tools.TrimBlankChar(s.Find("dd a").First().Text())
			work.Language = Lang2Code(lang)
		}
	})

	js := ds.getJsonDL(root)
	if js != nil {
		work.Description = js.Description
	}

	return &work, nil
}

func (ds *DlSite) getJsonDL(node *goquery.Document) *JsonDL {
	js := &JsonDL{}
	node.Find(`script[type="application/ld+json"]`).Each(func(i int, s *goquery.Selection) {
		if js.Type != "Product" {
			err := json.Unmarshal([]byte(s.Text()), &js)
			if err != nil {
				return
			}
		}
	})

	if js.Type == "Product" {
		return js
	}
	return nil
}

func (ds *DlSite) ageCategory(age string) string {
	switch age {
	case "R18":
		return constant.AGE_ADULT
	case "全年龄":
		return constant.AGE_GENERAL
	case "R-15":
		return constant.AGE_R15
	default:
		return constant.AGE_GENERAL
	}
}
