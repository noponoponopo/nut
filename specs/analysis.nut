# 静的解析エンジンの解決・抽出規則 (Included from SPEC.md)

`builtin:imports` の specifier 解決と抽出、`builtin:pattern` のコメント判定を、対象 0 件のルールと `example` で規定する。

## 1. 非相対 import の解決 (`builtin:imports`)

非相対 import は import 元ファイルのディレクトリからリポジトリ直下まで祖先を順に探索して解決する。`index` / `mod` / `__init__` はディレクトリへの import として解決する。

区切り（`/` `\` `.` `:`）を含まない名前と Go ファイルの import は外部依存とみなし、祖先ディレクトリを探索せずリポジトリ直下だけを探索する。同じディレクトリに同名ファイルがあっても依存として結ばない。

```nut rule import-resolution
allow-empty: true
no-cycles: true
```

Rust の `crate::` は、指定した `root:` またはクレートルートから解決する。クレートルートは `src`、または検査対象の `lib.rs` / `main.rs` があるディレクトリから判定する。

```nut example fail import-resolution
--- file: core/src/pkg/a.rs ---
use crate::b::B;
pub struct A;
--- file: core/src/b.rs ---
use crate::pkg::a::A;
pub struct B;
--- file: core/src/pkg/b.rs ---
pub struct B;
```

```nut example fail import-resolution
--- file: core/src/a.rs ---
use crate::util;
--- file: core/src/util/mod.rs ---
use crate::a;
```

```nut example pass import-resolution
--- file: pkg/a.py ---
import json
--- file: pkg/json.py ---
import pkg.a
```

```nut example pass import-resolution
--- file: gopkg/a.go ---
package gopkg

import "net/http"
--- file: gopkg/net/http.go ---
package http

import "gopkg/a"
```

`root:` を指定すると、specifier の形によらず、祖先探索より先にその配下を探索する。

```nut rule import-root-resolution
allow-empty: true
no-cycles: true
root: pkg/include, pkg/src
```

```nut example fail import-root-resolution
--- file: pkg/src/main.c ---
#include "sub/helper.h"
--- file: pkg/include/sub/helper.h ---
#include "main.c"
--- file: pkg/src/main/c.go ---
package main
```

```nut example pass import-root-resolution
--- file: pkg/src/main.c ---
#include "sub/helper.h"
--- file: pkg/include/sub/helper.h ---
#include "missing.h"
```

`entrypoint:` も依存グラフと同じ `root:` を使う。

```nut rule import-root-entrypoint
allow-empty: true
root: ., lib
entrypoint: lib/pkg/index.ts
```

```nut example fail import-root-entrypoint
--- file: app/main.ts ---
import "pkg/private";
--- file: lib/pkg/private.ts ---
export const helper = 1;
```

```nut example fail import-root-entrypoint
--- file: app/main.ts ---
import "pkg/index.js";
--- file: lib/pkg/index.js ---
export const helper = 1;
--- file: lib/pkg/index.ts ---
export const api = 1;
```

```nut example pass import-root-entrypoint
--- file: app/main.ts ---
import "pkg";
import "pkg/private";
import "pkg/external";
--- file: pkg/private.ts ---
export const api = 1;
--- file: lib/pkg/index.ts ---
export const api = 1;
--- file: lib/pkg/private.ts ---
export const helper = 1;
```

## 2. 追加の import 抽出規則 (`import-syntax`)

`import-syntax` ブロックの正規表現は第 1 キャプチャを specifier として、組み込みの抽出結果に追加する。`run:` は `{{file}}`（絶対パス）と `{{rel}}`（相対パス）を引用済みの引数として置換し、stdout の各行を specifier とする。単一スニペットの `example` も一時ファイルに書き出し、fixture のディレクトリで実行する。定義は cache key に含め、`run:` を持つ定義がある間は `builtin:imports` の結果を cache しない。

```nut import-syntax rust-grouped-use
/\buse\s+([a-zA-Z0-9_:]+)::\{/
```

```nut rule import-syntax-extraction
allow-empty: true
import-syntax: rust-grouped-use
forbid import: std::ffi
```

```nut example fail import-syntax-extraction
use std::ffi::{CStr, CString};
```

```nut example pass import-syntax-extraction
use std::fmt::{Debug, Display};
```

`import-syntax:` を指定しない検査ブロックには、定義済みの全 import-syntax を適用する。

```nut rule import-syntax-default
allow-empty: true
forbid import: std::ffi
```

```nut example fail import-syntax-default
use std::ffi::{CStr, CString};
```

```nut example pass import-syntax-default
use std::fmt::{Debug, Display};
```

検査ブロック自身の `match:` / `regex:` も抽出規則として追加する。

```nut rule import-inline-match
allow-empty: true
match: /\bload_module\s+"([^"]+)"/
forbid import: legacy/db
```

```nut example fail import-inline-match
load_module "legacy/db"
```

```nut example pass import-inline-match
file: sample.py
# load_module "legacy/db"
load_module "core/util"
```

## 3. コメント記法の判定 (`builtin:pattern`)

`ignore-comments: true` が除去するコメントは拡張子で決める。Rust の `#` や C のプリプロセッサ行はコメントとして扱わない。

```nut forbid comment-syntax-by-extension
allow-empty: true
ignore-comments: true
ignore-strings: true
bad_call
```

```nut example fail comment-syntax-by-extension
--- file: a.rs ---
pub fn f() { let _ = r#"ok"#; bad_call(); }
```

```nut example fail comment-syntax-by-extension
--- file: a.c ---
#define RUN bad_call()
```

```nut example pass comment-syntax-by-extension
file: q.sql
-- bad_call()
```

```nut example pass comment-syntax-by-extension
--- file: a.py ---
# bad_call()
--- file: q.sql ---
-- bad_call()
SELECT 1;
```

`comment-syntax:` は拡張子による判定を置き換える。

```nut forbid comment-syntax-override
allow-empty: true
ignore-comments: true
comment-syntax: --, /* */
bad_call
```

```nut example fail comment-syntax-override
--- file: a.txt ---
// bad_call()
```

```nut example pass comment-syntax-override
--- file: a.txt ---
-- bad_call()
/* bad_call() */
```

`comment-syntax: none` はコメントを除去しない。

```nut forbid comment-syntax-none
allow-empty: true
ignore-comments: true
comment-syntax: none
bad_call
```

```nut example fail comment-syntax-none
--- file: a.py ---
# bad_call()
```

```nut example pass comment-syntax-none
--- file: a.py ---
# good_call()
```
