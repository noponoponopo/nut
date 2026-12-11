package parser

import (
	"strings"
	"testing"
)

func BenchmarkParseMarkdown(b *testing.B) {
	section := `## Module Boundary

Domain code must remain independent of infrastructure and external LLM APIs.

` + "```nut define mod-src\nsrc/**/*.{ts,tsx,go,py}\n!**/*.test.*\n```\n\n" +
		"```nut rule mod-boundary in mod-src\nforbid import: ../infra/**, database/sql\n```\n\n" +
		"```nut example fail mod-boundary\nimport \"database/sql\"\n```\n\n" +
		"```nut example pass mod-boundary\nimport \"strings\"\n```\n\n" +
		"```nut bench mod-speed\nrun: echo 12.3\nparse: /([\\d.]+)/\nunit: ms\n```\n\n"

	doc := "# Large Specification\n\n" + strings.Repeat(section, 4)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		spec := ParseMarkdown("SPEC.nut", doc)
		if len(spec.Blocks) != 20 {
			b.Fatalf("expected 20 blocks, got %d", len(spec.Blocks))
		}
	}
}

func BenchmarkParseMatrixExpansion(b *testing.B) {
	doc := "# Matrix Spec\n\n" +
		"```nut forbid no-secret-{{svc}}-{{env}} in services/{{svc}}/**/*.go\n" +
		"matrix: svc=auth,billing,search,catalog\n" +
		"matrix: env=dev,staging,prod\n" +
		"SECRET_{{svc}}_{{env}}\n" +
		"```\n"

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		spec := ParseMarkdown("MATRIX.nut", doc)
		if len(spec.Blocks) != 12 {
			b.Fatalf("expected 12 expanded blocks, got %d", len(spec.Blocks))
		}
	}
}
