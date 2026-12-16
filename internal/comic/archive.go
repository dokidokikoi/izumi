// Package comic 负责漫画压缩包（ZIP/CBZ）与 PDF 的解析、页数统计、封面生成与分页读取。
package comic

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/md5"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	stddraw "image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	_ "golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

const (
	// maxImageBytes 限制单个压缩包条目的读取大小，防止异常 ZIP 占用过多内存。
	maxImageBytes = 128 << 20
	// maxImagePixels 限制解码后的像素总量，防止图片炸弹。
	maxImagePixels = 100_000_000

	// PDF 页面按宽度渲染为 JPEG，保证阅读清晰度同时控制体积。
	defaultPDFPageWidth   = 1400
	defaultPDFPageQuality = 85
)

var errPDFToolsMissing = errors.New("PDF 支持需要安装 poppler-utils（pdfinfo / pdftoppm）")

func isPDF(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".pdf")
}

var imageExts = map[string]struct{}{
	".jpg":  {},
	".jpeg": {},
	".png":  {},
	".gif":  {},
	".webp": {},
	".bmp":  {},
	".tif":  {},
	".tiff": {},
}

type CoverOptions struct {
	MaxWidth    int
	JPEGQuality int
}

type ArchiveInfo struct {
	PageCount      int
	Size           int64
	Format         string
	FirstImageName string
	CoverJPEG      []byte
}

// Page 是压缩包内的一个图片页（按自然顺序排序后的位置）。
type Page struct {
	Index          int       `json:"index"`
	Name           string    `json:"name"`
	Size           uint64    `json:"size"`
	CompressedSize uint64    `json:"compressed_size"`
	CRC32          uint32    `json:"-"`
	Modified       time.Time `json:"-"`
}

type imageEntry struct {
	file *zip.File
	name string
	idx  int
}

// ProcessArchive 解析 ZIP/CBZ 或 PDF，统计页数并生成 JPEG 封面。
func ProcessArchive(path string, opts CoverOptions) (*ArchiveInfo, error) {
	if isPDF(path) {
		return processPDF(path, opts)
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()

	stat, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	entries := imageEntries(zr)
	if len(entries) == 0 {
		return nil, errors.New("压缩包内没有图片")
	}

	for _, e := range entries {
		data, err := readZipEntry(e.file)
		if err != nil {
			continue
		}
		cover, err := makeCover(data, opts)
		if err != nil {
			continue
		}
		return &ArchiveInfo{
			PageCount:      len(entries),
			Size:           stat.Size(),
			Format:         FormatOf(path),
			FirstImageName: e.name,
			CoverJPEG:      cover,
		}, nil
	}
	return nil, errors.New("压缩包内没有可解码的图片")
}

func processPDF(path string, opts CoverOptions) (*ArchiveInfo, error) {
	stat, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	pageCount, err := pdfPageCount(path)
	if err != nil {
		return nil, err
	}
	if pageCount <= 0 {
		return nil, errors.New("PDF 没有页面")
	}
	maxWidth := opts.MaxWidth
	if maxWidth <= 0 {
		maxWidth = 800
	}
	quality := opts.JPEGQuality
	if quality <= 0 {
		quality = defaultPDFPageQuality
	}
	cover, err := renderPDFPage(path, 0, maxWidth, quality)
	if err != nil {
		return nil, err
	}
	return &ArchiveInfo{
		PageCount:      pageCount,
		Size:           stat.Size(),
		Format:         FormatOf(path),
		FirstImageName: pdfPageName(0),
		CoverJPEG:      cover,
	}, nil
}

// ListPages 返回压缩包内按自然顺序排序的图片页，或 PDF 的页面列表（从 0 开始）。
func ListPages(path string) ([]Page, error) {
	if isPDF(path) {
		return listPDFPages(path)
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()

	entries := imageEntries(zr)
	pages := make([]Page, 0, len(entries))
	for i, e := range entries {
		pages = append(pages, pageFromEntry(i, e))
	}
	return pages, nil
}

// PageQuality 描述页面输出质量预设；MaxWidth 为 0 表示 ZIP/CBZ 返回原始图片。
type PageQuality struct {
	Key         string
	MaxWidth    int
	RenderWidth int
	JPEGQuality int
}

var pageQualityPresets = map[string]PageQuality{
	"original": {Key: "original", MaxWidth: 0, RenderWidth: 2000, JPEGQuality: 90},
	"high":     {Key: "high", MaxWidth: 1600, RenderWidth: 1600, JPEGQuality: 88},
	"medium":   {Key: "medium", MaxWidth: 1200, RenderWidth: 1200, JPEGQuality: 80},
	"low":      {Key: "low", MaxWidth: 800, RenderWidth: 800, JPEGQuality: 70},
}

// ParsePageQuality 解析页面质量参数，未知值回退为原图。
func ParsePageQuality(value string) PageQuality {
	key := strings.ToLower(strings.TrimSpace(value))
	if preset, ok := pageQualityPresets[key]; ok {
		return preset
	}
	return pageQualityPresets["original"]
}

// ReadPage 读取 0-based 索引对应的页面内容。页码越界返回 os.ErrNotExist。
func ReadPage(path string, index int) ([]byte, Page, error) {
	return ReadPageWithQuality(path, index, "")
}

// ReadPageWithQuality 按指定质量读取页面；ZIP/CBZ 在非原图质量下缩放并重编码为 JPEG。
func ReadPageWithQuality(path string, index int, quality string) ([]byte, Page, error) {
	if index < 0 {
		return nil, Page{}, os.ErrNotExist
	}
	preset := ParsePageQuality(quality)
	if isPDF(path) {
		return readPDFPage(path, index, preset)
	}
	if preset.MaxWidth == 0 {
		return readZipPage(path, index)
	}

	data, page, err := readZipPage(path, index)
	if err != nil {
		return nil, Page{}, err
	}
	stat, err := os.Stat(path)
	if err != nil {
		return nil, Page{}, err
	}
	cachePath := pageCachePath(path, stat, index, "zip|"+preset.Key)
	converted, err := os.ReadFile(cachePath)
	if err != nil {
		converted, err = makeCover(data, CoverOptions{MaxWidth: preset.MaxWidth, JPEGQuality: preset.JPEGQuality})
		if err != nil {
			return nil, Page{}, err
		}
		writePageCache(cachePath, converted)
	}
	page.Name = strings.TrimSuffix(page.Name, filepath.Ext(page.Name)) + ".jpg"
	page.Size = uint64(len(converted))
	page.CRC32 = crc32.ChecksumIEEE(converted)
	return converted, page, nil
}

func readZipPage(path string, index int) ([]byte, Page, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, Page{}, err
	}
	defer zr.Close()

	entries := imageEntries(zr)
	if index >= len(entries) {
		return nil, Page{}, os.ErrNotExist
	}
	data, err := readZipEntry(entries[index].file)
	if err != nil {
		return nil, Page{}, err
	}
	return data, pageFromEntry(index, entries[index]), nil
}

func pageFromEntry(index int, e imageEntry) Page {
	return Page{
		Index:          index,
		Name:           e.name,
		Size:           e.file.UncompressedSize64,
		CompressedSize: e.file.CompressedSize64,
		CRC32:          e.file.CRC32,
		Modified:       e.file.Modified,
	}
}

// imageEntries 过滤并自然排序压缩包内的图片条目。
func imageEntries(zr *zip.ReadCloser) []imageEntry {
	var images []imageEntry
	for i, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := f.Name
		base := filepath.Base(name)
		lowerName := strings.ToLower(name)
		if strings.HasPrefix(base, ".") || strings.Contains(lowerName, "__macosx/") {
			continue
		}
		if _, ok := imageExts[strings.ToLower(filepath.Ext(base))]; !ok {
			continue
		}
		images = append(images, imageEntry{file: f, name: name, idx: i})
	}
	sort.SliceStable(images, func(i, j int) bool {
		if NaturalLess(images[i].name, images[j].name) {
			return true
		}
		if NaturalLess(images[j].name, images[i].name) {
			return false
		}
		return images[i].idx < images[j].idx
	})
	return images
}

func readZipEntry(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, maxImageBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxImageBytes {
		return nil, errors.New("压缩包内图片过大")
	}
	return data, nil
}

func makeCover(data []byte, opts CoverOptions) ([]byte, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxImagePixels {
		return nil, errors.New("图片尺寸非法或过大")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	maxWidth := opts.MaxWidth
	if maxWidth <= 0 {
		maxWidth = 800
	}
	quality := opts.JPEGQuality
	if quality <= 0 {
		quality = 85
	}

	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 {
		return nil, errors.New("图片尺寸非法")
	}

	targetWidth, targetHeight := width, height
	if width > maxWidth {
		targetWidth = maxWidth
		targetHeight = int(math.Round(float64(height) * float64(targetWidth) / float64(width)))
		if targetHeight < 1 {
			targetHeight = 1
		}
	}

	dst := image.NewRGBA(image.Rect(0, 0, targetWidth, targetHeight))
	// 白底填充，避免 PNG/WebP 透明区域在 JPEG 中变黑。
	stddraw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, stddraw.Src)
	if targetWidth == width && targetHeight == height {
		stddraw.Draw(dst, dst.Bounds(), img, bounds.Min, stddraw.Over)
	} else {
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, bounds, xdraw.Over, nil)
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func pdfPageName(index int) string {
	return fmt.Sprintf("page-%04d.jpg", index+1)
}

// pdfPageCount 调用 pdfinfo 获取 PDF 页数。
func pdfPageCount(path string) (int, error) {
	if _, err := exec.LookPath("pdfinfo"); err != nil {
		return 0, errPDFToolsMissing
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "pdfinfo", path)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return 0, fmt.Errorf("读取 PDF 信息失败: %s", msg)
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "Pages:") {
			continue
		}
		count, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "Pages:")))
		if err != nil || count <= 0 {
			return 0, errors.New("PDF 页数无效")
		}
		return count, nil
	}
	return 0, errors.New("无法解析 PDF 页数")
}

func listPDFPages(path string) ([]Page, error) {
	stat, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	count, err := pdfPageCount(path)
	if err != nil {
		return nil, err
	}
	pages := make([]Page, 0, count)
	for i := range count {
		pages = append(pages, Page{
			Index:    i,
			Name:     pdfPageName(i),
			Modified: stat.ModTime(),
		})
	}
	return pages, nil
}

// renderPDFPage 通过 pdftoppm 将指定页渲染为 JPEG。
func renderPDFPage(path string, index, width, quality int) ([]byte, error) {
	if _, err := exec.LookPath("pdftoppm"); err != nil {
		return nil, errPDFToolsMissing
	}
	if width <= 0 {
		width = defaultPDFPageWidth
	}
	if quality <= 0 {
		quality = defaultPDFPageQuality
	}

	tmpDir, err := os.MkdirTemp("", "izumi-pdf-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	prefix := filepath.Join(tmpDir, "page")
	page := strconv.Itoa(index + 1)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "pdftoppm",
		"-f", page,
		"-l", page,
		"-jpeg",
		"-jpegopt", fmt.Sprintf("quality=%d", quality),
		"-scale-to-x", strconv.Itoa(width),
		"-scale-to-y", "-1",
		"-singlefile",
		path,
		prefix,
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("渲染 PDF 页面失败: %s", msg)
	}
	data, err := os.ReadFile(prefix + ".jpg")
	if err != nil {
		return nil, err
	}
	return data, nil
}

func pageCachePath(path string, stat os.FileInfo, index int, variant string) string {
	key := fmt.Sprintf("%s|%d|%d|%d|%s", path, stat.Size(), stat.ModTime().UnixNano(), index, variant)
	sum := fmt.Sprintf("%x", md5.Sum([]byte(key)))
	return filepath.Join(os.TempDir(), "izumi-comic-page-cache", sum+".jpg")
}

func writePageCache(cachePath string, data []byte) {
	dir := filepath.Dir(cachePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return
	}
	if err := tmp.Close(); err != nil {
		return
	}
	_ = os.Rename(name, cachePath)
}

func readPDFPage(path string, index int, preset PageQuality) ([]byte, Page, error) {
	stat, err := os.Stat(path)
	if err != nil {
		return nil, Page{}, err
	}
	count, err := pdfPageCount(path)
	if err != nil {
		return nil, Page{}, err
	}
	if index >= count {
		return nil, Page{}, os.ErrNotExist
	}

	width := preset.RenderWidth
	if width <= 0 {
		width = defaultPDFPageWidth
	}
	quality := preset.JPEGQuality
	if quality <= 0 {
		quality = defaultPDFPageQuality
	}
	page := Page{
		Index:    index,
		Name:     pdfPageName(index),
		Modified: stat.ModTime(),
	}
	cachePath := pageCachePath(path, stat, index, fmt.Sprintf("pdf|%d|%d", width, quality))
	data, err := os.ReadFile(cachePath)
	if err != nil {
		data, err = renderPDFPage(path, index, width, quality)
		if err != nil {
			return nil, Page{}, err
		}
		writePageCache(cachePath, data)
	}
	page.Size = uint64(len(data))
	page.CRC32 = crc32.ChecksumIEEE(data)
	return data, page, nil
}

// FormatOf 返回 zip/cbz/pdf（小写，不含点）。
func FormatOf(path string) string {
	return strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
}

// IsArchive 判断文件名是否是受支持的漫画文件（ZIP/CBZ 或 PDF）。
func IsArchive(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".zip", ".cbz", ".pdf":
		return true
	default:
		return false
	}
}

// ContentTypeOf 返回漫画页面图片的 MIME 类型。
func ContentTypeOf(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".bmp":
		return "image/bmp"
	case ".tif", ".tiff":
		return "image/tiff"
	default:
		return "application/octet-stream"
	}
}

// NaturalLess 按自然顺序比较字符串：数字段按数值比较，其它字符不区分大小写。
func NaturalLess(a, b string) bool {
	ar, br := []rune(a), []rune(b)
	i, j := 0, 0
	for i < len(ar) && j < len(br) {
		if unicode.IsDigit(ar[i]) && unicode.IsDigit(br[j]) {
			si, sj := i, j
			for i < len(ar) && unicode.IsDigit(ar[i]) {
				i++
			}
			for j < len(br) && unicode.IsDigit(br[j]) {
				j++
			}
			an := strings.TrimLeft(string(ar[si:i]), "0")
			bn := strings.TrimLeft(string(br[sj:j]), "0")
			if an == "" {
				an = "0"
			}
			if bn == "" {
				bn = "0"
			}
			if len(an) != len(bn) {
				return len(an) < len(bn)
			}
			if an != bn {
				return an < bn
			}
			continue
		}
		la, lb := unicode.ToLower(ar[i]), unicode.ToLower(br[j])
		if la != lb {
			return la < lb
		}
		i++
		j++
	}
	return i == len(ar) && j < len(br)
}
