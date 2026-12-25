package scraper

import (
	"net/url"
	"regexp"
	"strings"
)

// GameScrapeTarget 表示从相关链接解析出的刮削目标。
type GameScrapeTarget struct {
	Name string // scraper 名称
	URL  string // 传递给 scraper.GetGameItem 的地址 / ID
}

var (
	bangumiSubjectRe = regexp.MustCompile(`/(?:v0/)?subjects?/(\d+)`)
	vndbIDRe         = regexp.MustCompile(`^/(v\d+)`)
	dlsiteProductRe  = regexp.MustCompile(`/product_id/([A-Za-z]{2}\d+)`)
	twoDFanPathRe    = regexp.MustCompile(`^/(?:subjects|downloads)/\d+`)
)

func hostMatches(host string, domains ...string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	host = strings.TrimPrefix(host, "www.")
	for _, d := range domains {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

// ResolveGameURL 将游戏相关链接中的 URL 解析为对应刮削源与规范化的刮削地址。
// 支持 Bangumi / DLsite / Getchu / GGBases / 2DFan / VNDB。
func ResolveGameURL(raw string) (GameScrapeTarget, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return GameScrapeTarget{}, false
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + strings.TrimLeft(raw, "/")
	}
	u, err := url.Parse(raw)
	if err != nil || u == nil || u.Host == "" {
		return GameScrapeTarget{}, false
	}
	host := u.Hostname()
	path := u.Path

	// Bangumi: 链接通常为 https://bangumi.tv/subject/123，刮削器需要 API 地址。
	if hostMatches(host, "bangumi.tv", "bgm.tv", "api.bgm.tv") {
		if m := bangumiSubjectRe.FindStringSubmatch(path); len(m) == 2 {
			return GameScrapeTarget{
				Name: "bangumi",
				URL:  "https://api.bgm.tv/v0/subjects/" + m[1],
			}, true
		}
		return GameScrapeTarget{}, false
	}

	// VNDB: 链接为 https://vndb.org/v123，刮削器需要 v123。
	if hostMatches(host, "vndb.org") {
		if m := vndbIDRe.FindStringSubmatch(path); len(m) == 2 {
			return GameScrapeTarget{Name: "vndb", URL: m[1]}, true
		}
		return GameScrapeTarget{}, false
	}

	// DLsite: 规范化到作品详情页。
	if hostMatches(host, "dlsite.com") {
		id := ""
		if m := dlsiteProductRe.FindStringSubmatch(path); len(m) == 2 {
			id = m[1]
		} else if pid := u.Query().Get("product_id"); pid != "" {
			id = pid
		}
		if id == "" {
			return GameScrapeTarget{}, false
		}
		return GameScrapeTarget{
			Name: "dlsite",
			URL:  "https://www.dlsite.com/maniax/work/=/product_id/" + strings.ToUpper(id) + ".html",
		}, true
	}

	// Getchu: 需带 id 查询参数。
	if hostMatches(host, "getchu.com") {
		if u.Query().Get("id") == "" {
			return GameScrapeTarget{}, false
		}
		u.Scheme = "https"
		return GameScrapeTarget{Name: "getchu", URL: u.String()}, true
	}

	// GGBases: 详情页 URL 需带 id 查询参数。
	if hostMatches(host, "ggbases.dlgal.com", "ggbases.com", "dlgal.com") && strings.Contains(strings.ToLower(host), "ggbases") {
		if u.Query().Get("id") == "" {
			return GameScrapeTarget{}, false
		}
		u.Scheme = "https"
		return GameScrapeTarget{Name: "ggbases", URL: u.String()}, true
	}

	// 2DFan: 主题 / 下载页。
	if hostMatches(host, "2dfan.com") {
		if !twoDFanPathRe.MatchString(path) {
			return GameScrapeTarget{}, false
		}
		u.Scheme = "https"
		return GameScrapeTarget{Name: "2dfan", URL: u.String()}, true
	}

	return GameScrapeTarget{}, false
}

// ResolveGameURLs 批量解析链接并去重（按 scraper+url）。
func ResolveGameURLs(urls []string) []GameScrapeTarget {
	seen := make(map[string]struct{}, len(urls))
	targets := make([]GameScrapeTarget, 0, len(urls))
	for _, raw := range urls {
		t, ok := ResolveGameURL(raw)
		if !ok {
			continue
		}
		key := t.Name + "\x00" + t.URL
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		targets = append(targets, t)
	}
	return targets
}
