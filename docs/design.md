# 設計の基準

hw の振る舞いを変えるときに守る基準と、採らなかった選択肢。

## 役割

- 判断は git・gh・az・herdr に任せ、hw が持つのは worktree の置き場所・引数の組み立て・ツール同士のつなぎ・picker の行だけにする。例外はブランチがマージ済みかの判定（「rm」）
- herdr を呼ぶのは hw だけにする。dotfiles には herdr のキー設定（`config.toml` の `[[keys.command]]` が hw を呼ぶ）だけを残す
- clone の置き場所・一覧・作成は [rpo](https://github.com/halkn/rpo) の役割で、hw は `rpo get`・`rpo list --full-path` を呼ぶだけにする
- mise の trust は扱わない。メイン checkout で trust した設定ファイルは worktree の同じパスでも trust される

## 出力と終了コード

- stdout には結果（行・パス）だけを出す。git・gh の出力と進捗は stderr に送る
- 引数を渡したコマンドは対話しない。picker を開くのは引数なしの `repo`・`branch`・`pr`・`rm` だけで、stdin と stderr が端末のときに限る。画面は `/dev/tty` に描く
- 失敗した git・gh・az・rpo の終了コードはそのまま返す。hw 自身の拒否は 1
- picker の中止は 0 を返す。herdr の popup から呼ばれ、中止は失敗ではないため
- picker から始めた操作が失敗したら、キー入力を待ってから終わる。herdr の popup はコマンドが終わると閉じ、出力も消えるため

## 置き場所

- `$WT_ROOT/<owner>/<repo>/<branch の / を - にしたもの>`。`$WT_ROOT` の既定は `${XDG_DATA_HOME:-~/.local/share}/worktrees` で、herdr の `[worktrees] directory` と揃える
- `<owner>/<repo>` は remote の URL でなくメイン checkout のパスの末尾 2 段から取る。remote の無いリポジトリでも置き場所が決まるように
- `/` だけが違う 2 つのブランチは同じディレクトリになる。符号化はせず、置き場所に別のブランチがあれば拒否する
- パスは symlink を解決してから比べる。git・herdr・呼び出し側で同じディレクトリの表記が違うため

## branch と pr

- ブランチが既にどこか（メイン checkout を含む）で checkout されていれば、その場所を開く
- `<base>` を省いたときは、ローカル、origin の順に既存のブランチを探し、origin にしか無いブランチは追跡して作る。herdr の `worktree create` は remote にしか無いブランチを HEAD から作るので使わない。origin に届かないときは、最後の fetch で知っている状態を使う
- `<base>` を渡したときは常に新しいブランチを作る。`<base>` と HEAD は呼び出し側の作業ディレクトリで解決する
- GitHub の pull request は `gh pr checkout --worktree` に任せる。fork の head を正しく扱えるのは gh だけのため。fork の head が既定ブランチのとき、gh はローカルのブランチ名を owner で修飾するので、既存の置き場所は修飾した名前でも再利用する
- Azure DevOps の pull request は、source ブランチ 1 本だけを origin から fetch する。fork からの pull request は扱わない。開き直すときは、fast-forward で済むときだけ origin に進める
- worktree は `herdr worktree open --cwd <メイン checkout>` で開く。`workspace create` と違い、herdr がリポジトリを記録して clone の下にまとめ、既に開いている workspace は focus するため。clone 自身は `workspace create`、既に開いていれば `workspace focus` にする

## rm

- 消すのは `$WT_ROOT` の下のレイアウトに合う worktree だけにする。メイン checkout と Claude Code の `.claude/worktrees/` は対象外にする。呼び出し側が立っている worktree も拒否する（git はそれを黙って消すため）
- 引数はパス、このリポジトリのブランチ、workspace の id の順に解決する。workspace の id（`w1` など）は herdr が振るので、同じ名前のブランチを優先する
- いずれかの pane が shell 以外を前面で実行していれば拒否する。判定は前面のプロセスグループと shell の pid の比較で行い、プロセス名は見ない（herdr が名前を読めないことがあり、login shell は `-zsh` になるため）。pane の一覧が取れないときも拒否する。`-f` でどちらも外す
- herdr の `worktree remove` は checkout を持つ workspace だけを閉じるので、checkout を持たず全ての pane がその worktree の中にある workspace は hw が閉じる。focused な workspace と、外にも pane がある workspace は閉じずに pane を名指しする
- herdr の外では git だけで消す。`HERDR_ENV=1` なのに herdr が答えないときは拒否する
- ブランチは、origin の既定ブランチが含むか、既定ブランチへマージしても tree が変わらない（squash merge の後）ときに `git branch -D` で消す。git の `branch -d` と `--merged` は squash merge を未マージとみなし、upstream の `[gone]` は閉じた未マージの pull request でも立つので、どちらも判定に使わない。既定ブランチ自身は消さない

## picker

- 行は picker を開く前に取得し、失敗したら picker を開かずに止める
- 行は表示と、hw に渡す引数を分けて持ち、表示の文字列を解析しない
- 絞り込みと選択の状態（`picker.State`）は画面から分けて単体テストする。画面そのものは自動テストしない
- 空の入力では行を渡された順に並べる。branch の行は worktree・ローカル・origin の順に意味があるため
- `branch` の picker は、一致する行が無い Enter と、alt+enter で入力した名前を新しいブランチにする
- `rm` の picker は複数選択で、実行前に 1 回だけ確認する。拒否された rm だけ `-f` で 1 回確認し直す
- repo・branch・pr・rm の picker は、popup の cwd でなく focused な workspace の checkout を作業ディレクトリにする。pane が cd していても対象のリポジトリが変わらず、そこに立っていることで rm がその worktree を拒否するため
- プレビューは hw の中で git を呼んで作り、行ごとに 1 回だけ取る

## テスト

- git は一時リポジトリで実際に動かす
- herdr・gh・az・rpo は `cli.Env` の interface で差し替え、`cli` のテストでは fake が呼ばれた操作を記録する。実際のコマンドを呼ぶ `herdr`・`forge` のパッケージは、PATH に置いたスタブで引数と JSON の読み方を確かめる

## 採らなかった選択肢

- bash での書き直し: herdr の状態を扱う 800 行規模の処理は shell で書くには大きい
- k1LoW/git-wt に worktree を任せる: `wt.basedir` で `<owner>/<repo>/<branch>` を表せず、`-d` は squash merge したブランチを残し、herdr の pane と workspace を扱わない
- fzf の picker: fzf への依存と、行を受け渡す shell の接着が残る。picker を自作して、プレビューも hw の中で作る
- picker 専用のサブコマンド（`hw pick <kind>`）: 同じ操作の入口が 2 つになる。rpo の `rpo get` と同じく、引数なしで端末から呼ばれたときに開く
- 補完を出すサブコマンド: herdr の中では picker で選ぶ。picker を使わずに手で打つ場面が増えたら足す
