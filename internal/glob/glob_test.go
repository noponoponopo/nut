package glob

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMatchBraceAndCharClass(t *testing.T) {
	cases := []struct {
		pat, path string
		want      bool
	}{
		{"**/*.{ts,tsx}", "src/app.tsx", true},
		{"**/*.{ts,tsx}", "src/app.go", false},
		{"src/{a,{b,c}}/*.go", "src/c/main.go", true},
		{"file_[0-9].txt", "file_5.txt", true},
		{"file_[!0-9].txt", "file_a.txt", true},
		{"file_[!0-9].txt", "file_5.txt", false},
	}
	for _, tc := range cases {
		if got := Match(tc.pat, tc.path); got != tc.want {
			t.Errorf("Match(%q, %q) = %v, want %v", tc.pat, tc.path, got, tc.want)
		}
	}
}

func TestMatchDoubleStarAndSingleChar(t *testing.T) {
	cases := []struct {
		pat, path string
		want      bool
	}{
		{"**/*.go", "main.go", true},
		{"**/*.go", "a/b/c.go", true},
		{"a/**/z.go", "a/z.go", true},
		{"a/**/z.go", "a/b/c/z.go", true},
		{"file_?.go", "file_1.go", true},
		{"file_?.go", "file_12.go", false},
	}
	for _, tc := range cases {
		if got := Match(tc.pat, tc.path); got != tc.want {
			t.Errorf("Match(%q, %q) = %v, want %v", tc.pat, tc.path, got, tc.want)
		}
	}
}

func TestNutIgnoreAndNoDefaultIgnore(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, ".nutignore"), []byte("generated/\n*.tmp\n"), 0o644)
	_ = os.MkdirAll(filepath.Join(dir, "generated"), 0o755)
	_ = os.MkdirAll(filepath.Join(dir, "vendor"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "keep.go"), []byte("package a\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "skip_test.go"), []byte("package a\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "skip.tmp"), []byte("x\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "generated", "gen.go"), []byte("package g\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "vendor", "v.go"), []byte("package v\n"), 0o644)

	files, err := ScanFiles(dir, []string{"**/*.go", "*.tmp"}, []string{"**/*_test.go"})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0] != "keep.go" {
		t.Fatalf("expected only keep.go, got %v", files)
	}
	all, err := ScanFilesWithOptions(dir, []string{"**/*.go"}, []string{"**/*_test.go"}, ScanOptions{NoDefaultIgnore: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 {
		t.Fatalf("expected keep.go and vendor/v.go with NoDefaultIgnore, got %v", all)
	}
}
