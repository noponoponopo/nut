# nut 記法リファレンス

`nut` の仕様書（`SPEC.nut` / `SPEC.md` など）で使えるブロック記法とレシピの一覧です。各ブロックは Markdown 内に ```` ```nut <種別> [名前] ... ```` として記述します（名前を省略すると直前の見出しから自動命名されます）。

## 複数ファイルへの分割読み込み (`nut include`)

プロジェクトルートの `SPEC.nut`（または `SPEC.md`）が大きくなったら、`nut include` で相対パスや glob を指定して分割読み込みできます（循環インクルードも自動防止されます）。

````markdown
```nut include
specs/perf.nut
specs/modules/*.md
```
````

## 1. Define（対象ファイル集合・合成・カスタムエンジン）

ファイル集合に名前を付けて再利用できます。ブレース展開、除外 (`!`)、`extend`（および `union` / `intersect` / `subtract`）に対応しています。

```nut define web-ui
apps/web/src/**/*.{ts,tsx,vue,svelte}
!**/*.test.*
```

```nut define hot-ui extend web-ui
apps/web/src/**/*.hot.ts
```

任意の外部ツールを `nut engine` としてプラグイン化できます。

```nut engine opa
run: conftest test {{files}} -p {{policy}}
guarantee: formal
```

## 2. Enforce（構造的強制 / Tangle & ドリフト検証）

`nut tangle` で型・設定・公開境界ファイルを生成し、`nut check` でドリフトを検知します。

```nut enforce public-boundary -> packages/core/src/index.ts
export { User, createUser } from "./domain/user";
```

## 3. Verify（境界・構造化設定・サイズ・AST・テスト）

### Import 境界と自己検証 (`example`)

```nut rule domain-isolation in src/domain/**/*.{ts,py,rs,go,swift,dart,kt}
forbid import: ../infra/**, database/sql, sqlalchemy, prisma
```

```nut example fail domain-isolation
import { db } from "../infra/db";
```

```nut example pass domain-isolation
import { UserId } from "./types";
```

### JSON 等の構造化設定チェック

```nut check tsconfig-strict
file: tsconfig.json
json: compilerOptions.strict == true
json: compilerOptions.allowJs == absent
```

### 行数・ファイルサイズ・Dockerfile

```nut check file-hygiene in web-ui
max-lines: 400
max-size: 100KB
```

```nut rule docker-pinned in Dockerfile
forbid import: *:latest
```

### AST 検査・静的解析・任意コマンドテスト

```nut verify no-any in web-ui via ast-grep
lang: ts
pattern: "$X: any"
```

```nut verify security-scan in src/** via semgrep
config: auto
```

```nut test e2e-checkout
cwd: apps/web
run: npx playwright test
guarantee: e2e
```

## 4. 一階述語論理・型付き契約 (`invariant` / `contract` / `proof`)

述語・全称/存在量化・クロスファイル関係制約・型付き契約（`requires` / `ensures` / `invariant`）を直接記述できます。破れた場合は束縛変数と「前提 TRUE / 帰結 FALSE」の構造化反例を返します。

```nut invariant api-architecture
pred pure_domain(f) := !f.in_cycle && !f.imports("database/sql") && f.lines <= 500
forall f in domain-files: pure_domain(f)
forall a in pkg-files, b in pkg-files: a.json("version") == b.json("version")
```

```nut contract withdraw-safety
var balance: Nat
var amount: Nat
let next = balance - amount
requires: amount <= balance
ensures: next >= 0 && next <= balance
```

型注釈を省略しても式から自動推論されます（`Int` / `Real` / `Bool` / `String`）:

```nut proof withdraw-inferred
let next = balance - amount
requires: balance >= 0 && amount >= 0 && amount <= balance
ensures: next >= 0
```

`gate` に `min-guarantee:` を指定すると、要求水準未満の保証（例: `formal` 未満の単体テスト等）を機械的に弾けます。

```nut gate release-formal
min-guarantee: formal
require: withdraw-safety
```

## 5. Measure & Evaluate（計測・予算・パレート最適）

```nut measure bundle-size
size: apps/web/dist/**/*.js
unit: KB
```

```nut measure source-lines
lines: web-ui
```

```nut bench api-p95
run: python3 bench/eval.py
parse: /p95=([\d.]+)ms/
runs: 3
unit: ms
```

```nut budget release-budgets
bundle-size <= 250KB
api-p95 <= 80ms
api-p95 <= baseline * 1.10
```

`baseline * 110%` は `baseline * 1.10` と同じ意味です。`baseline + 10%` は baseline の 10% を加えます。単位が `%` の指標では、`baseline - 2%` は 2 ポイントを引きます。

```nut objective pareto
minimize bundle-size
minimize api-p95
```

## 6. Operate（品質ゲート・Ratchet・MCP）

```nut gate merge
require: domain-isolation, tsconfig-strict, e2e-checkout, release-budgets
```

```bash
# 品質ゲートを実行
nut gate merge

# Ratchet ロックを更新（ルール削除・保証低下・予算緩和・baseline 比率の変更を自動ブロック）
nut ratchet update --reason "initial lock"

# 外部 LLM ハーネス向け MCP サーバーを起動（stdio JSON-RPC 2.0）
nut mcp
```
