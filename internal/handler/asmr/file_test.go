package asmr

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveWorkFile(t *testing.T) {
	root := t.TempDir()
	audio := filepath.Join(root, "WAV", "Track01.wav")
	if err := os.MkdirAll(filepath.Dir(audio), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(audio, []byte("audio"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := resolveWorkFile(root, "WAV/Track01.wav")
	if err != nil {
		t.Fatalf("resolveWorkFile() error = %v", err)
	}
	want, err := filepath.EvalSymlinks(audio)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("resolveWorkFile() = %q, want %q", got, want)
	}
}

func TestResolveWorkFileRejectsTraversal(t *testing.T) {
	root := t.TempDir()

	for _, relative := range []string{
		"",
		"..",
		"../secret.wav",
		"../../etc/passwd",
		"/etc/passwd",
		"WAV/../../secret.wav",
	} {
		if _, err := resolveWorkFile(root, relative); err == nil {
			t.Errorf("resolveWorkFile(%q) expected error", relative)
		}
	}
}

func TestResolveWorkFileRejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.wav")
	if err := os.WriteFile(outside, []byte("audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link.wav")); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}

	if _, err := resolveWorkFile(root, "link.wav"); err == nil {
		t.Fatal("resolveWorkFile() followed a symlink outside of the work directory")
	}
}

func TestWorkFileContentType(t *testing.T) {
	cases := map[string]string{
		"track.wav":     "audio/wav",
		"track.mp3":     "audio/mpeg",
		"track.vtt":     "text/vtt; charset=utf-8",
		"track.srt":     "text/plain; charset=utf-8",
		"track.ass":     "text/plain; charset=utf-8",
		"track.unknown": "",
		"Track01.WAV":   "audio/wav",
	}
	for name, want := range cases {
		if got := workFileContentType(name); got != want {
			t.Errorf("workFileContentType(%q) = %q, want %q", name, got, want)
		}
	}
}
