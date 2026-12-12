# hw

git の worktree を `$WT_ROOT/<owner>/<repo>/<branch>` に作り、herdr の workspace で開く・閉じる CLI。herdr のキーから開く picker も持つ。

```text
$WT_ROOT/<owner>/<repo>/<branch の / を - にしたもの>
```

`$WT_ROOT` の既定は `${XDG_DATA_HOME:-~/.local/share}/worktrees`。herdr の `[worktrees] directory` と揃える。

## コマンド

| コマンド | 動き |
| --- | --- |
| `hw repo <spec\|path>` | clone の workspace を開く。clone が無ければ `rpo get` で作る |
| `hw branch <name> [<base>]` | ブランチの worktree を作るか再利用し、開く |
| `hw pr <number>` | pull request（GitHub・Azure DevOps）の worktree を作るか再利用し、開く |
| `hw rm [-f] <path\|branch\|id>...` | worktree を消し、その workspace を閉じ、マージ済みのブランチを消す |
| `hw close <id>...` | workspace を閉じるだけ |
| `hw branches` / `prs` / `spaces` / `list` | picker の行をタブ区切りで出す |
| `hw focused` | focused な workspace の checkout |
| `hw root` | `$WT_ROOT` |

既に開いている workspace は focus する。`rm` は、変更のある worktree と、pane で何かを実行中の worktree を拒否する。`-f` で消す。ブランチは origin の既定ブランチに入っていれば（squash merge を含む）消し、それ以外は残す。

引数なしの `repo`・`branch`・`pr`・`rm` は、端末から呼ばれたときだけ picker を開く。

| picker | 行 | キー |
| --- | --- | --- |
| `hw repo` | `rpo list` の clone | `enter`: 開く |
| `hw branch` | focused な checkout のブランチ（worktree・ローカル・origin の順） | `enter`: 開く。一致が無ければ入力した名前で作る / `alt+enter`: 入力した名前で作る |
| `hw pr` | 開いている pull request | `enter`: 開く |
| `hw rm` | focused 以外の workspace と、workspace の無い worktree | `tab`: 選ぶ / `enter`: worktree を消し、他の workspace を閉じる（確認あり） |

どの picker も、入力で絞り込み、`↑`/`↓`（`ctrl+p`/`ctrl+n`）で移動、`esc` で中止する。

## herdr の設定

```toml
[worktrees]
directory = "~/.local/share/worktrees"

[keys]
new_worktree = ""

[[keys.command]]
key = "alt+g"
type = "popup"
command = "hw branch"
width = "90%"
height = "90%"
```

`alt+p` は `hw pr`、`alt+n` は `hw repo`、`alt+x` は `hw rm` で同じ形にする。herdr のプロセスの PATH に `hw` があること。

## 前提

- `git`・`herdr`
- `hw pr`・`hw prs`: GitHub は `gh`、Azure DevOps は `az` と azure-devops 拡張
- `hw repo`: [rpo](https://github.com/halkn/rpo)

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
