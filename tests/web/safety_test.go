package tests

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shootercheng/disk/v3/internal/safety"
)

func TestIsProtectedPath(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"/home/scd/Downloads/cline/lib/bin/darwin-arm64/node", false},
		{"/home/scd/Downloads/cline/lib/bin", false},
		{"/home/scd/projects/app/usr/readme.md", false},
		{"/bin/bash", true},
		{"/usr/local/bin/go", true},
		{"/etc/passwd", true},
		{"/sbin/mount", true},
		{"/System/Library/CoreServices", true},
		{"/Library/Keychains/login.keychain", true},
		{"/home/user/.ssh/id_rsa", true},
		{"/home/user/repo/.git/HEAD", true},
		{"/home/user/.gnupg/secring.gpg", true},
		{"C:\\Windows\\System32\\cmd.exe", true},
		{"C:\\Windows\\SysWOW64\\kernel32.dll", true},
	}

	for _, tc := range cases {
		if got := safety.IsProtectedPath(tc.path); got != tc.want {
			t.Errorf("IsProtectedPath(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestParseAndFormatSize(t *testing.T) {
	if got := safety.ParseSize("1KB"); got != 1024 {
		t.Fatalf("expected 1024, got %d", got)
	}
	if got := safety.ParseSize("2.5MB"); got != 2621440 {
		t.Fatalf("expected 2621440, got %d", got)
	}
	if got := safety.FormatSize(1024 * 1024); got != "1MB" {
		t.Fatalf("expected 1MB, got %s", got)
	}
}

func TestInspectNonEmptyFolder(t *testing.T) {
	dir := t.TempDir()
	childFile := filepath.Join(dir, "sample.log")
	if err := os.WriteFile(childFile, []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}
	insp := safety.InspectPath(dir, safety.TypeFolder, "zh")
	if !insp.Exists || !insp.IsDir || insp.IsEmpty {
		t.Fatalf("expected existing non-empty dir, got %+v", insp)
	}
	if insp.ChildrenCount != 1 || insp.FolderContents == nil || insp.FolderContents.Entries[0].Name != "sample.log" {
		t.Fatalf("unexpected folder contents: %+v", insp.FolderContents)
	}
}
