package asmrone

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"izumi/constant"
	"izumi/internal/handler"
	"izumi/model"
	"izumi/scraper/dlsite"
	"izumi/scraper/httpx"

	zaplog "github.com/dokidokikoi/go-common/log/zap"
	"github.com/dokidokikoi/go-common/tools"
	"github.com/pkg/errors"
	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"
)

const Name = "asmrone"

const (
	AsmrOneInfoUri = "https://api.asmr-200.com/api/workInfo/%s"
	AsmrOneWorkUri = "https://www.asmr.one/work/%s"
)

type AsmrOne struct {
	sync.RWMutex
	name    string
	Headers map[string]string
	Proxy   string
	logger  *zap.Logger
	http    *httpx.Client
}

func NewAsmrOne(header map[string]string, proxy string) *AsmrOne {
	if header == nil {
		header = map[string]string{}
	}
	return &AsmrOne{
		name:    Name,
		Headers: header,
		Proxy:   proxy,
		logger:  zaplog.L().Named(Name),
		http:    httpx.New(Name, proxy),
	}
}

func (ao *AsmrOne) GetName() string {
	return ao.name
}

func (ao *AsmrOne) SetHeader(header map[string]string) {
	ao.Lock()
	maps.Copy(ao.Headers, header)
	ao.Unlock()
}

func (ao *AsmrOne) SetProxy(proxy string) {
	ao.Lock()
	ao.Proxy = proxy
	ao.Unlock()
	ao.http.SetProxy(proxy)
}

func (ao *AsmrOne) DoReq(method, uri string, header map[string]string, body interface{}) ([]byte, error) {
	h := map[string]string{}
	ao.RLock()
	maps.Copy(h, ao.Headers)
	ao.RUnlock()
	maps.Copy(h, header)

	query := tools.GenQueryParams(body)
	if query != "" {
		uri += "?" + query
	}

	rsp, err := ao.http.Do(method, uri, h, body)
	if err != nil {
		return nil, err
	}
	if rsp.StatusCode()/100 != 2 {
		return nil, errors.Errorf("status code: %d, body: %s", rsp.StatusCode(), rsp.String())
	}

	return rsp.Bytes(), nil
}

func (ao *AsmrOne) GetASMRItem(id string) (*handler.ASMRVo, error) {
	uri := fmt.Sprintf(AsmrOneInfoUri, strings.TrimPrefix(id, "RJ"))
	u, err := url.Parse(uri)
	if err != nil {
		return nil, err
	}
	data, err := ao.DoReq(http.MethodGet, u.String(), nil, nil)
	if err != nil {
		return nil, err
	}

	var info WorkInfo
	err = json.Unmarshal(data, &info)
	if err != nil {
		return nil, err
	}

	asmr := &handler.ASMRVo{
		Duration:    info.Duration,
		AgeCategory: info.AgeCategoryString,
		Cover:       info.MainCoverUrl,
		Price:       info.Price,
		Currency:    "JPY",
		Rate:        info.RateAverage2dp,
		RateCnt:     info.RateCount,
	}
	if info.Circle.Name != "" {
		asmr.Brand = &model.Brand{
			RelIDs: []string{fmt.Sprintf("%s:%s", dlsite.Name, info.Circle.SourceID)},
			Name:   info.Circle.Name,
		}
	}
	tagSet := tools.NewSet[string]()
	for _, t := range info.Tags {
		tagSet.Add(t.Name)
		asmr.Tags = append(asmr.Tags, &model.Tag{
			Name: t.Name,
		})
	}
	for _, va := range info.VAS {
		asmr.Staff = append(asmr.Staff, &handler.StaffVo{
			RelIDs:   []string{fmt.Sprintf("%s:%s", Name, va.ID)},
			Name:     va.Name,
			Relation: []model.PersonRelation{model.PRelationCV},
		})
	}

	if len(info.LanguageEditions) == 0 {
		info.LanguageEditions = append(info.LanguageEditions, LanguageEdition{
			WorkNo: info.SourceID,
			Label:  "日本語",
		})
	}
	var lock sync.Mutex
	langM := map[string]*model.ASMRWork{}
	group := errgroup.Group{}
	for i, le := range info.LanguageEditions {
		asmr.Works = append(asmr.Works, &model.ASMRWork{
			RelIDs:   []string{le.WorkNo},
			Language: Lang2Code(le.Label),
			Links:    []model.Link{{Name: Name, Type: model.LinkTypeSource, Url: fmt.Sprintf(AsmrOneWorkUri, le.WorkNo)}},
		})
		langM[asmr.Works[len(asmr.Works)-1].Language] = asmr.Works[len(asmr.Works)-1]
		group.Go(func() error {
			relIDs := []string{le.WorkNo}
			relID, err := dlsite.GetRelID(le.WorkNo)
			if err != nil {
				zaplog.L().With(zap.Error(err), zap.String("work no", le.WorkNo)).Error("dlsite.GetRelID")
			}
			if relID != "" {
				relIDs = append(relIDs, relID)
			}
			asmr.Works[i].RelIDs = relIDs
			return nil
		})
		if le.WorkNo != id {
			group.Go(func() error {
				tags, err := ao.GetWorkTags(le.WorkNo)
				if err != nil {
					return nil
				}
				lock.Lock()
				for _, t := range tags {
					if !tagSet.Has(t.Name) {
						tagSet.Add(t.Name)
						asmr.Tags = append(asmr.Tags, &model.Tag{
							Name: t.Name,
						})
					}
				}
				lock.Unlock()
				return nil
			})
		}
	}

	group.Wait()

	for _, le := range info.OtherLanguageEditionsInDB {
		code := Lang2Code(le.Lang)
		work, ok := langM[code]
		if ok {
			work.RelIDs = tools.NewSet(append(work.RelIDs, le.SourceID)...).Slice()
			work.Links = []model.Link{{Name: Name, Type: model.LinkTypeSource, Url: fmt.Sprintf(AsmrOneWorkUri, le.SourceID)}}
			work.Title = le.Title
			delete(langM, code)
		}
	}
	if len(langM) == 1 {
		for _, work := range langM {
			work.RelIDs = tools.NewSet(append(work.RelIDs, info.SourceID)...).Slice()
			work.Title = info.Title
			work.ReleaseDate = tools.Str2Time(info.Release)
			work.Links = []model.Link{{Name: Name, Type: model.LinkTypeSource, Url: fmt.Sprintf(AsmrOneWorkUri, info.SourceID)}}
			work.SaleCnt = info.DlCount
		}
	}

	return asmr, nil
}

func (ao *AsmrOne) GetWorkTags(id string) ([]*model.Tag, error) {
	uri := fmt.Sprintf(AsmrOneInfoUri, strings.TrimPrefix(id, "RJ"))
	u, err := url.Parse(uri)
	if err != nil {
		return nil, err
	}
	data, err := ao.DoReq(http.MethodGet, u.String(), nil, nil)
	if err != nil {
		return nil, err
	}

	var info WorkInfo
	err = json.Unmarshal(data, &info)
	if err != nil {
		return nil, err
	}

	tags := []*model.Tag{}
	for _, t := range info.Tags {
		tags = append(tags, &model.Tag{
			Name: t.Name,
		})
	}
	return tags, nil
}

func Lang2Code(lang string) string {
	switch lang {
	case "日本語":
		return constant.LANG_JA
	case "繁體中文", "繁体中文":
		return constant.LANG_ZH_TW
	case "简体中文", "簡体中文":
		return constant.LANG_ZH_CN
	default:
		return constant.LANG_JA
	}
}
