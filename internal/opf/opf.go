// Package opf 生成 Calibre 风格的 OPF 2.0 元数据文件。
package opf

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type Identifier struct {
	Scheme string
	Value  string
}

type Book struct {
	UUID        string
	Title       string
	TitleSort   string
	Creators    []string
	Publisher   string
	Subjects    []string
	Description string
	Language    string
	Date        string
	Identifiers []Identifier
	Rating      int
	Timestamp   string
	CoverHref   string
}

// Marshal 生成与 Calibre metadata.opf 一致的 OPF 2.0 XML。
func (b Book) Marshal() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(`<?xml version='1.0' encoding='utf-8'?>` + "\n")
	buf.WriteString(`<package xmlns="http://www.idpf.org/2007/opf" unique-identifier="uuid_id" version="2.0">` + "\n")
	buf.WriteString("    <metadata xmlns:dc=\"http://purl.org/dc/elements/1.1/\" xmlns:opf=\"http://www.idpf.org/2007/opf\">\n")

	if b.UUID != "" {
		fmt.Fprintf(&buf, "        <dc:identifier opf:scheme=\"uuid\" id=\"uuid_id\">%s</dc:identifier>\n", esc(b.UUID))
	}
	if b.Title != "" {
		writeTextElement(&buf, "        ", "dc:title", b.Title)
	}
	for _, c := range b.Creators {
		if strings.TrimSpace(c) == "" {
			continue
		}
		fmt.Fprintf(&buf, "        <dc:creator opf:file-as=%s opf:role=\"aut\">%s</dc:creator>\n", quoteAttr(c), esc(c))
	}
	if b.Date != "" {
		writeTextElement(&buf, "        ", "dc:date", b.Date)
	}
	if b.Description != "" {
		writeTextElement(&buf, "        ", "dc:description", b.Description)
	}
	if b.Publisher != "" {
		writeTextElement(&buf, "        ", "dc:publisher", b.Publisher)
	}
	for _, id := range b.Identifiers {
		if id.Scheme == "" || id.Value == "" {
			continue
		}
		fmt.Fprintf(&buf, "        <dc:identifier opf:scheme=%s>%s</dc:identifier>\n", quoteAttr(id.Scheme), esc(id.Value))
	}
	if b.Language != "" {
		writeTextElement(&buf, "        ", "dc:language", b.Language)
	}
	for _, s := range b.Subjects {
		if strings.TrimSpace(s) == "" {
			continue
		}
		writeTextElement(&buf, "        ", "dc:subject", s)
	}

	if len(b.Creators) > 0 {
		links := make(map[string]string, len(b.Creators))
		for _, c := range b.Creators {
			if strings.TrimSpace(c) != "" {
				links[c] = ""
			}
		}
		if len(links) > 0 {
			if data, err := json.Marshal(links); err == nil {
				writeMeta(&buf, "        ", "calibre:author_link_map", string(data))
			}
		}
	}
	if b.Rating > 0 {
		writeMeta(&buf, "        ", "calibre:rating", fmt.Sprintf("%d", b.Rating))
	}
	if b.Timestamp != "" {
		writeMeta(&buf, "        ", "calibre:timestamp", b.Timestamp)
	}
	titleSort := b.TitleSort
	if titleSort == "" {
		titleSort = b.Title
	}
	if titleSort != "" {
		writeMeta(&buf, "        ", "calibre:title_sort", titleSort)
	}

	buf.WriteString("    </metadata>\n")
	if b.CoverHref != "" {
		buf.WriteString("    <guide>\n")
		fmt.Fprintf(&buf, "        <reference type=\"cover\" title=\"封面\" href=%s/>\n", quoteAttr(b.CoverHref))
		buf.WriteString("    </guide>\n")
	}
	buf.WriteString("</package>\n")
	return buf.Bytes(), nil
}

// Write 原子写入 OPF 文件：同目录临时文件 -> Sync -> Rename。
func Write(path string, b Book) error {
	data, err := b.Marshal()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	ok = true
	return nil
}

func writeTextElement(w io.Writer, indent, name, value string) {
	fmt.Fprintf(w, "%s<%s>%s</%s>\n", indent, name, esc(value), name)
}

func writeMeta(w io.Writer, indent, name, content string) {
	fmt.Fprintf(w, "%s<meta name=%s content=%s/>\n", indent, quoteAttr(name), quoteAttr(content))
}

func quoteAttr(s string) string {
	return `"` + esc(s) + `"`
}

func esc(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(sanitizeXML(s)))
	return b.String()
}

// sanitizeXML 移除 XML 1.0 不允许的控制字符，避免生成非法 XML。
func sanitizeXML(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == 0x9 || r == 0xA || r == 0xD:
			b.WriteRune(r)
		case r >= 0x20 && r <= 0xD7FF:
			b.WriteRune(r)
		case r >= 0xE000 && r <= 0xFFFD:
			b.WriteRune(r)
		case r >= 0x10000 && r <= 0x10FFFF:
			b.WriteRune(r)
		}
	}
	return b.String()
}
