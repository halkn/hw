# hw

git の worktree を clone の中の `.wt` に作り、herdr の中では workspace で開く CLI。herdr のキーから開く picker も持つ。

```text
<メイン checkout>/.wt/<branch>
```

ブランチ名の `/` は、そのままディレクトリの階層になる。worktree を作るときに `.wt/.gitignore`（中身は `*`）が無ければ書き、メイン checkout の git から隠す。

## 使い方

サブコマンドは無い。フラグ以外の引数は、常に対象（ブランチ・パス）として読む。

| コマンド | 動き |
| --- | --- |
| `hw <branch\|path> [<start-point>]` | 対象の worktree があれば開き、無ければ作って開く。ブランチはローカル、origin の順に探し、どちらにも無ければ `<start-point>`（省略時は HEAD）から作る |
| `hw -d <branch\|path>...` | `.wt` の下の worktree を消し、その workspace を閉じる。変更のある worktree は git が拒否し、未マージのブランチは残す（終了コードは 0） |
| `hw -D <branch\|path>...` | 変更があっても、pane で何かを実行中でも消し、ブランチも消す |
| `hw --pr <number>` | pull request（GitHub・Azure DevOps）の head のブランチで `hw <branch>` と同じ動きをする。fork からのものは扱わない |
| `hw --repo <spec\|path>` | clone を開く。clone が無ければ `rpo get` で作る |
| `hw` | worktree の一覧を `<パス><TAB><ブランチ>` で出す |

作成と切替では、stdout の最終行が worktree のパスになる。git の出力は stderr に出る。

```sh
cd "$(hw feat/x | tail -n 1)"
```

herdr の中では、そのパスを workspace で開く（既に開いていれば focus する）。herdr の外ではパスを出すだけで終わる。

`-d` は、前面で shell 以外を実行している pane があれば拒否する。既定ブランチは `-d` でも `-D` でも消さない。

### picker

引数なしの `hw`・`hw -d`・`hw --pr`・`hw --repo` は、stdin と stderr が端末なら picker を開く。

| picker | 行 | キー |
| --- | --- | --- |
| `hw` | ブランチ（worktree・ローカル・origin の順） | `enter`: 開く。一致が無ければ入力した名前で作る / `alt+enter`: 入力した名前で作る |
| `hw -d` | `.wt` の下の worktree（立っているものを除く） | `tab`: 選ぶ / `enter`: 消す（確認あり。拒否されたものは `-D` で消すかを聞き直す） |
| `hw --pr` | 開いている pull request | `enter`: 開く |
| `hw --repo` | `rpo list` の clone | `enter`: 開く |

どの picker も、入力で絞り込み、`↑`/`↓`（`ctrl+p`/`ctrl+n`）で移動、`esc` で中止する。herdr の中では、popup の cwd でなく focused な workspace のリポジトリを対象にする。

## herdr の設定

```toml
[keys]
new_worktree = ""

[[keys.command]]
key = "alt+g"
type = "popup"
command = "hw"
width = "90%"
height = "90%"
```

`alt+p` は `hw --pr`、`alt+x` は `hw -d`、`alt+n` は `hw --repo` で同じ形にする。herdr のプロセスの PATH に `hw` があること。

## 前提

- `git`。herdr の中で開くときは `herdr`
- `hw --pr`: GitHub は `gh`、Azure DevOps は `az` と azure-devops 拡張
- `hw --repo`: [rpo](https://github.com/halkn/rpo)

## インストール

[Releases](https://github.com/halkn/hw/releases) の binary（macOS arm64・Linux amd64）を使う。mise なら `github:halkn/hw`。

## 開発

```sh
go test ./...
golangci-lint fmt ./...
golangci-lint run ./...
go tool -modfile=tools.mod goreleaser check
```

Go の版は `go.mod` の `toolchain`、goreleaser の版は `tools.mod`、golangci-lint の版は `.golangci-lint-version` で固定している。golangci-lint は `go tool` で入れず、ビルド済みの binary を使う。

設計の基準は [docs/design.md](docs/design.md)。
