# nut 仕様書

**Markdown で仕様書を書くノリで、プロジェクト固有の「構造的強制・機械的検査・ベンチマーク・後退防止・自動化」を一元的に構築・実行する処理系。**

<!-- nut:status -->
> **nut status**: `PASS` | updated: `2026-12-11T23:47:27Z` | duration: `10343.3ms`

<!-- nut:checks -->
| Check | Status | Guarantee | Engine | Summary |
| --- | --- | --- | --- | --- |
| `no-code-comments` | **PASS** | `static` | `custom:gostyle-check` | Command succeeded (46ms) |
| `canonical-decl-order` | **PASS** | `static` | `custom:gostyle-check` | Command succeeded (46ms) |
| `import-grouping` | **PASS** | `static` | `custom:gostyle-check` | Command succeeded (45ms) |
| `no-naked-returns` | **PASS** | `static` | `custom:gostyle-check` | Command succeeded (41ms) |
| `no-init-func` | **PASS** | `static` | `custom:gostyle-check` | Command succeeded (45ms) |
| `test-suite-structure` | **PASS** | `static` | `builtin:logic` | Verified 8 logic formula(s) across 29 file(s) |
| `test-hygiene` | **PASS** | `contract` | `builtin:fs` | Checked filesystem hygiene across 29 file(s), 0 violations |
| `readable-test-file-size` | **PASS** | `contract` | `builtin:structured` | Checked 29 file(s), 0 structural violations |
| `gofmt-tests` | **PASS** | `static` | `custom:gofmt-check` | Command succeeded (24ms) |
| `nut-state-retention` | **PASS** | `static` | `builtin:pattern` | Checked 1 file(s), 0 violations |
| `version-info` | **PASS** | `type` | `builtin:tangle` | Enforced file in sync: internal/ir/version.go |
| `parser-literate-spec` | **PASS** | `test` | `builtin:shell` | Command succeeded (148ms) |
| `zero-external-deps` | **PASS** | `static` | `builtin:pattern` | Checked 1 file(s), 0 violations |
| `no-llm-api` | **PASS** | `static` | `builtin:pattern` | Checked 48 file(s), 0 violations |
| `fail-closed-ir` | **PASS** | `static` | `builtin:pattern` | Checked 1 file(s), 0 violations |
| `core-no-exec` | **PASS** | `static` | `builtin:imports` | Verified imports across 6 file(s), 0 violations |
| `engine-no-upward-deps` | **PASS** | `static` | `builtin:imports` | Verified imports across 20 file(s), 0 violations |
| `source-hygiene` | **PASS** | `contract` | `builtin:fs` | Checked filesystem hygiene across 48 file(s), 0 violations |
| `spec-links` | **PASS** | `contract` | `builtin:docs` | Verified docs/contracts across 1 file(s), 0 issues |
| `readable-file-size` | **PASS** | `contract` | `builtin:structured` | Checked 48 file(s), 0 structural violations |
| `arch-logic-invariants` | **PASS** | `static` | `builtin:logic` | Verified 3 logic formula(s) across 48 file(s) |
| `gofmt-clean` | **PASS** | `static` | `custom:gofmt-check` | Command succeeded (52ms) |
| `go-vet` | **PASS** | `type` | `builtin:shell` | Command succeeded (225ms) |
| `go-unit-tests` | **PASS** | `test` | `builtin:shell` | Command succeeded (1317ms) |
| `mcp-protocol-smoke` | **PASS** | `contract` | `builtin:shell` | Command succeeded (14ms) |

- **Self-Tests**: 20 / 20 passed
<!-- /nut:checks -->

<!-- nut:metrics -->
| Metric | Value | Median / P95 | Status |
| --- | --- | --- | --- |
| `bench-parse-ns` | **9840.00 ns** | - | `PASS` |
| `bench-matrix-ns` | **3648.00 ns** | - | `PASS` |
| `bench-glob-ns` | **1599.00 ns** | - | `PASS` |
| `bench-glob-scan-ns` | **179705.00 ns** | - | `PASS` |
| `bench-imports-ns` | **17956.00 ns** | - | `PASS` |
| `bench-pattern-ns` | **1917.00 ns** | - | `PASS` |
| `bench-structured-ns` | **1673.00 ns** | - | `PASS` |
| `bench-yaml-ns` | **4024.00 ns** | - | `PASS` |
| `bench-depgraph-ns` | **442611.00 ns** | - | `PASS` |
| `bench-logic-ns` | **478.80 ns** | - | `PASS` |
| `bench-docs-links-ns` | **31009.00 ns** | - | `PASS` |
| `bench-enforce-ns` | **13621.00 ns** | - | `PASS` |
| `bench-verify-ns` | **323358.00 ns** | - | `PASS` |
| `bench-ratchet-ns` | **19534.00 ns** | - | `PASS` |
| `bench-export-ns` | **10816.00 ns** | - | `PASS` |
| `cli-startup` | **6.12 ms** | 6.12 / 6.48 ms (CV 0.04) | `PASS` |
| `validate-latency` | **6.29 ms** | 6.29 / 6.50 ms (CV 0.05) | `PASS` |
| `quick-gate-latency` | **83.37 ms** | 83.37 / 83.96 ms (CV 0.02) | `PASS` |
| `test-latency` | **182.06 ms** | 182.06 / 184.23 ms (CV 0.05) | `PASS` |
| `cli-max-rss` | **6.17 MB** | - | `PASS` |
| `binary-size` | **5.62 MB** | - | `PASS` |
| `binary-gzip-size` | **3.19 MB** | - | `PASS` |
| `source-size` | **432.46 KB** | - | `PASS` |
| `source-lines` | **16403.00 lines** | - | `PASS` |
| `source-files` | **48.00 files** | - | `PASS` |

- **Evaluate `nut-budgets`** (`PASS`): Evaluated 24 constraint(s): PASS
- **Evaluate `nut-objectives`** (`PASS`): Objectives (21): pareto-tradeoff (+17 / -4 vs baseline)
<!-- /nut:metrics -->
<!-- /nut:status -->

```nut include
specs/perf.nut
specs/conventions.nut
specs/analysis.nut
```

## 1. プロダクト定義と設計思想

`nut` は、**文芸プログラミング（Literate Programming）** の思想をソフトウェアの品質保証・評価基盤へ応用した **Literate Engineering Specification 処理系** です。人間がプロジェクトの設計思想と満たすべき性質を文書（`.nut` / `.md`）として記述し、処理系がそれを強制機構・検査・ベンチマーク・自動化へ展開（**Tangle**）し、結果と証跡を文書へ還元（**Weave**）します。

### 設計原則

| 原則 | 内容 |
| --- | --- |
| **Readability First** | `.nut` ファイルの見やすさを最優先する。Markdown を書く感覚で自然に書けば動くこと |
| **Narrative First** | ツールの実行順ではなく、人間が理解しやすい順序で設計意図と実行ブロックを並べる |
| **Executable Spec** | 仕様書（`SPEC.nut`/`SPEC.md` と `include` したサブ文書）に全てを書く |
| **Deterministic** | 内部で LLM を使わず、仕様の意味を推論しない。機械的・統計的かつ再現可能な判定に徹する |
| **Composable** | 名前付き断片の継承・集合演算（`union` / `intersect` / `subtract`）・テンプレート展開（`matrix`）で合成する |
| **Engine Agnostic** | 共通 IR と構造化プラグイン契約を介して既存の静的解析・テスト・形式検証・計測器を駆動する |
| **Self-Testing** | 仕様書内の正常例・異常例（単一ファイル／複数ファイル）で検査器自身を検証する |
| **Traceable** | すべての違反・生成物・計測結果から根拠となる仕様ブロック・ソース位置・来歴（Provenance）に遡れる |
| **Explicit & Fail-Closed** | 検査不能・未検査・保証の強さを隠さない。`PASS`（および明示的 `WARN` / `SKIPPED`）以外は合格として扱わない |

## 2. 文芸的ドキュメント構造と記法

### 6 つの機能領域とブロック体系

| 領域 | 問い | 主なブロック | 役割 |
| --- | --- | --- | --- |
| **Define** | 何を対象とするか | `define`, `extend`, `dataset`, `env`, `engine` | ファイル集合（継承・集合演算）、データセット、実行環境、構造化カスタムエンジン |
| **Enforce** | 何を構造的に強制するか | `enforce`, `generate`, `schema` | 単一/複数ファイル・部分マーカー同期による「違反できない構造」の生成（Tangle）と diff 付きドリフト検知 |
| **Verify** | 何が正しいか | `rule`, `check`, `forbid`, `require`, `test`, `lint`, `fs`, `docs` | 依存グラフ（循環/推移/内部import）・複数行パターン・AST（YAMLルール/必須モード）・JSONC/YAML/TOML/INI/CSV/Schema・ファイル構造・リンク切れ・互換性 |
| **Measure** | 現在どの程度の品質か | `measure`, `bench`, `probe` | 複数指標一括抽出、統計量（Mean/Median/P95/StdDev/CV/CI95）、gzip圧縮サイズ、最大RSSメモリ、行数・ファイル数 |
| **Evaluate** | 何を改善・合格とみなすか | `budget`, `regression`, `objective` | 単位自動換算付き絶対上限、ベースライン/過去Run/Git比較、多目的最適化（厳格パレート・重み付き・辞書式・フロンティア） |
| **Operate** | どう実行・運用するか | `gate`, `workflow`, `tool`, `exception`, `policy` | 品質ゲート、DAGワークフロー、CLI/MCP公開ツール、期限付き例外、自動修正（`fix`）、Ratchet後退防止 |

### 集合演算・テンプレート展開・メタ検査

- **集合演算**: `define` ブロックで `extends`（継承）に加え、`union:`（和集合）、`intersect:`（積集合）、`subtract:`（差集合）を指定して対象ファイル集合を合成できる。
- **マトリクス展開**: 任意の検証ブロックに `matrix: key=v1,v2,...` を指定すると、`{{key}}` を展開した複数ブロックを自動生成できる（モノレポの各パッケージ適用など）。
- **メタ検査（`nut validate` / `nut audit`）**:
  - ブロック ID の重複、未定義断片・未定義エンジン・存在しない `gate` 要求ブロックへの参照をエラーとして検出する。
  - 未使用の `define` / `engine`、`example` を持たないルール、機械的検証ブロックを持たない規範的見出し（`UNVERIFIED`）を一覧化する。

## 3. 決定論・保証モデル・Fail-Closed・段階的導入

### 判定状態（Fail-Closed）

| 状態 | 意味 | 終了コード |
| --- | --- | --- |
| `PASS` | 条件を満たした | 0 |
| `WARN` | `severity: warn` / `advisory` ルールで違反を検出（合否を落とさない） | 0 |
| `SKIPPED` | `when:` 条件不一致、`--changed` 対象外、前提失敗、または有効な `exception` により省略 | 0 |
| `FAIL` | 制約違反・予算超過・期限切れ例外・有意な劣化・Ratchet 違反 | 1 |
| `ERROR` | 検査器の実行失敗・構文エラー・タイムアウト・設定不備 | 2 |
| `UNSUPPORTED` | 必要な解析能力・エンジンが未対応 | 2 |
| `INCONCLUSIVE` | 対象 0 件・測定ばらつき（CV）過大等で判定不能 | 2 |
| `INCOMPARABLE` | 環境フィンガープリント不一致等によりベースラインと比較不能 | 2 |

### 段階的導入・例外・差分スコープ

- **違反ベースライン**: `nut check --save-violation-baseline` で既存違反のフィンガープリントを `.nut/violations-baseline.json` に凍結し、以降の実行では新規違反のみを `FAIL` とする。
- **期限付き例外（`nut exception`）とインライン抑制**:
  - `nut exception <name>` に `rule:`, `file:`, `reason:`, `expires: YYYY-MM-DD` を指定して一時免除する。**有効期限切れの例外は自動的に `FAIL` となる**。
  - ソースコード内の `// nut-ignore <rule> (expires: YYYY-MM-DD) <reason>` コメントも同様に処理し、期限切れは `FAIL` とする。
- **差分・影響範囲スコープ**:
  - `--changed` は未コミット差分、`--changed-base <git-ref>` は `<git-ref>...HEAD` のブランチ/PR差分を対象とする。
  - `--affected` を併用すると、import 依存グラフを逆方向に辿り、変更ファイルの影響を受けるファイルも自動で検査対象に含める。
  - 差分スコープで対象 0 件となったチェックは `INCONCLUSIVE` ではなく `SKIPPED` として扱う。
- **条件付き実行（`when:`）**: `os=darwin|linux|windows`、`arch=arm64|amd64`、`env=CI`、`exists=<bin>` による条件分岐をサポートし、不一致時は `SKIPPED` とする。

### 保証レベル（Guarantee Level）

`formal` (80) > `type` (70) > `static` (60) > `contract` (55) > `property` (45) > `test` (35) > `e2e` (30) > `runtime` (20) > `custom` (10)

- `gate` ブロックの `min-guarantee: <level>` または CLI の `--min-guarantee <level>` を指定すると、指定レベル未満の保証しか持たないチェックは `PASS` でも自動的に `FAIL` として強制拒否される。

## 4. 静的解析・構造化検査・Tangle の詳細仕様

### 依存関係・パターン・AST・構造化ファイル・FS・ドキュメント

- **多言語 Import / 依存グラフ（`builtin:imports`）**:
  - ブロックコメント・行コメント・生文字列を除去した上で、複数行 `import`・動的 `import()` を含む多言語の依存を抽出する。
  - `tsconfig.json` の `paths` エイリアスや相対パスを正規化し、`no-cycles: true`（循環依存禁止）、`forbid-transitive-import:`（推移的依存禁止）、`entrypoint:`（公開エントリポイント以外への内部直 import 禁止）を検査できる。
  - 非相対 import は `root:`（カンマ区切り）配下、続いて import 元ファイルの祖先ディレクトリを順に探索する。Rust の `crate::` は祖先探索の代わりにクレートルートから解決する。`index` / `mod` / `__init__` はディレクトリ import として扱う。
  - `nut import-syntax <name>` ブロックで追加の抽出規則を定義できる。本文行・`match:` / `regex:` / `pattern:` は第 1 キャプチャを specifier とする正規表現（`/re/flags` 形式可）、`run:` は `{{file}}` / `{{rel}}` を引用済みのパス引数に置換して実行し、stdout の各行を specifier とする。検査ブロックは `import-syntax:` で参照先を選び、未指定時は定義済みの全 import-syntax を適用する。検査ブロック自身の `match:` / `regex:` も追加規則になる。
- **パターン検査（`builtin:pattern`）**: `multiline: true` による複数行パターン禁止、`ignore-comments: true` / `ignore-strings: true` による誤検出回避をサポートする。コメント記法は拡張子から決まり、`comment-syntax:`（例: `--, /* */`、`none`）で上書きできる。
- **AST 検査（`adapter:ast-grep`）**: 単一 `pattern:` に加え、`rule-file:` / `config:` による YAML ルール実行と、`mode: require`（1件以上のマッチを必須化）をサポートする。
- **多形式構造化検査（`builtin:structured`）**: JSON / **JSONC**（コメント・末尾カンマ許容）/ **YAML** / **TOML** / **INI / `.env`** / **CSV** に対応。配列ワイルドカード（`items.*.id`）、長さ比較（`items.# >= 1`）、包含チェック（`tags contains x`）、簡易 JSON Schema（`schema:`）検証をサポートする。
- **ファイル・ディレクトリ構造検査（`builtin:fs`）**: 命名規則（`naming: kebab-case|snake_case|camelCase|PascalCase|/regex/`）、ペアリング必須（`pair: *.go -> *_test.go`）、バイナリ禁止（`forbid-binary: true`）、改行コード（`line-ending: lf|crlf`）、末尾改行（`final-newline: true`）、BOM 禁止（`no-bom: true`）、パーミッション（`mode: 0644`）を検査できる。
- **ドキュメント・互換性検査（`builtin:docs`）**: Markdown 相対リンク・アンカー切れ検証（`check-links: true`）、JSON/OpenAPI エクスポート項目の削除検知（`breaking-change:`）をサポートする。
- **一階述語論理・型付き契約検証（`builtin:logic`）**: `nut invariant` / `nut contract` / `nut proof`（`run:` 無し時）または任意ブロックの `assert:` / `requires:` / `ensures:` / `invariant:` で記述する。名前付き述語（`pred`）、複数変数の全称・存在量化（`forall` / `exists`、`where`、クロスファイル関係制約）、集計（`count`/`sum`/`max`/`min`）、および型注釈・型推論付きの契約検証（`var`/`let`/`requires`/`ensures` → `z3`/`cvc5` による `formal` 証明）をサポートし、失敗時は束縛変数と含意トレース（前提 TRUE / 帰結 FALSE）の構造化反例を返す。

### 構造的強制（Enforce / Tangle）

- 単一ファイル丸ごと同期に加え、`marker: <name>` によるファイル内部分同期（`nut:begin <name>` 〜 `nut:end <name>`）、同一ファイルへの `append: true` 合成、`mode: dir` による複数ファイル生成ディレクトリのドリフト検知、`chmod:` による実行権限付与をサポートする。
- ドリフト検出時には行単位の差分（unified diff 形式）を証跡に含める。

## 5. 実行制御・DAG・キャッシュ・再現性・隔離

- **DAG スケジューラ**: `depends-on:` / `after:` でブロック間の依存グラフを構築してトポロジカル順に実行する（循環依存はエラー、前提失敗時は後続を `SKIPPED`）。`--jobs N` で最大並列数を制限し、`serial: true` または `lock: <group>` で排他実行できる。
- **ライフサイクル管理**: `setup:` / `teardown:` による前後処理と、`service:` + `healthcheck:` によるバックグラウンドサーバー起動・ヘルスチェック待機・終了時クリーンアップをサポートする。
- **Content-addressed Cache**: Pure チェックの結果を `spec_hash + inputs_hash + engine_version` で `.nut/cache/` にキャッシュし、`--no-cache` で強制再実行できる。
- **Provenance と `nut replay`**: 実行ごとに `.nut/runs/<run-id>.json` に `run_id`, `git_commit`, `spec_hash`, `env_fingerprint`, `seed`, 全結果を記録し、`nut replay <run-id>` は `nut check` / `nut gate` / `nut bench` の記録を対象とし、記録された検証・ゲート・ベンチマークを現在の仕様で再実行する。
- **フレーキー対策・シード・隔離**: `retries: N` でリトライとフレーク検知を行い、`seed:` / `--seed` を `NUT_SEED` として注入する。`isolate-env: true` による環境変数隔離と、出力内の API キー・トークン等の自動シークレットマスキング（`redact:`）を行う。

## 6. ベンチマーク・評価・最適化（Measure & Evaluate）

- **多様な計測**: 経過時間・ファイル数・行数・バイト数に加え、**`gzip-size:`**（実 gzip 圧縮後サイズ）、**`max-rss:`**（プロセス最大 RSS メモリ）、**1実行からの複数指標一括抽出（`metric: <name>=<expr>`）** をサポートする。`parse:` / `json:` 指定時も `warmup:` と `timeout:` を厳密に適用する。
- **統計量・ノイズ判定・環境比較**: `Mean`, `Median`, `Min`, `Max`, `P95`, `StdDev`, `CV`（変動係数）, `CI95` を算出し、`max-cv:` 超過時は `INCONCLUSIVE` とする。ベースラインに `env_fingerprint` を保存し、環境不一致かつ `strict-env: true` 時は `INCOMPARABLE` とする。
- **単位自動換算と比較対象**: 時間（`ns/us/ms/s/m`）とサイズ（`B/KB/MB/GB`）を自動換算して比較する。`--against baseline|run:<id>|git:<ref>` で比較基準を切り替えられる。
- **多目的最適化とパレートフロンティア**: `objective` に `enforce: true`（パレート劣化で `FAIL`）、`mode: weighted`（重み付きスコア）、`mode: lex`（辞書式順序）をサポートし、`nut frontier` で `.nut/history.jsonl` からパレート最適解集合を算出する。
- **Reward Hacking 対策**: `require-pass:` で正しさチェックの合格を計測の前提条件にし、`trusted-ref:` で評価スクリプトの改ざんを git 参照に対して検証できる。

## 7. 自己検証・Ratchet・出力・外部連携

- **拡張自己テスト（`example`）**: 組み込みエンジンに加え、`ast-grep`・`semgrep`・`shell`・カスタムエンジン・`enforce`・`fs` に対して自己テストを実行できる。`file: <path>` や `--- file: <path> ---` 区切りにより、パス依存ルールや複数ファイル間のルールも検証できる。
- **強化された Ratchet（`.nut/ratchet.lock.json`）**:
  - ブロック削除・保証レベル低下・`example fail` 減少・定数予算緩和に加え、**`content_hash` 変更によるルール弱体化**、**相対予算（`baseline * 1.10` 等）の緩和**、**`gate` からの必須項目削除**をすべて自動ブロックする。
  - `--ratchet-base <git-ref>` により、ロックファイル自体の改ざんを信頼済みブランチと比較検証できる。
- **構造化プラグインと標準出力**: `nut engine` に `format: json|sarif|lines` と `{{files-file}}`（`ARG_MAX` 回避）を指定して構造化 Finding と `remediation` を取り込める。出力は `--format text|json|sarif|junit|github` に対応する。
- **自動修正・Weave・ツール実行・MCP・Watch**:
  - `nut fix` で `fix:` 定義および `enforce` の自動修復と再検証を一括実行する。
  - `nut weave` は Checks セクションと Metrics セクションを非破壊マージし、`<!-- nut:block:<name> -->` による個別ブロック埋め込みにも対応する。
  - `nut run <tool|workflow>` で仕様書内の `tool` / `workflow` を実行でき、`nut mcp` は組み込みツール群（`nut_check`, `nut_bench`, `nut_gate`, `nut_fix`, `nut_tangle`, `nut_selftest`, `nut_validate`, `nut_explain`, `nut_runs`, `nut_frontier`, `nut_list_blocks`）に加え、仕様書内の `nut tool` を動的に公開する。
  - `nut watch` でファイル変更監視による自動再検査、`nut explain <id>` でブロックの根拠・最新結果・Ratchet 状態を照会できる。

### CLI 体系

| 用途 | コマンド |
| --- | --- |
| 日常の検証・差分・自動修正・監視 | `nut check [--changed] [--changed-base <ref>] [--affected] [--format <fmt>]` / `nut fix` / `nut watch` |
| ゲート・ワークフロー・ツール実行 | `nut gate <name>` / `nut run <tool\|workflow>` / `nut weave` |
| 仕様書メタ検査・生成・自己テスト | `nut validate` / `nut audit` / `nut tangle` / `nut selftest` |
| ベンチ・比較・フロンティア | `nut bench [--save-baseline] [--against <ref>]` / `nut frontier` |
| 再現・根拠・ラチェット・ベースライン | `nut replay <run-id>` / `nut explain <id>` / `nut ratchet update --reason "..."` / `nut check --save-violation-baseline` |
| 外部ハーネス連携 | `nut mcp`（stdio JSON-RPC 2.0 + 動的 `tool` 公開） |

---

## 8. `nut` リポジトリ自身の設計とセルフチェック（Self-Hosting）

ここからは、この `nut` リポジトリ自身（Go 実装）に `nut` の仕様を適用した定義・強制・検証・品質ゲートです。

### 8.1 レイヤー定義と集合演算・カスタムエンジン (Define)

```nut define core-layer
internal/ir/**/*.go
internal/parser/**/*.go
internal/glob/**/*.go
!**/*_test.go
```

```nut define engine-layer
internal/engine/**/*.go
!**/*_test.go
```

```nut define runner-layer
internal/runner/**/*.go
!**/*_test.go
```

```nut define surface-layer
cmd/**/*.go
internal/cli/**/*.go
internal/mcp/**/*.go
!**/*_test.go
```

```nut define all-go
union: core-layer, engine-layer, runner-layer, surface-layer
```

```nut engine gofmt-check
run: test -z "$(gofmt -l {{files}})"
guarantee: static
```

### 8.2 構造的強制 (Enforce)

```nut enforce version-info -> internal/ir/version.go
package ir

import (
	"runtime/debug"
	"strings"
)

const AppName = "nut"

var Version = "0.0.0"

func ResolvedVersion() string {
	if v := strings.TrimSpace(Version); v != "" && v != "0.0.0" {
		return v
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		if v := strings.TrimSpace(info.Main.Version); v != "" && v != "(devel)" {
			return strings.TrimPrefix(v, "v")
		}
	}
	return Version
}
```

### 8.3 アーキテクチャ境界・非 LLM・Fail-Closed・構造衛生の検証 (Verify)

```nut test parser-literate-spec
run: go test -v ./internal/parser
guarantee: test
```

```nut rule zero-external-deps
file: go.mod
not-contains: require
```

```nut example fail zero-external-deps
module example.com/app

go 1.25

require example.com/pkg v1.0.0
```

```nut example pass zero-external-deps
module example.com/app

go 1.25
```

```nut forbid no-llm-api in all-go
ignore-comments: true
api.openai.com
api.anthropic.com
generativelanguage.googleapis.com
```

```nut example fail no-llm-api
const endpoint = "https://api.openai.com/v1/chat/completions"
```

```nut example pass no-llm-api
const endpoint = "http://localhost:8080/health"
```

```nut require fail-closed-ir
file: internal/ir/types.go
contains: StatusPass
contains: StatusFail
contains: StatusError
contains: StatusUnsupported
contains: StatusInconclusive
contains: StatusIncomparable
contains: StatusWarn
contains: StatusSkipped
contains: GuaranteeRank
```

```nut rule core-no-exec in core-layer
forbid import: os/exec, github.com/noponoponopo/nut/internal/engine, github.com/noponoponopo/nut/internal/runner, github.com/noponoponopo/nut/internal/cli, github.com/noponoponopo/nut/internal/mcp
no-cycles: true
```

```nut example fail core-no-exec
import "os/exec"
```

```nut example pass core-no-exec
import "strings"
```

```nut rule engine-no-upward-deps in engine-layer
forbid import: github.com/noponoponopo/nut/internal/runner, github.com/noponoponopo/nut/internal/cli, github.com/noponoponopo/nut/internal/mcp
no-cycles: true
```

```nut example fail engine-no-upward-deps
import "github.com/noponoponopo/nut/internal/cli"
```

```nut example pass engine-no-upward-deps
import "github.com/noponoponopo/nut/internal/ir"
```

```nut fs source-hygiene in all-go
forbid-binary: true
line-ending: lf
final-newline: true
no-bom: true
```

```nut docs spec-links
file: SPEC.md
check-links: true
```

```nut check readable-file-size in all-go
max-lines: 650
max-size: 25KB
```

```nut invariant arch-logic-invariants
pred pure_core(f) := !f.in_cycle && !f.imports("os/exec") && f.lines <= 650
forall f in core-layer: pure_core(f)
forall f in all-go: f.imports("os/exec") => (f.dir == "internal/engine" || f.dir == "internal/runner")
exists f in core-layer: f.name == "types.go" && f.contains("GuaranteeRank")
```

```nut verify gofmt-clean in all-go via gofmt-check
fix: gofmt -w {{files}}
```

```nut verify go-vet
run: go vet ./...
guarantee: type
```

```nut test go-unit-tests
run: go test ./...
guarantee: test
depends-on: go-vet
```

```nut verify mcp-protocol-smoke
run: printf '{"jsonrpc":"2.0","id":1,"method":"initialize"}\n{"jsonrpc":"2.0","id":2,"method":"tools/list"}\n' | ./nut mcp | grep -q '"nut_check"'
guarantee: contract
when: exists=./nut
```

### 8.4 ツール・ワークフロー・品質ゲート (Operate)

```nut tool build-nut
description: Build the nut binary cleanly from source
run: go build -o nut ./cmd/nut
effects: write
```

```nut gate quick
min-guarantee: contract
require: version-info, fail-closed-ir, core-no-exec, engine-no-upward-deps, zero-external-deps, no-llm-api, source-hygiene, spec-links, readable-file-size, arch-logic-invariants, gofmt-clean, no-code-comments, canonical-decl-order, import-grouping, no-naked-returns, no-init-func, test-suite-structure, test-hygiene, readable-test-file-size, gofmt-tests, nut-state-retention
```

```nut gate merge
require: version-info, fail-closed-ir, core-no-exec, engine-no-upward-deps, zero-external-deps, no-llm-api, source-hygiene, spec-links, readable-file-size, arch-logic-invariants, gofmt-clean, no-code-comments, canonical-decl-order, import-grouping, no-naked-returns, no-init-func, test-suite-structure, test-hygiene, readable-test-file-size, gofmt-tests, nut-state-retention, go-vet, go-unit-tests, mcp-protocol-smoke, nut-budgets
```
