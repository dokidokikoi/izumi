// Package book 负责书籍文件（EPUB/PDF/MOBI/AZW3/FB2/TXT/CBZ 等）的格式识别与元数据/封面解析。
package book

import (
	"bytes"
	"html"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	_ "golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

const (
	coverMaxWidth    = 600
	coverJPEGQuality = 82
	maxCoverBytes    = 32 << 20
	maxImagePixels   = 100_000_000
	maxDescBytes     = 8 << 10
)

var supportedExts = map[string]string{
	".epub": "epub",
	".pdf":  "pdf",
	".mobi": "mobi",
	".azw3": "azw3",
	".azw":  "azw",
	".fb2":  "fb2",
	".fbz":  "fbz",
	".txt":  "txt",
	".cbz":  "cbz",
}

// BookInfo 是从书籍文件解析出的元数据与封面。
type BookInfo struct {
	Format      string
	Size        int64
	PageCount   int
	Title       string
	Author      string
	Publisher   string
	Language    string
	ISBN        string
	Description string
	CoverJPEG   []byte
}

// IsBookFile 判断文件名是否为受支持的书籍格式。
func IsBookFile(name string) bool {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".fb2.zip") {
		return true
	}
	_, ok := supportedExts[strings.ToLower(filepath.Ext(name))]
	return ok
}

// FormatOf 返回标准化的格式名（不含点，小写）。
func FormatOf(path string) string {
	lower := strings.ToLower(path)
	if strings.HasSuffix(lower, ".fb2.zip") {
		return "fb2"
	}
	ext := strings.ToLower(filepath.Ext(path))
	if f, ok := supportedExts[ext]; ok {
		return f
	}
	return strings.TrimPrefix(ext, ".")
}

// Stem 返回去掉扩展名后的文件名（支持 .fb2.zip）。
func Stem(path string) string {
	base := filepath.Base(path)
	lower := strings.ToLower(base)
	if strings.HasSuffix(lower, ".fb2.zip") {
		return base[:len(base)-len(".fb2.zip")]
	}
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// Inspect 解析书籍文件。元数据解析失败不会中断导入，而是回退为文件名等基本信息。
func Inspect(path string) (*BookInfo, error) {
	stat, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	info := &BookInfo{
		Format: FormatOf(path),
		Size:   stat.Size(),
	}
	switch info.Format {
	case "epub":
		_ = inspectEPUB(path, info)
	case "pdf":
		inspectPDF(path, info)
	case "mobi", "azw3", "azw":
		_ = inspectMOBI(path, info)
	case "fb2", "fbz":
		_ = inspectFB2(path, info)
	case "cbz":
		inspectCBZ(path, info)
	}
	sanitizeInfo(info)
	return info, nil
}

func sanitizeInfo(info *BookInfo) {
	info.Title = cleanText(info.Title)
	info.Author = cleanText(info.Author)
	info.Publisher = cleanText(info.Publisher)
	info.Language = cleanText(info.Language)
	info.ISBN = cleanText(info.ISBN)
	info.Description = cleanText(info.Description)
	if len(info.Description) > maxDescBytes {
		info.Description = info.Description[:maxDescBytes]
	}
}

var htmlTagRe = regexp.MustCompile(`(?s)<[^>]*>`)

// cleanText 去除 HTML 标签、解码实体并折叠空白。
func cleanText(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "<") {
		s = htmlTagRe.ReplaceAllString(s, " ")
	}
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\u00a0", " ")
	return strings.Join(strings.Fields(s), " ")
}

func trimNull(s string) string {
	s = strings.TrimRight(s, "\x00")
	if !utf8.ValidString(s) {
		return strings.ToValidUTF8(s, "")
	}
	return s
}

// normalizeCover 将任意受支持的图片解码并压缩为 JPEG 封面。
func normalizeCover(data []byte) []byte {
	if len(data) == 0 || len(data) > maxCoverBytes {
		return nil
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxImagePixels {
		return nil
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	var dst image.Image = src
	if w > coverMaxWidth {
		newW := coverMaxWidth
		newH := int(float64(h) * float64(newW) / float64(w))
		if newH < 1 {
			newH = 1
		}
		scaled := image.NewRGBA(image.Rect(0, 0, newW, newH))
		xdraw.CatmullRom.Scale(scaled, scaled.Bounds(), src, bounds, xdraw.Over, nil)
		dst = scaled
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: coverJPEGQuality}); err != nil {
		return nil
	}
	return buf.Bytes()
}

func readAllLimited(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, os.ErrInvalid
	}
	return data, nil
}
