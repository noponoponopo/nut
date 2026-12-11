package glob

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkGlobMatch(b *testing.B) {
	re, err := Compile("apps/*/src/**/*.{ts,tsx,js,jsx}")
	if err != nil {
		b.Fatal(err)
	}
	paths := []string{
		"apps/web/src/components/ui/Button.tsx",
		"apps/web/src/domain/user.ts",
		"apps/api/src/handlers/auth.go",
		"apps/web/src/utils/format.js",
		"packages/shared/README.md",
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, p := range paths {
			_ = re.MatchString(p)
		}
	}
}

func BenchmarkGlobCompile(b *testing.B) {
	patterns := []string{
		"apps/*/src/**/*.{ts,tsx,js,jsx}",
		"internal/**/*.go",
		"!**/testdata/**",
		"services/{auth,billing}/**/*.{go,yaml,json}",
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, p := range patterns {
			if _, err := Compile(p); err != nil {
				b.Fatal(err)
			}
		}
	}
}

func BenchmarkScanFiles(b *testing.B) {
	dir := b.TempDir()
	for _, pkg := range []string{"domain", "infra", "cli", "parser", "engine"} {
		sub := filepath.Join(dir, "internal", pkg)
		if err := os.MkdirAll(sub, 0o755); err != nil {
			b.Fatal(err)
		}
		for j := 0; j < 8; j++ {
			name := fmt.Sprintf("file_%d.go", j)
			if err := os.WriteFile(filepath.Join(sub, name), []byte("package x\n"), 0o644); err != nil {
				b.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(sub, "file_test.go"), []byte("package x\n"), 0o644); err != nil {
			b.Fatal(err)
		}
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		files, err := ScanFiles(dir, []string{"internal/**/*.go"}, []string{"**/*_test.go"})
		if err != nil || len(files) != 40 {
			b.Fatalf("got %d files (err=%v), want 40", len(files), err)
		}
	}
}
