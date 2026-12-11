# パフォーマンス計測・予算・目的関数 (Included from SPEC.md)

`nut` の全コアコンポーネント（パーサ / Matrix展開 / glob・走査 / import・pattern・JSON・YAML・依存グラフ・論理式・ドキュメントリンク・enforce差分 / 検証ランナー・Ratchet・レポート出力）のマイクロベンチマークと、CLI 起動・validate・ゲート実行・テスト・最大RSSメモリ・バイナリサイズ（生 & gzip圧縮）・コードベース規模のマクロ計測を一元管理します。

---

## 1. コンポーネント別マイクロベンチマーク (ns/op)

```nut measure bench-parse-ns
run: go test -run=^$ -bench=^BenchmarkParseMarkdown$ -benchtime=150ms ./internal/parser
parse: /(\d+(?:\.\d+)?)\s+ns\/op/
warmup: 0
runs: 1
timeout: 30s
unit: ns
```

```nut measure bench-matrix-ns
run: go test -run=^$ -bench=^BenchmarkParseMatrixExpansion$ -benchtime=150ms ./internal/parser
parse: /(\d+(?:\.\d+)?)\s+ns\/op/
warmup: 0
runs: 1
timeout: 30s
unit: ns
```

```nut measure bench-glob-ns
run: go test -run=^$ -bench=^BenchmarkGlobMatch$ -benchtime=150ms ./internal/glob
parse: /(\d+(?:\.\d+)?)\s+ns\/op/
warmup: 0
runs: 1
timeout: 30s
unit: ns
```

```nut measure bench-glob-scan-ns
run: go test -run=^$ -bench=^BenchmarkScanFiles$ -benchtime=150ms ./internal/glob
parse: /(\d+(?:\.\d+)?)\s+ns\/op/
warmup: 0
runs: 1
timeout: 30s
unit: ns
```

```nut measure bench-imports-ns
run: go test -run=^$ -bench=^BenchmarkImportExtract$ -benchtime=150ms ./internal/engine
parse: /(\d+(?:\.\d+)?)\s+ns\/op/
warmup: 0
runs: 1
timeout: 30s
unit: ns
```

```nut measure bench-pattern-ns
run: go test -run=^$ -bench=^BenchmarkPatternScan$ -benchtime=150ms ./internal/engine
parse: /(\d+(?:\.\d+)?)\s+ns\/op/
warmup: 0
runs: 1
timeout: 30s
unit: ns
```

```nut measure bench-structured-ns
run: go test -run=^$ -bench=^BenchmarkStructuredJSON$ -benchtime=150ms ./internal/engine
parse: /(\d+(?:\.\d+)?)\s+ns\/op/
warmup: 0
runs: 1
timeout: 30s
unit: ns
```

```nut measure bench-yaml-ns
run: go test -run=^$ -bench=^BenchmarkParseYAML$ -benchtime=150ms ./internal/engine
parse: /(\d+(?:\.\d+)?)\s+ns\/op/
warmup: 0
runs: 1
timeout: 30s
unit: ns
```

```nut measure bench-depgraph-ns
run: go test -run=^$ -bench=^BenchmarkDepGraphCycles$ -benchtime=150ms ./internal/engine
parse: /(\d+(?:\.\d+)?)\s+ns\/op/
warmup: 0
runs: 1
timeout: 30s
unit: ns
```

```nut measure bench-logic-ns
run: go test -run=^$ -bench=^BenchmarkLogicEval$ -benchtime=150ms ./internal/engine
parse: /(\d+(?:\.\d+)?)\s+ns\/op/
warmup: 0
runs: 1
timeout: 30s
unit: ns
```

```nut measure bench-docs-links-ns
run: go test -run=^$ -bench=^BenchmarkDocsLinks$ -benchtime=150ms ./internal/engine
parse: /(\d+(?:\.\d+)?)\s+ns\/op/
warmup: 0
runs: 1
timeout: 30s
unit: ns
```

```nut measure bench-enforce-ns
run: go test -run=^$ -bench=^BenchmarkEnforceDiff$ -benchtime=150ms ./internal/engine
parse: /(\d+(?:\.\d+)?)\s+ns\/op/
warmup: 0
runs: 1
timeout: 30s
unit: ns
```

```nut measure bench-verify-ns
run: go test -run=^$ -bench=^BenchmarkRunVerifications$ -benchtime=150ms ./internal/runner
parse: /(\d+(?:\.\d+)?)\s+ns\/op/
warmup: 0
runs: 1
timeout: 30s
unit: ns
```

```nut measure bench-ratchet-ns
run: go test -run=^$ -bench=^BenchmarkRatchetCheck$ -benchtime=150ms ./internal/runner
parse: /(\d+(?:\.\d+)?)\s+ns\/op/
warmup: 0
runs: 1
timeout: 30s
unit: ns
```

```nut measure bench-export-ns
run: go test -run=^$ -bench=^BenchmarkExportReports$ -benchtime=150ms ./internal/cli
parse: /(\d+(?:\.\d+)?)\s+ns\/op/
warmup: 0
runs: 1
timeout: 30s
unit: ns
```

---

## 2. マクロ性能・資源・フットプリント計測

```nut bench cli-startup
run: ./nut list
warmup: 2
runs: 5
timeout: 15s
unit: ms
```

```nut bench validate-latency
run: ./nut validate
warmup: 1
runs: 3
timeout: 15s
unit: ms
```

```nut bench quick-gate-latency
run: ./nut gate quick --no-record
warmup: 1
runs: 3
timeout: 30s
unit: ms
```

```nut bench test-latency
run: go test ./...
warmup: 1
runs: 3
timeout: 60s
unit: ms
```

```nut measure cli-max-rss
max-rss: ./nut list
unit: MB
```

```nut measure binary-size
size: nut
unit: MB
```

```nut measure binary-gzip-size
gzip-size: nut
unit: MB
```

```nut measure source-size
size: all-go
unit: KB
```

```nut measure source-lines
lines: all-go
```

```nut measure source-files
count: all-go
```

---

## 3. 予算 (Budget) と多目的最適化目標 (Objective)

```nut budget nut-budgets
bench-parse-ns <= 200000ns
bench-matrix-ns <= 60000ns
bench-glob-ns <= 20000ns
bench-glob-scan-ns <= 1000000ns
bench-imports-ns <= 250000ns
bench-pattern-ns <= 150000ns
bench-structured-ns <= 50000ns
bench-yaml-ns <= 50000ns
bench-depgraph-ns <= 2000000ns
bench-logic-ns <= 25000ns
bench-docs-links-ns <= 300000ns
bench-enforce-ns <= 100000ns
bench-verify-ns <= 2500000ns
bench-ratchet-ns <= 150000ns
bench-export-ns <= 100000ns
cli-startup <= 100ms
validate-latency <= 100ms
quick-gate-latency <= 500ms
test-latency <= 10s
cli-max-rss <= 128MB
binary-size <= 15MB
binary-gzip-size <= 6MB
source-size <= 450KB
source-lines <= 18000
```

```nut objective nut-objectives
minimize bench-parse-ns
minimize bench-matrix-ns
minimize bench-glob-ns
minimize bench-glob-scan-ns
minimize bench-imports-ns
minimize bench-pattern-ns
minimize bench-structured-ns
minimize bench-yaml-ns
minimize bench-depgraph-ns
minimize bench-logic-ns
minimize bench-docs-links-ns
minimize bench-enforce-ns
minimize bench-verify-ns
minimize bench-ratchet-ns
minimize bench-export-ns
minimize cli-startup
minimize validate-latency
minimize quick-gate-latency
minimize binary-size
minimize binary-gzip-size
minimize source-size
```
