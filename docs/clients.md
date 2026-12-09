# クライアント登録ガイド

artex-mcp は stdio の MCP サーバーです。どのクライアントでも必要なのは次の 3 つだけです。

- **実行ファイル**: ビルドした `bin/artex-mcp` の絶対パス
- **環境変数**: 最低でも `ARTEX_URL` と `ARTEX_PASSWORD_FILE`（詳細は [README](../README.md) の設定表）
- **モード**: `ARTEX_MCP_MODE`（既定 `read`。書き込みを使うなら `read,control` のように加算）

まずビルドと疎通確認:

```bash
go build -o bin/artex-mcp ./cmd/artex-mcp
ARTEX_PASSWORD_FILE=~/.config/artex-mcp/password ./bin/artex-mcp -check
```

## 汎用の MCP サーバー定義（多くのクライアント共通）

多くの MCP クライアントは、設定ファイルに次の `mcpServers` 形式の stanza を受け付けます。置き場所（設定ファイルのパス）は各クライアントのドキュメントに従ってください。

```json
{
  "mcpServers": {
    "artex": {
      "command": "/absolute/path/to/artex-mcp/bin/artex-mcp",
      "env": {
        "ARTEX_URL": "http://127.0.0.1:8787",
        "ARTEX_PASSWORD_FILE": "/home/you/.config/artex-mcp/password",
        "ARTEX_MCP_MODE": "read"
      }
    }
  }
}
```

書き込みツールを使う場合は `ARTEX_MCP_MODE` を `read,control` / `read,control,config` / `read,control,config,triage` のように設定します。

## Claude Code

CLI で登録します（読み取り専用）:

```bash
claude mcp add artex \
  -e ARTEX_URL=http://127.0.0.1:8787 \
  -e ARTEX_PASSWORD_FILE=/home/you/.config/artex-mcp/password \
  -- /absolute/path/to/artex-mcp/bin/artex-mcp
```

書き込みも有効にする場合は `-e ARTEX_MCP_MODE=read,control,config,triage` を加えます。設定を変えたら Claude Code 側で MCP を再読み込み（再起動）してください。

## pi（pi.dev）

pi は MCP をビルトインで持ち、stdio の MCP サーバーを追加できます。上記「汎用の MCP サーバー定義」の `command` と `env` を、pi の MCP 設定に従って登録してください。

pi は小さめのモデルで動くことが多く、ツール呼び出しに承認やサンドボックスがありません。次を推奨します。

- まずは **`ARTEX_MCP_MODE=read`（読み取り専用）** で始める。
- 書き込みを使うときも、慣れるまでは `read,control` だけに絞る。
- pi 側の作業フォルダに [`examples/pi-AGENTS.md`](../examples/pi-AGENTS.md) を `AGENTS.md` として置くと、呼び出し順やツールの使い分けを小さいモデルが把握しやすくなります（pi は AGENTS.md をネイティブに読みます）。

## Kiro / その他の MCP クライアント

「汎用の MCP サーバー定義」の stanza を、各クライアントの MCP 設定（例: ワークスペースの MCP 設定ファイル）に追加してください。ツールの呼び出し順や ID の種類の違いは、各ツールの説明文と結果に含まれる `_hint` / `_next` が案内します。

## モードと安全性

- 既定は `read` のみ。書き込みツールは `ARTEX_MCP_MODE` に明示したときだけ現れます。
- 破壊的操作（削除・一括消去・GC・自己更新）はどのモードでも登録されません。
- `set_setting` はシークレット（API キー）・プロキシ・Python パスを変更できません。
- `create_task` は `dry_run:true` で送信内容をプレビューできます。
