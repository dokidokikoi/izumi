package comic

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func makePNG(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func writeZip(t *testing.T, path string, files map[string][]byte) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, data := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestProcessArchiveNaturalOrderAndCover(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "book.cbz")
	red := color.RGBA{R: 255, A: 255}
	blue := color.RGBA{B: 255, A: 255}
	writeZip(t, path, map[string][]byte{
		"10.png":         makePNG(t, 200, 100, blue),
		"2.png":          makePNG(t, 200, 100, blue),
		"1.png":          makePNG(t, 200, 100, red),
		"dir/3.png":      makePNG(t, 200, 100, blue),
		"__MACOSX/9.png": makePNG(t, 10, 10, blue),
		"readme.txt":     []byte("hello"),
	})

	info, err := ProcessArchive(path, CoverOptions{MaxWidth: 50, JPEGQuality: 80})
	if err != nil {
		t.Fatal(err)
	}
	if info.PageCount != 4 {
		t.Fatalf("page count = %d, want 4", info.PageCount)
	}
	if info.FirstImageName != "1.png" {
		t.Fatalf("first image = %q, want 1.png", info.FirstImageName)
	}
	if info.Format != "cbz" {
		t.Fatalf("format = %q", info.Format)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(info.CoverJPEG))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != 50 {
		t.Fatalf("cover width = %d, want 50", cfg.Width)
	}
	if cfg.Height != 25 {
		t.Fatalf("cover height = %d, want 25", cfg.Height)
	}
	img, err := jpeg.Decode(bytes.NewReader(info.CoverJPEG))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := img.At(25, 12).RGBA()
	if r <= g || r <= b {
		t.Fatalf("expected red-ish cover, got r=%d g=%d b=%d", r, g, b)
	}
}

func TestProcessArchiveErrors(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.zip")
	writeZip(t, empty, map[string][]byte{"readme.txt": []byte("x")})
	if _, err := ProcessArchive(empty, CoverOptions{}); err == nil {
		t.Fatal("expected error for zip without images")
	}
	bad := filepath.Join(dir, "bad.zip")
	if err := os.WriteFile(bad, []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ProcessArchive(bad, CoverOptions{}); err == nil {
		t.Fatal("expected error for invalid zip")
	}
}

func TestListPagesAndReadPage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "book.zip")
	p1 := makePNG(t, 10, 10, color.RGBA{R: 255, A: 255})
	p2 := makePNG(t, 10, 10, color.RGBA{G: 255, A: 255})
	p10 := makePNG(t, 10, 10, color.RGBA{B: 255, A: 255})
	writeZip(t, path, map[string][]byte{
		"10.png":     p10,
		"2.png":      p2,
		"1.png":      p1,
		"readme.txt": []byte("hello"),
	})

	pages, err := ListPages(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 3 {
		t.Fatalf("pages = %d, want 3", len(pages))
	}
	wantNames := []string{"1.png", "2.png", "10.png"}
	for i, want := range wantNames {
		if pages[i].Name != want || pages[i].Index != i {
			t.Errorf("page[%d] = %+v, want name %q", i, pages[i], want)
		}
	}

	data, page, err := ReadPage(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if page.Name != "1.png" {
		t.Fatalf("page name = %q", page.Name)
	}
	if !bytes.Equal(data, p1) {
		t.Fatal("page data mismatch")
	}
	if _, _, err := ReadPage(path, 3); err == nil {
		t.Fatal("expected out-of-range error")
	}
	if _, _, err := ReadPage(path, -1); err == nil {
		t.Fatal("expected negative index error")
	}
}

func TestReadPageWithQuality(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "quality.cbz")
	pngData := makePNG(t, 1600, 800, color.RGBA{R: 255, A: 255})
	writeZip(t, path, map[string][]byte{"1.png": pngData})

	original, origPage, err := ReadPageWithQuality(path, 0, "original")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(original, pngData) || origPage.Name != "1.png" {
		t.Fatalf("original page should be untouched: name=%q", origPage.Name)
	}

	low, lowPage, err := ReadPageWithQuality(path, 0, "low")
	if err != nil {
		t.Fatal(err)
	}
	if lowPage.Name != "1.jpg" || ContentTypeOf(lowPage.Name) != "image/jpeg" {
		t.Fatalf("low quality page = %+v", lowPage)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(low))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != 800 || cfg.Height != 400 {
		t.Fatalf("low quality size = %dx%d, want 800x400", cfg.Width, cfg.Height)
	}

	unknown, _, err := ReadPageWithQuality(path, 0, "unknown")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(unknown, pngData) {
		t.Fatal("unknown quality should fall back to original")
	}
}

func TestContentTypeOf(t *testing.T) {
	cases := map[string]string{
		"a.JPG":  "image/jpeg",
		"a.webp": "image/webp",
		"a.png":  "image/png",
		"a.bin":  "application/octet-stream",
	}
	for name, want := range cases {
		if got := ContentTypeOf(name); got != want {
			t.Errorf("ContentTypeOf(%q)=%q want %q", name, got, want)
		}
	}
}

func TestNaturalLess(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"1.jpg", "2.jpg", true},
		{"2.jpg", "10.jpg", true},
		{"10.jpg", "1.jpg", false},
		{"chapter1/page2.jpg", "chapter1/page10.jpg", true},
		{"A.jpg", "a.jpg", false},
	}
	for _, c := range cases {
		if got := NaturalLess(c.a, c.b); got != c.want {
			t.Errorf("NaturalLess(%q,%q)=%v want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestIsArchive(t *testing.T) {
	for _, name := range []string{"a.zip", "a.CBZ", "a.pdf", "a.PDF"} {
		if !IsArchive(name) {
			t.Errorf("IsArchive(%q) = false", name)
		}
	}
	for _, name := range []string{"a.rar", "a.jpg"} {
		if IsArchive(name) {
			t.Errorf("IsArchive(%q) = true", name)
		}
	}
}

func writeMinimalPDF(t *testing.T, path string, pages int) {
	t.Helper()
	kids := make([]string, 0, pages)
	objs := [][]byte{
		[]byte("<< /Type /Catalog /Pages 2 0 R >>"),
		nil, // Pages 占位，稍后填充
		[]byte("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"),
	}
	for i := range pages {
		pageID := len(objs) + 1
		contentID := pageID + 1
		kids = append(kids, fmt.Sprintf("%d 0 R", pageID))
		content := fmt.Sprintf("BT /F1 24 Tf 20 100 Td (Page %d) Tj ET", i+1)
		objs = append(objs,
			[]byte(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 300] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", contentID)),
			[]byte(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content)),
		)
	}
	objs[1] = []byte(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), pages))

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, body := range objs {
		offsets[i] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", i+1, body)
	}
	xrefPos := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n", len(objs)+1)
	buf.WriteString("0000000000 65535 f \n")
	for _, off := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xrefPos)
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestProcessPDFArchive(t *testing.T) {
	for _, bin := range []string{"pdfinfo", "pdftoppm"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("未安装 %s，跳过 PDF 测试", bin)
		}
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "book.pdf")
	writeMinimalPDF(t, path, 3)

	info, err := ProcessArchive(path, CoverOptions{MaxWidth: 100, JPEGQuality: 80})
	if err != nil {
		t.Fatal(err)
	}
	if info.PageCount != 3 {
		t.Fatalf("page count = %d, want 3", info.PageCount)
	}
	if info.Format != "pdf" {
		t.Fatalf("format = %q, want pdf", info.Format)
	}
	if info.FirstImageName != "page-0001.jpg" {
		t.Fatalf("first image = %q", info.FirstImageName)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(info.CoverJPEG))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != 100 {
		t.Fatalf("cover width = %d, want 100", cfg.Width)
	}

	pages, err := ListPages(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 3 || pages[2].Index != 2 || pages[2].Name != "page-0003.jpg" {
		t.Fatalf("pages = %+v", pages)
	}

	data, page, err := ReadPage(path, 1)
	if err != nil {
		t.Fatal(err)
	}
	if page.Index != 1 || page.Name != "page-0002.jpg" || page.Size != uint64(len(data)) {
		t.Fatalf("page = %+v", page)
	}
	if ContentTypeOf(page.Name) != "image/jpeg" {
		t.Fatalf("content type = %q", ContentTypeOf(page.Name))
	}
	if _, _, err := ReadPage(path, 3); err == nil {
		t.Fatal("expected out-of-range error")
	}
}
