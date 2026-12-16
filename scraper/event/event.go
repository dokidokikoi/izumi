package event

import (
	"izumi/config"
	"izumi/model"
	"izumi/scraper"
	"izumi/scraper/asmrone"
	"izumi/scraper/bangumi"
	"izumi/scraper/dlsite"
	"izumi/scraper/ehentai"
	"izumi/scraper/getchu"
	"izumi/scraper/ggbases"
	"izumi/scraper/hitomi"
	"izumi/scraper/nhentai"
	"izumi/scraper/twodfan"
	"izumi/scraper/vndb"
)

var GameScraperConstructors = map[string]func(header map[string]string, proxy string) scraper.IGameScraper{
	bangumi.Name: bangumi.NewBangumi,
	dlsite.Name: func(header map[string]string, proxy string) scraper.IGameScraper {
		return dlsite.NewDlSite(header, proxy)
	},
	getchu.Name:  getchu.NewGetChu,
	ggbases.Name: ggbases.NewGGBases,
	twodfan.Name: twodfan.NewTwoDFan,
	vndb.Name:    vndb.NewVNDB,
}

var AsmrScraperConstructors = map[string]func(header map[string]string, proxy string) scraper.IAsmrScraper{
	dlsite.Name: func(header map[string]string, proxy string) scraper.IAsmrScraper {
		return dlsite.NewDlSite(header, proxy)
	},
	asmrone.Name: func(header map[string]string, proxy string) scraper.IAsmrScraper {
		return asmrone.NewAsmrOne(header, proxy)
	},
}

var ComicScraperConstructors = map[string]func(header map[string]string, proxy string) scraper.IComicScraper{
	dlsite.Name: func(header map[string]string, proxy string) scraper.IComicScraper {
		return dlsite.NewDlSite(header, proxy)
	},
	ehentai.Name: func(header map[string]string, proxy string) scraper.IComicScraper {
		return ehentai.NewEHentai(header, proxy)
	},
	hitomi.Name: func(header map[string]string, proxy string) scraper.IComicScraper {
		return hitomi.NewHitomi(header, proxy)
	},
	nhentai.Name: func(header map[string]string, proxy string) scraper.IComicScraper {
		return nhentai.NewNHentai(header, proxy)
	},
}

var GameScraperMap = map[string]scraper.IGameScraper{
	// bangumi.BangumiScraper.GetName(): bangumi.BangumiScraper,
	// dlsite.DlSiteScraper.GetName():   dlsite.DlSiteScraper,
	// getchu.GetChuScraper.GetName():   getchu.GetChuScraper,
	// ggbases.GGBasesScraper.GetName(): ggbases.GGBasesScraper,
	// twodfan.TwoDFanScraper.GetName(): twodfan.TwoDFanScraper,
}

var AsmrScraperMap = map[string]scraper.IAsmrScraper{}
var ComicScraperMap = map[string]scraper.IComicScraper{}

func RegisterScraper(scraper scraper.IGameScraper) {
	GameScraperMap[scraper.GetName()] = scraper
}

func RegisterAsmrScraper(scraper scraper.IAsmrScraper) {
	AsmrScraperMap[scraper.GetName()] = scraper
}

func RegisterComicScraper(scraper scraper.IComicScraper) {
	ComicScraperMap[scraper.GetName()] = scraper
}

var ScraperPolicyMap = model.ScraperPolicy{
	bangumi.Name: model.ScraperSubPolicy{
		Header: map[string]string{
			"User-Agent":    bangumi.DefaultHeader_UserAgent,
			"Authorization": "Bearer ",
		},
	},
	dlsite.Name: model.ScraperSubPolicy{
		Header: map[string]string{
			"Sec-Ch-Ua":          dlsite.DefaultHeader_SecChUa,
			"Sec-Ch-Ua-Mobile":   dlsite.DefaultHeader_SecChUaMobile,
			"Sec-Ch-Ua-Platform": dlsite.DefaultHeader_SecChUaPlatform,
			"User-Agent":         config.DefaultUserAgent,
			"Accept-Language":    config.ZhLanguage,
			"Cookie":             dlsite.DefaultHeader_Cookie,
		},
	},
	nhentai.Name: model.ScraperSubPolicy{
		Header: map[string]string{
			"User-Agent":      config.DefaultUserAgent,
			"Accept":          "application/json",
			"Accept-Language": "en-US,en;q=0.9",
		},
	},
	ehentai.Name: model.ScraperSubPolicy{
		Header: map[string]string{
			"User-Agent":      config.DefaultUserAgent,
			"Accept":          "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
			"Accept-Language": "ja,en;q=0.8",
			"Referer":         "https://e-hentai.org/",
		},
	},
	hitomi.Name: model.ScraperSubPolicy{
		Header: map[string]string{
			"User-Agent": config.DefaultUserAgent,
			"Accept":     "application/json",
		},
	},
	getchu.Name: model.ScraperSubPolicy{
		Header: map[string]string{
			"Sec-Ch-Ua":          getchu.DefaultHeader_SecChUa,
			"Sec-Ch-Ua-Mobile":   getchu.DefaultHeader_SecChUaMobile,
			"Sec-Ch-Ua-Platform": getchu.DefaultHeader_SecChUaPlatform,
			"User-Agent":         config.DefaultUserAgent,
			"Referer":            getchu.DefaultHeader_Referer,
			"Accept-Language":    config.ZhLanguage,
			"Cookie":             getchu.DefaultHeader_Cookie,
		},
	},
	ggbases.Name: model.ScraperSubPolicy{
		Header: map[string]string{
			"Referer":         ggbases.GGBasesDomain,
			"User-Agent":      "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/139.0.0.0 Safari/537.36",
			"Accept-Language": "zh-CN,zh;q=0.9,en-US;q=0.8,en;q=0.7",
			"Accept":          "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8,application/signed-exchange;v=b3;q=0.7",
		},
	},
	twodfan.Name: model.ScraperSubPolicy{
		Header: map[string]string{
			"User-Agent":      config.DefaultUserAgent,
			"Referer":         "https://2dfan.com/",
			"Accept-Language": config.ZhLanguage,
			"Cookie":          twodfan.DefaultHeader_Cookie,
		},
	},
	vndb.Name: model.ScraperSubPolicy{
		Header: map[string]string{
			"User-Agent": vndb.DefaultHeader_UserAgent,
		},
	},
	asmrone.Name: model.ScraperSubPolicy{
		Header: map[string]string{
			"User-Agent": bangumi.DefaultHeader_UserAgent,
		},
	},
}
