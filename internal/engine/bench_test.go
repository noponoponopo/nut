package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/noponoponopo/nut/internal/ir"
)

func BenchmarkImportExtract(b *testing.B) {
	sample := strings.Repeat(`package domain

import (
	"fmt"
	"strings"
	"nut/internal/ir"
)

import React from "react";
import { db } from "../infra/db";
from sqlalchemy import create_engine
use std::collections::HashMap;
FROM node:22-alpine
`, 5)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		imps := ExtractImports(sample)
		if len(imps) == 0 {
			b.Fatal("expected imports")
		}
	}
}

func BenchmarkPatternScan(b *testing.B) {
	block := ir.RawBlock{
		Category: ir.CategoryVerify,
		Keyword:  "forbid",
		Name:     "bench-pattern",
		Lines:    []string{"console.log(", "api.openai.com", "TODO_REMOVE"},
	}
	sample := strings.Repeat("func handle(x int) int {\n\treturn x * 2\n}\n", 100)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		findings, err := TestPatternSnippet(block, "", sample)
		if err != nil || len(findings) != 0 {
			b.Fatalf("unexpected result: findings=%d err=%v", len(findings), err)
		}
	}
}

func BenchmarkStructuredJSON(b *testing.B) {
	block := ir.RawBlock{
		Category: ir.CategoryVerify,
		Keyword:  "check",
		Name:     "bench-json",
		Fields: map[string][]string{
			"json": {
				"compilerOptions.strict == true",
				"compilerOptions.target == ES2022",
				"compilerOptions.allowJs == absent",
			},
			"max-lines": {"200"},
		},
	}
	sample := `{
  "compilerOptions": {
    "strict": true,
    "target": "ES2022",
    "module": "ESNext",
    "moduleResolution": "bundler"
  },
  "include": ["src/**/*.ts"]
}`

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		findings, err := TestStructuredSnippet(block, sample)
		if err != nil || len(findings) != 0 {
			b.Fatalf("unexpected result: findings=%d err=%v", len(findings), err)
		}
	}
}

func BenchmarkStripJSONC(b *testing.B) {
	sample := strings.Repeat("{\n  // line comment\n  \"key\": \"val\", /* block */\n  \"list\": [1, 2, 3,],\n}\n", 8)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out := StripJSONC(sample)
		if len(out) == 0 {
			b.Fatal("expected non-empty output")
		}
	}
}

func BenchmarkParseYAML(b *testing.B) {
	sample := strings.Repeat(`service:
  name: api-gateway
  replicas: 3
  tls: true
  ports: [8080, 8443]
  env:
    LOG_LEVEL: info
    TIMEOUT_MS: 1500
`, 6)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		val, err := ParseSimpleYAML(sample)
		if err != nil || val == nil {
			b.Fatalf("ParseSimpleYAML failed: %v", err)
		}
	}
}

func BenchmarkDepGraphCycles(b *testing.B) {
	dir := b.TempDir()
	var files []string
	for i := 0; i < 20; i++ {
		rel := fmt.Sprintf("pkg/m%02d.ts", i)
		files = append(files, rel)
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			b.Fatal(err)
		}
		var body strings.Builder
		if i > 0 {
			fmt.Fprintf(&body, "import { v } from \"./m%02d\";\n", i-1)
		}
		if i > 2 {
			fmt.Fprintf(&body, "import { w } from \"./m%02d\";\n", i-3)
		}
		body.WriteString("export const v = 1;\n")
		if err := os.WriteFile(full, []byte(body.String()), 0o644); err != nil {
			b.Fatal(err)
		}
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		g := BuildDepGraph(dir, files, nil)
		findings := DetectCycles(g)
		if len(findings) != 0 {
			b.Fatalf("expected 0 cycles, got %d", len(findings))
		}
	}
}

func BenchmarkLogicEval(b *testing.B) {
	expr := `forall f in core: !f.in_cycle && f.lines <= 650 => f.name != ""`

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		parsed, err := ParseLogicExpr(expr)
		if err != nil || parsed == nil {
			b.Fatalf("ParseLogicExpr failed: %v", err)
		}
	}
}

func BenchmarkDocsLinks(b *testing.B) {
	dir := b.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "guide.md"), []byte("# Guide\n\n## Setup\n\nReady.\n"), 0o644); err != nil {
		b.Fatal(err)
	}
	readme := "# Project\n\n## Overview\n\nSee [Guide](guide.md#setup) and [Overview](#overview).\n"
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(readme), 0o644); err != nil {
		b.Fatal(err)
	}
	block := ir.RawBlock{
		Category: ir.CategoryVerify,
		Keyword:  "docs",
		Name:     "bench-docs",
		Flags:    []string{"check-links"},
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res := RunDocsCheck(dir, block, []string{"README.md", "guide.md"}, ir.GuaranteeStatic)
		if res.Status != ir.StatusPass {
			b.Fatalf("unexpected status: %s (%s)", res.Status, res.Summary)
		}
	}
}

func BenchmarkEnforceDiff(b *testing.B) {
	dir := b.TempDir()
	content := strings.Repeat("KEY=value\n", 40)
	if err := os.WriteFile(filepath.Join(dir, "config.env"), []byte(content), 0o644); err != nil {
		b.Fatal(err)
	}
	block := ir.RawBlock{
		Category:   ir.CategoryEnforce,
		Keyword:    "enforce",
		Name:       "bench-enforce",
		OutputPath: "config.env",
		Body:       content,
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res := RunEnforceBlock(dir, block, "verify")
		if res.Status != ir.StatusPass {
			b.Fatalf("unexpected status: %s", res.Status)
		}
	}
}
