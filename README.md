# nut

Markdown で仕様書を書く感覚で、プロジェクト固有の検査・強制機構・ベンチマーク・品質ゲートを一元的に記述し、決定論的に実行する処理系です。
言語・フレームワーク非依存で、Go 標準ライブラリのみの単一バイナリ（外部依存ゼロ）として動作します。

## Install

対応環境: macOS / Linux / Windows（amd64 / arm64）。

### mise

```bash
mise use -g github:noponoponopo/nut
```

### curl (macOS / Linux)

```bash
curl -fsSL https://raw.githubusercontent.com/noponoponopo/nut/main/install.sh | sh
```

### Go (ソースからビルド)

```bash
go install github.com/noponoponopo/nut/cmd/nut@latest
# ローカルリポジトリからビルドする場合:
# go build -o nut ./cmd/nut
```

## Usage

```bash
# プロジェクトに合わせて SPEC.nut を生成（言語・構成を自動検出）
nut init

# 仕様書を検証（省略時は SPEC.nut > SPEC.md > nut.md > specs/**/*.{nut,md} を自動検出）
nut check
nut check --changed

# 任意のファイルやディレクトリをエントリポイントに指定（--spec / -s / NUT_SPEC でも可）
nut check path/to/entry.nut
nut gate quick --spec path/to/nut-dir

# ベンチマーク計測 & ベースライン保存（履歴を保存しない場合は --no-record）
nut bench --save-baseline

# 結果を仕様書に反映 (Weave)
nut weave
```

仕様書には通常の Markdown の中に ```` ```nut ... ```` ブロックを書くだけでルールを定義できます。

````markdown
```nut rule domain-isolation in src/domain/**/*.{ts,py,rs,go}
forbid import: ../infra/**, database/sql
```
````

## Benchmarks

```bash
# 全ベンチマーク・予算・目的関数を実行（比較: --against baseline|run:latest|git:<ref>）
nut bench
nut frontier

# Go マイクロベンチマークを直接実行
go test -run=^$ -bench=. -benchmem ./...
```

[specs/perf.nut](specs/perf.nut) にパーサ・Matrix・Glob・Import・Pattern・JSON/YAML・依存グラフ・論理式・リンク検証・`enforce`・検証ランナー・Ratchet・レポート出力のマイクロベンチマークと、CLI 起動・ゲート実行・RSS・バイナリサイズ・ソース規模の予算を定義しています。

## Documentation

- [記法リファレンス](docs/syntax.md) — ブロック一覧、論理・契約記法、ベンチマーク、分割読み込み (`nut include`) などの詳しい書き方
- [仕様書 (SPEC.md)](SPEC.md) — 設計思想、全機能の詳細仕様、CLI コマンド一覧
- [パフォーマンス仕様 (specs/perf.nut)](specs/perf.nut) — ベンチマーク計測・予算・目的関数の定義
- [コード規約 (specs/conventions.nut)](specs/conventions.nut) — AST スタイル規約・テスト構成・状態保持ルール

## License

[MIT](LICENSE)
