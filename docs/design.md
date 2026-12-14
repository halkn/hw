# 設計の基準

hw の振る舞いを変えるときに守る基準と、採らなかった選択肢。

## 役割

- hw は git と herdr をつなぐ CLI にする。判断は git・gh・az・herdr に任せ、hw が持つのは worktree の置き場所・対象の解決・引数の組み立て・ツール同士のつなぎ・picker の行だけにする。マージ済みかの判定も持たない
- git の層（`internal/worktree`）と herdr の層（`internal/cli`）を分け、層の間で受け渡すのは worktree のパスだけにする。git の層は herdr を知らない
- herdr を呼ぶのは hw だけにする。dotfiles には herdr のキー設定（`config.toml` の `[[keys.command]]` が hw を呼ぶ）だけを残す
- clone の置き場所・一覧・作成は [rpo](https://github.com/halkn/rpo) の役割で、hw は `rpo get`・`rpo list --full-path` を呼ぶだけにする
- mise の trust は扱わない。メイン checkout で trust した設定ファイルは worktree の同じパスでも trust される

## CLI

- サブコマンドを持たず、フラグ以外の引数を常に対象として読む。入口を 1 つにし、コマンド名とブランチ名（`hw list` など）の曖昧さを無くすため
- 動作を変えるフラグは `-d`・`-D`・`--pr`・`--repo` だけで、同時には使えない。dotfiles のキー（`hw`・`hw --pr`・`hw -d`・`hw --repo`）はこの形を前提にしている

## 出力と終了コード

- 作成と切替の stdout の最終行は worktree のパスにする。git の層と herdr の層の境界を、出力の約束として外からも使えるようにするため。git・gh の出力と進捗は stderr に送る
- 端末でない `hw` は worktree の一覧を `<パス><TAB><ブランチ>` で出す（detached なら commit の短縮形）
- 引数を渡したコマンドは対話しない。picker を開くのは引数なしの `hw`・`hw -d`・`hw --pr`・`hw --repo` だけで、stdin と stderr が端末のときに限る。画面は `/dev/tty` に描く
- 失敗した git・gh・az・rpo の終了コードはそのまま返す。hw 自身の拒否は 1
- picker の中止は 0 を返す。herdr の popup から呼ばれ、中止は失敗ではないため
- picker から始めた操作が失敗したら、キー入力を待ってから終わる。herdr の popup はコマンドが終わると閉じ、出力も消えるため

## 置き場所

- `<メイン checkout>/.wt/<branch>` に置き、`/` はそのままディレクトリの階層にする。owner と repo が clone の位置で決まり、clone を消せば worktree も消えるため。`/` を置き換えないので、2 つのブランチが同じディレクトリになることがない
- worktree を作るときに `.wt/.gitignore`（中身は `*`）が無ければ書く。メイン checkout の git から worktree を隠すのに、利用者の global ignore に頼らないため
- パスは symlink を解決してから比べる。git・herdr・呼び出し側で同じディレクトリの表記が違うため

## 作成と切替

- 対象は、既存の worktree のパス、ブランチ名、`.wt` からの相対名の順に解決する。パスは呼び出し側の作業ディレクトリから読み、別のリポジトリの worktree でもよい
- ブランチが既にどこか（メイン checkout を含む）で checkout されていれば、その場所を開く
- `<start-point>` を省いたときは、ローカル、origin の順に既存のブランチを探し、origin にしか無いブランチは追跡して作る。herdr の `worktree create` は remote にしか無いブランチを HEAD から作るので使わない。origin に届かないときは、最後の fetch で知っている状態を使う
- `<start-point>` を渡したときは常に新しいブランチを作る。`<start-point>` と HEAD は呼び出し側の作業ディレクトリで解決する
- herdr の中では、パスを `herdr worktree open --cwd <メイン checkout> --path <パス>` で開く。`workspace create` と違い、herdr がリポジトリを記録して clone の下にまとめ、既に開いている workspace は focus するため。メイン checkout 自身は `workspace create`、既に開いていれば `workspace focus` にする。herdr の外ではパスを出すだけで終わる
- herdr の中かどうかは `HERDR_ENV=1` か、custom command に渡る `HERDR_ACTIVE_WORKSPACE_ID` で判断する

## pull request

- 同じリポジトリの head だけを扱い、head のブランチを origin から追跡して作成と切替と同じ手順で開く。GitHub の fork からのもの（`isCrossRepository`）は拒否する。手順を 1 つにまとめ、`gh pr checkout --worktree` を使わないため
- head のブランチ 1 本だけを origin から fetch する。開き直すときは、fast-forward で済むときだけ origin に進める

## 削除

- 消すのは `<メイン checkout>/.wt` の下の worktree だけにする。メイン checkout と Claude Code の `.claude/worktrees/` は対象外にする。呼び出し側が立っている worktree も拒否する（git はそれを黙って消すため）
- 対象は、既存の worktree のパス、その worktree が持つブランチ名、`.wt` からの相対名の順に解決する
- `-d` は、いずれかの pane が shell 以外を前面で実行していれば拒否する。判定は前面のプロセスグループと shell の pid の比較で行い、プロセス名は見ない（herdr が名前を読めないことがあり、login shell は `-zsh` になるため）。pane の一覧が取れないときも拒否する。`-D` はどちらも外す
- worktree は `git worktree remove`（`-D` は `--force`）で消し、変更を捨ててよいかは git に判断させる。git が拒否したら workspace は閉じない
- 消した後に、その worktree の workspace と、checkout を持たず全ての pane がその worktree の中にある workspace を `herdr workspace close` で閉じる。focused な workspace と、外にも pane がある workspace は閉じずに pane を名指しする
- ブランチは `-d` なら `git branch -d`、`-D` なら `git branch -D` で消し、マージ済みかの判断を git に任せる。`-d` で残ったブランチはメッセージで知らせ、終了コードは 0 にする。squash merge したブランチは `-d` で残るので、人が `-D` で消す。origin の既定ブランチはどちらでも消さない
- herdr の外では git だけで消す。herdr の中なのに herdr が答えないときは拒否する

## picker

- 行は picker を開く前に取得し、失敗したら picker を開かずに止める
- 行は表示と、hw に渡す引数を分けて持ち、表示の文字列を解析しない
- 絞り込みと選択の状態（`picker.State`）は画面から分けて単体テストする。画面そのものは自動テストしない
- 空の入力では行を渡された順に並べる。`hw` の行は worktree・ローカル・origin の順に意味があるため
- `hw` の picker は、一致する行が無い Enter と、alt+enter で入力した名前を新しいブランチにする
- `hw -d` の picker は複数選択で、実行前に 1 回だけ確認する。`-d` で拒否されたものだけ `-D` で 1 回確認し直す
- herdr の中では、picker は popup の cwd でなく focused な workspace の checkout を作業ディレクトリにする。pane が cd していても対象のリポジトリが変わらず、そこに立っていることで `-d` がその worktree を拒否するため
- プレビューは hw の中で git を呼んで作り、行ごとに 1 回だけ取る

## テスト

- git は一時リポジトリで実際に動かす
- herdr・gh・az・rpo は `cli.Env` の interface で差し替え、`cli` のテストでは fake が呼ばれた操作を記録する。実際のコマンドを呼ぶ `herdr`・`forge` のパッケージは、PATH に置いたスタブで引数と JSON の読み方を確かめる

## 採らなかった選択肢

- bash での書き直し: herdr の状態を扱う 800 行規模の処理は shell で書くには大きい
- k1LoW/git-wt への依存: git-wt に依存せず考え方（対象だけを取る CLI、`-d` / `-D`、`.wt` の配置、stdout の最終行）を取り込む。ファイルのコピー・symlink・hook は要らず、herdr の pane と workspace は hw が扱う
- `$WT_ROOT/<owner>/<repo>/<branch>` への配置: owner と repo を clone のパスから推測する必要があり、`/` を `-` にすると 2 つのブランチが衝突する
- squash merge の判定（tree の比較）: マージの判断を hw が持つことになる。git の `branch -d` に任せる
- fzf の picker: fzf への依存と、行を受け渡す shell の接着が残る。picker を自作して、プレビューも hw の中で作る
- 補完と `cd` のための shell integration: herdr の中では picker で選び、外では stdout の最終行を使う
