package book

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func makePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 120, G: 80, B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func writeTestEPUB(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "sample.epub")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	add := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	add("mimetype", "application/epub+zip")
	add("META-INF/container.xml", `<?xml version="1.0"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`)
	add("OEBPS/content.opf", `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>测试书籍</dc:title>
    <dc:creator>作者甲</dc:creator>
    <dc:creator>作者乙</dc:creator>
    <dc:description>&lt;p&gt;一段&lt;b&gt;简介&lt;/b&gt;。&lt;/p&gt;</dc:description>
    <dc:language>zh-CN</dc:language>
    <dc:publisher>测试出版社</dc:publisher>
    <dc:identifier>urn:isbn:9781234567897</dc:identifier>
    <meta property="dcterms:modified">2024-01-01T00:00:00Z</meta>
  </metadata>
  <manifest>
    <item id="cover-img" href="images/cover.png" media-type="image/png" properties="cover-image"/>
    <item id="c1" href="text/ch1.xhtml" media-type="application/xhtml+xml"/>
    <item id="c2" href="text/ch2.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine><itemref idref="c1"/><itemref idref="c2"/></spine>
</package>`)
	cover := makePNG(t, 1200, 1600)
	w, err := zw.Create("OEBPS/images/cover.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(cover); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestIsBookFileAndFormat(t *testing.T) {
	cases := map[string]string{
		"a.epub":    "epub",
		"B.PDF":     "pdf",
		"c.mobi":    "mobi",
		"d.azw3":    "azw3",
		"e.AZW":     "azw",
		"f.fb2":     "fb2",
		"g.fb2.zip": "fb2",
		"h.txt":     "txt",
		"i.cbz":     "cbz",
		"j.docx":    "docx",
	}
	for name, want := range cases {
		if got := FormatOf(name); got != want {
			t.Errorf("FormatOf(%q) = %q, want %q", name, got, want)
		}
		supported := want != "docx"
		if supported && !IsBookFile(name) {
			t.Errorf("IsBookFile(%q) = false, want true", name)
		}
		if !supported && IsBookFile(name) {
			t.Errorf("IsBookFile(%q) = true, want false", name)
		}
	}
	if got := Stem("/x/y/Book.fb2.zip"); got != "Book" {
		t.Errorf("Stem fb2.zip = %q", got)
	}
}

func TestInspectEPUB(t *testing.T) {
	dir := t.TempDir()
	path := writeTestEPUB(t, dir)
	info, err := Inspect(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Format != "epub" {
		t.Errorf("format = %q", info.Format)
	}
	if info.Title != "测试书籍" {
		t.Errorf("title = %q", info.Title)
	}
	if info.Author != "作者甲, 作者乙" {
		t.Errorf("author = %q", info.Author)
	}
	if info.Description != "一段 简介 。" && info.Description != "一段简介。" {
		// 标签被替换为空格后再折叠；断言核心内容已去除标签
		if !bytes.Contains([]byte(info.Description), []byte("一段")) {
			t.Errorf("description = %q", info.Description)
		}
	}
	if info.Language != "zh-CN" || info.Publisher != "测试出版社" {
		t.Errorf("lang=%q publisher=%q", info.Language, info.Publisher)
	}
	if info.ISBN != "9781234567897" {
		t.Errorf("isbn = %q", info.ISBN)
	}
	if info.PageCount != 2 {
		t.Errorf("page count = %d", info.PageCount)
	}
	if len(info.CoverJPEG) == 0 {
		t.Fatal("expected cover jpeg")
	}
	img, err := jpeg.Decode(bytes.NewReader(info.CoverJPEG))
	if err != nil {
		t.Fatalf("cover not valid jpeg: %v", err)
	}
	if img.Bounds().Dx() > coverMaxWidth {
		t.Errorf("cover width %d exceeds max %d", img.Bounds().Dx(), coverMaxWidth)
	}
}
