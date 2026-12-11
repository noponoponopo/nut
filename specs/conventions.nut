# コーディング規約・構造パターン・テスト規律 (Included from SPEC.md)

すべての設計意図・規則・仕様は `SPEC.md` / `specs/*.nut` とテストコードで一元管理し、Go ソースコードからコメントを排除する。あわせて全 Go ファイルの宣言順序・import 構成・制御フロー・テスト構成を機械的にパターン化し、どのファイルを開いても自然で読みやすい構造を保つ。

## 1. 対象ファイル集合と AST 規約エンジン (Define)

```nut define all-test-go
**/*_test.go
```

```nut define tools-go
tools/**/*.go
```

```nut define all-repo-go
union: all-go, all-test-go, tools-go
```

```nut engine gostyle-check
run: bin="$NUT_ROOT/.nut/bin/gostyle"; if [ ! -x "$bin" ] || [ "$NUT_ROOT/tools/gostyle/main.go" -nt "$bin" ]; then mkdir -p "$NUT_ROOT/.nut/bin" && (cd "$NUT_ROOT" && go build -o "$bin" ./tools/gostyle); fi; "$bin" -rule={{rule}} {{files}}
format: lines
guarantee: static
```

## 2. Go AST コーディングパターン規約 (Verify)

### コメント禁止

意図や仕様はソースコメントではなく `nut` 仕様書とテストで表現する。文字列リテラル内の `//` や `/*` は誤検出しないよう Go AST で検査する。

```nut verify no-code-comments in all-repo-go via gostyle-check
rule: no-code-comments
```

```nut example fail no-code-comments
--- file: sample.go ---
package p

// forbidden comment
func F() {}
```

```nut example pass no-code-comments
--- file: sample.go ---
package p

const s = "a//b"

func F() {}
```

### トップダウン宣言順序

すべての Go ファイルは「型 (`type`) → 定数 (`const`) → パッケージ変数 (`var`) → 公開 API / エントリポイント (`Exported` / `main`) → 非公開ヘルパー (`unexported`)」の自然なトップダウン順で並べる。

```nut verify canonical-decl-order in all-repo-go via gostyle-check
rule: canonical-decl-order
```

```nut example fail canonical-decl-order
--- file: sample.go ---
package p

func helper() {}

func Exported() {}
```

```nut example pass canonical-decl-order
--- file: sample.go ---
package p

type Config struct{}

const DefaultPort = 8080

var DefaultConfig = Config{}

func Exported() {}

func helper() {}
```

### Import グルーピング

`import` は単一ブロックにまとめ、dot import を禁止し、標準ライブラリ群（辞書順）→ 空行 → モジュール内部群（辞書順）の順に揃える。

```nut verify import-grouping in all-repo-go via gostyle-check
rule: import-grouping
```

```nut example fail import-grouping
--- file: sample.go ---
package p

import (
	"strings"
	"fmt"
)
```

```nut example pass import-grouping
--- file: sample.go ---
package p

import (
	"fmt"
	"strings"

	"github.com/noponoponopo/nut/internal/ir"
)
```

### 明示的 return と `init()` 禁止

名前付き戻り値に対する裸の `return` を禁止し、返却値を常に明示する。また暗黙の副作用を生む `func init()` を禁止し、明示的な初期化に統一する。

```nut verify no-naked-returns in all-repo-go via gostyle-check
rule: no-naked-returns
```

```nut example fail no-naked-returns
--- file: sample.go ---
package p

func Calc() (n int) {
	n = 1
	return
}
```

```nut example pass no-naked-returns
--- file: sample.go ---
package p

func Calc() (n int) {
	n = 1
	return n
}
```

```nut verify no-init-func in all-repo-go via gostyle-check
rule: no-init-func
```

```nut example fail no-init-func
--- file: sample.go ---
package p

func init() {}
```

```nut example pass no-init-func
--- file: sample.go ---
package p

func Setup() {}
```

## 3. テスト構造・衛生・フォーマット規律

すべての `internal/*` パッケージがテストを持ち、場当たり的な名前 (`fixes_test.go` / `features_test.go`) を排除して責務別に管理する。

```nut invariant test-suite-structure
exists f in all-test-go: f.dir == "internal/ir"
exists f in all-test-go: f.dir == "internal/glob"
exists f in all-test-go: f.dir == "internal/parser"
exists f in all-test-go: f.dir == "internal/engine"
exists f in all-test-go: f.dir == "internal/runner"
exists f in all-test-go: f.dir == "internal/cli"
exists f in all-test-go: f.dir == "internal/mcp"
forall f in all-test-go: f.name != "fixes_test.go" && f.name != "features_test.go"
```

```nut fs test-hygiene in all-test-go
forbid-binary: true
line-ending: lf
final-newline: true
no-bom: true
```

```nut check readable-test-file-size in all-test-go
max-lines: 650
max-size: 25KB
```

```nut verify gofmt-tests in all-test-go via gofmt-check
fix: gofmt -w {{files}}
```

## 4. `.nut/` 状態ディレクトリ肥大化防止

`.nut/runs`・`.nut/cache`・`.nut/history.jsonl` が無制限に肥大化しないよう、`internal/runner/cache.go` に上限値と自動ローテーション関数を必須化する。

```nut require nut-state-retention
file: internal/runner/cache.go
contains: MaxRunRecords
contains: MaxCacheEntries
contains: MaxHistoryLines
contains: pruneRunRecords
contains: pruneCacheEntries
contains: trimHistoryFile
```

```nut example fail nut-state-retention
package runner

func SaveRunRecord() {}
```

```nut example pass nut-state-retention
package runner

const (
	MaxRunRecords   = 30
	MaxCacheEntries = 200
	MaxHistoryLines = 200
)

func pruneRunRecords() {}
func pruneCacheEntries() {}
func trimHistoryFile() {}
```

