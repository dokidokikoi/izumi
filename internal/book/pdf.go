package book

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// inspectPDF 借助 poppler-utils（pdfinfo / pdftoppm）提取 PDF 元数据与封面。
// 未安装时静默跳过，不影响书籍导入。
func inspectPDF(filePath string, info *BookInfo) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if out, err := exec.CommandContext(ctx, "pdfinfo", filePath).Output(); err == nil {
		scanner := bufio.NewScanner(strings.NewReader(string(out)))
		for scanner.Scan() {
			line := scanner.Text()
			idx := strings.Index(line, ":")
			if idx <= 0 {
				continue
			}
			key := strings.TrimSpace(line[:idx])
			val := strings.TrimSpace(line[idx+1:])
			if val == "" {
				continue
			}
			switch key {
			case "Title":
				info.Title = val
			case "Author":
				info.Author = val
			case "Subject":
				if info.Description == "" {
					info.Description = val
				}
			case "Pages":
				if n, err := strconv.Atoi(val); err == nil && n > 0 {
					info.PageCount = n
				}
			}
		}
	}

	dir, err := os.MkdirTemp("", "izumi-book-cover-*")
	if err != nil {
		return
	}
	defer os.RemoveAll(dir)
	outPrefix := filepath.Join(dir, "cover")
	cmd := exec.CommandContext(ctx, "pdftoppm",
		"-f", "1", "-l", "1", "-jpeg", "-scale-to", "600", "-singlefile",
		filePath, outPrefix)
	if err := cmd.Run(); err != nil {
		return
	}
	data, err := os.ReadFile(outPrefix + ".jpg")
	if err != nil {
		return
	}
	if cover := normalizeCover(data); len(cover) > 0 {
		info.CoverJPEG = cover
	}
}
