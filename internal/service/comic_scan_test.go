package service

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCollectArchivesRecursiveAndLibraryAssignment(t *testing.T) {
	base := t.TempDir()
	magazine := filepath.Join(base, "杂志")
	gallery := filepath.Join(base, "画集")
	nested := filepath.Join(magazine, "2024", "spring")
	hidden := filepath.Join(magazine, ".hidden")
	for _, dir := range []string{nested, gallery, hidden} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{
		filepath.Join(magazine, "a.cbz"),
		filepath.Join(nested, "b.zip"),
		filepath.Join(gallery, "c.zip"),
		filepath.Join(hidden, "ignored.zip"),
		filepath.Join(gallery, "readme.txt"),
	} {
		if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	srv := &comicSrv{}
	archives, err := srv.CollectArchives([]string{magazine, gallery})
	if err != nil {
		t.Fatal(err)
	}
	if len(archives) != 3 {
		t.Fatalf("archives = %+v, want 3", archives)
	}
	got := map[string]string{}
	for _, a := range archives {
		got[a.Path] = a.LibraryPath
	}
	if got[filepath.Join(magazine, "a.cbz")] != magazine {
		t.Fatalf("a.cbz library = %q, want %q", got[filepath.Join(magazine, "a.cbz")], magazine)
	}
	if got[filepath.Join(nested, "b.zip")] != magazine {
		t.Fatalf("nested b.zip library = %q, want %q", got[filepath.Join(nested, "b.zip")], magazine)
	}
	if got[filepath.Join(gallery, "c.zip")] != gallery {
		t.Fatalf("c.zip library = %q, want %q", got[filepath.Join(gallery, "c.zip")], gallery)
	}
}

func TestCollectArchivesFromPathUsesConfiguredLibraryRoot(t *testing.T) {
	base := t.TempDir()
	library := filepath.Join(base, "杂志")
	sub := filepath.Join(library, "issue")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(sub, "a.zip")
	if err := os.WriteFile(archive, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	srv := &comicSrv{}
	archives, err := srv.CollectArchivesFromPath(sub, []string{library})
	if err != nil {
		t.Fatal(err)
	}
	if len(archives) != 1 || archives[0].LibraryPath != library {
		t.Fatalf("archives = %+v, want library %q", archives, library)
	}

	// 不在任何配置库根下时，以所选目录本身作为分类
	other := filepath.Join(base, "独立")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "c.cbz"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	archives, err = srv.CollectArchivesFromPath(other, []string{library})
	if err != nil {
		t.Fatal(err)
	}
	if len(archives) != 1 || archives[0].LibraryPath != other {
		t.Fatalf("archives = %+v, want fallback library %q", archives, other)
	}
}
