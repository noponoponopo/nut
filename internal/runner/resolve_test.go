package runner

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/noponoponopo/nut/internal/parser"
)

func TestDiscoverSpecFilesExplicitOverridesRootSpec(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("SPEC.md", "# Human Spec\n")
	mustWrite("docs/nut/entry.nut", "# Custom Entry\n```nut include\nrules.nut\n```\n")
	mustWrite("docs/nut/rules.nut", "```nut forbid no-bad in *.txt\nBAD\n```\n")

	files, err := DiscoverSpecFiles(dir, []string{"docs/nut/entry.nut"})
	if err != nil {
		t.Fatalf("DiscoverSpecFiles error: %v", err)
	}
	if !reflect.DeepEqual(files, []string{"docs/nut/entry.nut"}) {
		t.Fatalf("got %v, want [docs/nut/entry.nut]", files)
	}

	t.Chdir(dir)
	spec, err := parser.LoadSpecs(files)
	if err != nil {
		t.Fatalf("LoadSpecs error: %v", err)
	}
	wantLoaded := []string{"docs/nut/entry.nut", "docs/nut/rules.nut"}
	if !reflect.DeepEqual(spec.Files, wantLoaded) {
		t.Fatalf("loaded files = %v, want %v", spec.Files, wantLoaded)
	}
}

func TestDiscoverSpecFilesDirectoryEntrypointPriority(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(rel string) {
		t.Helper()
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("# spec\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("SPEC.md")
	mustWrite("sub1/SPEC.nut")
	mustWrite("sub1/SPEC.md")
	mustWrite("sub1/extra.md")
	mustWrite("sub2/SPEC.md")
	mustWrite("sub2/nut.md")
	mustWrite("sub3/nut.md")
	mustWrite("sub3/other.md")
	mustWrite("sub4/a.nut")
	mustWrite("sub4/b.md")

	cases := []struct {
		arg  string
		want []string
	}{
		{"sub1", []string{"sub1/SPEC.nut"}},
		{"sub2", []string{"sub2/SPEC.md"}},
		{"sub3", []string{"sub3/nut.md"}},
		{"sub4", []string{"sub4/a.nut", "sub4/b.md"}},
	}
	for _, tc := range cases {
		got, err := DiscoverSpecFiles(dir, []string{tc.arg})
		if err != nil {
			t.Fatalf("DiscoverSpecFiles(%q) error: %v", tc.arg, err)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("DiscoverSpecFiles(%q) = %v, want %v", tc.arg, got, tc.want)
		}
	}
}

func TestDiscoverSpecFilesEnvOverride(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "SPEC.md"), []byte("# root\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "custom"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "custom", "main.nut"), []byte("# custom\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("NUT_SPEC", "custom/main.nut")
	got, err := DiscoverSpecFiles(dir, nil)
	if err != nil {
		t.Fatalf("DiscoverSpecFiles with NUT_SPEC error: %v", err)
	}
	if !reflect.DeepEqual(got, []string{"custom/main.nut"}) {
		t.Fatalf("got %v, want [custom/main.nut]", got)
	}
}
