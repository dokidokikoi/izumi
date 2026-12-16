package scraper

import (
	"strings"
	"unicode"

	"izumi/model"
)

// TagKey 把标签文本归一化为稳定的 key：小写、去首尾、空白/下划线/连字符折叠为单个下划线。
func TagKey(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	var b strings.Builder
	lastSep := false
	for _, r := range s {
		if unicode.IsSpace(r) || r == '_' || r == '-' {
			if b.Len() > 0 && !lastSep {
				b.WriteByte('_')
				lastSep = true
			}
			continue
		}
		b.WriteRune(r)
		lastSep = false
	}
	return strings.Trim(b.String(), "_")
}

// NewTag 构造一个规范化 key 的标签。
func NewTag(ns, key, name string) *model.Tag {
	if key == "" {
		key = TagKey(name)
	}
	if name == "" {
		name = strings.ReplaceAll(key, "_", " ")
	}
	return &model.Tag{NS: ns, Key: key, Name: name}
}

// LanguageCode 把各数据源的语言写法规一为 ISO 639-1（未知时返回规范化原文）。
func LanguageCode(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case s == "":
		return ""
	case strings.Contains(s, "japanese"), s == "ja", s == "jp", s == "jpn", strings.Contains(s, "日本語"), strings.Contains(s, "日语"), strings.Contains(s, "日語"):
		return "ja"
	case strings.Contains(s, "english"), s == "en", s == "eng", strings.Contains(s, "英語"), strings.Contains(s, "英语"):
		return "en"
	case strings.Contains(s, "chinese"), s == "zh", s == "zho", strings.Contains(s, "中文"), strings.Contains(s, "中国語"), strings.Contains(s, "汉语"):
		if strings.Contains(s, "traditional") || strings.Contains(s, "繁体") || strings.Contains(s, "繁體") {
			return "zh-tw"
		}
		if strings.Contains(s, "simplified") || strings.Contains(s, "简体") || strings.Contains(s, "簡体") {
			return "zh-cn"
		}
		return "zh"
	case strings.Contains(s, "korean"), s == "ko", s == "kor", strings.Contains(s, "한국어"), strings.Contains(s, "韩语"), strings.Contains(s, "韓国語"), strings.Contains(s, "朝鮮語"):
		return "ko"
	case strings.Contains(s, "spanish"), s == "es", s == "spa", strings.Contains(s, "西班牙"):
		return "es"
	case strings.Contains(s, "french"), s == "fr", s == "fra", strings.Contains(s, "法语"), strings.Contains(s, "フランス語"):
		return "fr"
	case strings.Contains(s, "german"), s == "de", s == "deu", strings.Contains(s, "德语"), strings.Contains(s, "ドイツ語"):
		return "de"
	case strings.Contains(s, "italian"), s == "it", s == "ita", strings.Contains(s, "意大利"), strings.Contains(s, "イタリア語"):
		return "it"
	case strings.Contains(s, "portuguese"), s == "pt", s == "por", strings.Contains(s, "葡萄牙"):
		return "pt"
	case strings.Contains(s, "russian"), s == "ru", s == "rus", strings.Contains(s, "俄语"), strings.Contains(s, "ロシア語"):
		return "ru"
	case strings.Contains(s, "thai"), s == "th", s == "tha", strings.Contains(s, "泰语"), strings.Contains(s, "タイ語"):
		return "th"
	case strings.Contains(s, "vietnamese"), s == "vi", s == "vie", strings.Contains(s, "越南"):
		return "vi"
	case strings.Contains(s, "indonesian"), s == "id", s == "ind", strings.Contains(s, "印尼"):
		return "id"
	}
	return strings.ReplaceAll(s, " ", "_")
}
