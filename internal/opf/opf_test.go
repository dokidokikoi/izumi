package opf

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBookMarshal(t *testing.T) {
	b := Book{
		UUID:        "0d7e8f3a-0000-0000-0000-000000000000",
		Title:       "A & B <C>",
		TitleSort:   "B, A & C",
		Creators:    []string{`Artist "One"`, "Artist Two"},
		Publisher:   "Circle & Co",
		Subjects:    []string{"big breasts", "NTR"},
		Description: "line1\nline2",
		Language:    "ja",
		Date:        "2026-10-30T00:00:00+00:00",
		Identifiers: []Identifier{{Scheme: "NHENTAI", Value: "123"}},
		Rating:      9,
		Timestamp:   "2026-10-30T12:00:00.000000+00:00",
		CoverHref:   "book.jpg",
	}
	data, err := b.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	for _, want := range []string{
		`<?xml version='1.0' encoding='utf-8'?>`,
		`<dc:identifier opf:scheme="uuid" id="uuid_id">0d7e8f3a-0000-0000-0000-000000000000</dc:identifier>`,
		`<dc:title>A &amp; B &lt;C&gt;</dc:title>`,
		`<dc:creator opf:file-as="Artist &#34;One&#34;" opf:role="aut">Artist &#34;One&#34;</dc:creator>`,
		`<dc:creator opf:file-as="Artist Two" opf:role="aut">Artist Two</dc:creator>`,
		`<dc:publisher>Circle &amp; Co</dc:publisher>`,
		`<dc:identifier opf:scheme="NHENTAI">123</dc:identifier>`,
		`<dc:language>ja</dc:language>`,
		`<dc:subject>big breasts</dc:subject>`,
		`<meta name="calibre:rating" content="9"/>`,
		`<meta name="calibre:timestamp" content="2026-10-30T12:00:00.000000+00:00"/>`,
		`<meta name="calibre:title_sort" content="B, A &amp; C"/>`,
		`<reference type="cover" title="封面" href="book.jpg"/>`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("output missing %q\n%s", want, s)
		}
	}
	for _, unwanted := range []string{`<manifest>`, `urn:uuid:`, `<dc:source>`} {
		if strings.Contains(s, unwanted) {
			t.Errorf("output should not contain %q\n%s", unwanted, s)
		}
	}
	dec := xml.NewDecoder(strings.NewReader(s))
	for {
		if _, err := dec.Token(); err != nil {
			if err.Error() == "EOF" {
				break
			}
			t.Fatalf("invalid xml: %v", err)
		}
	}
}

func TestSanitizeInvalidXML(t *testing.T) {
	b := Book{Title: "bad\x00title\x0b"}
	data, err := b.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsRune(string(data), 0) {
		t.Fatal("invalid control rune was not removed")
	}
}

func TestWriteAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "book.opf")
	if err := Write(path, Book{Title: "hello", CoverHref: "book.jpg"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			t.Fatalf("temp file left behind: %s", e.Name())
		}
	}
}
