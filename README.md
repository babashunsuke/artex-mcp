# artex-mcp

Artex（ペネトレーションテストツール）の実行結果を、MCP 対応の AI クライアント（Claude Code など）から参照するための stdio MCP サーバーです。
Artex の REST API を HTTP で呼ぶだけで、Artex 本体のコードには依存も変更もしません。

フェーズ 1（読み取り専用）に加え、フェーズ 2a（タスク制御）・2b（設定とエージェント可視性）・2c（Finding 運用）の書き込み系を実装済みです。書き込み系は `ARTEX_MCP_MODE` に `control` / `config` / `triage` / `converse` / `admin` を加えたときだけ有効になります（既定は `read` のみ）。破壊的操作（削除・一括消去）は**二重ゲート**（`ARTEX_ALLOW_DESTRUCTIVE=1` ＋ 各ツールの `confirm` 一致）でのみ使えます。自己更新や GC などは未実装のままです。

> 動作確認済み: Artex 0.3.15 に対し全 62 ツール＋4 リソース＋3 プロンプトを実機検証（読み取り・書き込み系は 2xx と `_hint`/`_next`、破壊的系は confirm 二重ゲートの拒否動作を確認。実データは非改変）。

## ビルド

```bash
go build -o bin/artex-mcp ./cmd/artex-mcp
go test ./...
```

## 設定（環境変数）

| 変数 | 既定値 | 内容 |
|---|---|---|
| `ARTEX_URL` | `http://127.0.0.1:8787` | Artex の URL |
| `ARTEX_USERNAME` | `ARTEX` | Artex のユーザー名（Artex は `ARTEX` 固定） |
| `ARTEX_PASSWORD` | – | Artex の管理者パスワード（必須。`ARTEX_PASSWORD_FILE` でも可） |
| `ARTEX_PASSWORD_FILE` | – | パスワードを書いたファイルのパス |
| `ARTEX_TIMEOUT` | `30s` | HTTP タイムアウト |
| `ARTEX_MAX_CHARS` | `20000` | 1 回のツール結果の最大文字数 |
| `ARTEX_MCP_MODE` | `read` | 有効にするツール群。カンマ区切りの加算式（`read` は常に有効）。例 `read,control` |
| `ARTEX_ALLOW_DESTRUCTIVE` | （未設定） | `1`/`true` で破壊的ツール（削除・一括消去）を登録する。二重ゲートの 1 つめ |

接続確認:

```bash
ARTEX_PASSWORD_FILE=~/.artex-pass ./bin/artex-mcp -check
```

## クライアントへの登録

各クライアント（Claude Code / pi / Kiro など）への登録手順は [`docs/clients.md`](docs/clients.md) を参照してください。Claude Code の例（読み取り専用）:

```bash
claude mcp add artex \
  -e ARTEX_URL=http://127.0.0.1:8787 \
  -e ARTEX_PASSWORD_FILE=/home/you/.artex-pass \
  -- /path/to/artex-mcp/bin/artex-mcp
```

書き込みも使う場合は `-e ARTEX_MCP_MODE=read,control,config,triage` を加えます。pi など AGENTS.md を読むクライアント向けには、作業フォルダに置ける操作ガイドのひな型 [`examples/pi-AGENTS.md`](examples/pi-AGENTS.md) を用意しています。

## ツール（全 62 個）

内訳：**read 27 ＋ control 8 ＋ config 2 ＋ triage 3 ＋ converse 5 ＋ admin 9 ＋ destructive 8**。read は常時有効、それ以外は `ARTEX_MCP_MODE` / `ARTEX_ALLOW_DESTRUCTIVE` で有効化します。各グループの引数・注意は下の節を参照。

有効化した分だけ登録されます。例：`ARTEX_MCP_MODE=read,converse,admin,control,config,triage`（destructive 無し）で **54 ツール**、`ARTEX_ALLOW_DESTRUCTIVE=1` を加えると **62 ツール**（全量）。既定の `read` のみなら 18 ツール。

| ツール | グループ | Artex API |
|---|---|---|
| `health` | read | `GET /api/health` |
| `list_tasks` | read | `GET /api/tasks`（status / キーワード / 件数はツール側で絞り込み） |
| `get_task` | read | `GET /api/tasks/{id}`（集計値は一覧から補完） |
| `get_task_coverage` | read | `GET /api/tasks/{id}/coverage` |
| `get_report` | read | `GET /api/report` |
| `list_findings` | read | `GET /api/exploration/findings`（evidence・report は省略） |
| `get_finding` | read | `GET /api/exploration/findings/{id}` |
| `get_finding_lineage` | read | `GET /api/exploration/findings/{id}/lineage` |
| `finding_stats` | read | `GET /api/exploration/findings/stats` |
| `export_findings` | read | `GET /api/exploration/findings/export`（json / csv / md-single、`output_path` で新規ファイルに保存） |
| `list_assets` | read | `GET /api/assets` |
| `asset_counts` | read | `GET /api/assets/counts` |
| `list_traffic` | read | `GET /api/traffic` |
| `get_traffic_exchange` | read | `GET /api/traffic/exchange` |
| `list_commands` | read | `GET /api/commands` |
| `list_activity` | read | `GET /api/exploration/activity/history`（既定 `main` が空なら `plan` へフォールバック） |
| `list_llm_records` | read | `GET /api/llm/records`（プロンプト本文は省略） |
| `get_llm_record` | read | `GET /api/llm/records/{id}` |
| `list_intents` | read | `GET /api/exploration/intents`（task 省略時はアクティブタスク） |
| `list_traffic_hosts` | read | `GET /api/traffic/hosts` |
| `list_agents` | read | `GET /api/agents` |
| `get_agent` | read | `GET /api/agents/{key}` |
| `list_notify_channels` | read | `GET /api/notify/channels`（シークレットはマスク） |
| `list_notify_deliveries` | read | `GET /api/notify/deliveries`（state / event_kind / channel_id で絞り込み） |
| `llm_pool_status` | read | `GET /api/llm/pool` |
| `list_llm_profiles` | read | `GET /api/llm/profiles` |
| `llm_retry_policy` | read | `GET /api/llm/retry-policy` |
| `create_task` | control | `POST /api/tasks`（`dry_run` 対応） |
| `control_task` | control | `POST /api/tasks/{id}/control`（pause / resume） |
| `set_active_task` | control | `POST /api/active` |
| `add_goal` | control | `POST /api/tasks/{id}/goals` |
| `add_constraint` | control | `POST /api/tasks/{id}/constraints` |
| `rerun_intent` | control | `POST /api/tasks/{id}/intents/{iid}/rerun` |
| `rerun_blocked` | control | `POST /api/tasks/{id}/intents/rerun-blocked` |
| `send_worker_message` | control | `POST /api/tasks/{id}/intents/{iid}/messages` |
| `set_setting` | config | `PUT /api/settings`（キー許可リスト式） |
| `set_agent_mcp_visibility` | config | `PUT /api/agents/{key}/visibility`（省略次元は現状を保持） |
| `update_finding` | triage | `PATCH /api/exploration/findings/{id}` |
| `request_finding_retest` | triage | `POST /api/exploration/findings/{id}/retests` |
| `deepen_finding` | triage | `POST /api/exploration/findings/{id}/deepen` |
| `list_conversations` | converse | `GET /api/conversations` |
| `get_conversation` | converse | `GET /api/conversations/{id}/messages` |
| `start_conversation` | converse | `POST /api/conversations` |
| `send_conversation_message` | converse | `POST /api/conversations/{id}/messages`（エージェントが実行される） |
| `stop_conversation` | converse | `POST /api/conversations/{id}/stop` |
| `test_notify_channel` | admin | `POST /api/notify/channels/{id}/test` |
| `retry_delivery` | admin | `POST /api/notify/deliveries/{id}/retry` |
| `set_active_llm_profile` | admin | `POST /api/llm/profiles/active` |
| `test_llm` | admin | `POST /api/llm/test`（保存プロファイルのキーを再利用） |
| `set_task_llm` | admin | `PUT /api/tasks/{id}/llm` |
| `add_notify_channel` | admin | `POST /api/notify/channels`（config のシークレットはマスク保存） |
| `update_notify_channel` | admin | `PATCH /api/notify/channels/{id}` |
| `add_llm_profile` | admin | `POST /api/llm/profiles`（api_key はマスク） |
| `add_custom_tool` | admin | `POST /api/tools/custom` |
| `delete_task` | destructive | `DELETE /api/tasks/{id}`（二重ゲート） |
| `delete_finding` | destructive | `DELETE /api/exploration/findings/{id}`（二重ゲート） |
| `delete_llm_records` | destructive | `DELETE /api/llm/records?task={id}`（二重ゲート） |
| `delete_all_traffic` | destructive | `DELETE /api/traffic/all`（二重ゲート） |
| `delete_conversation` | destructive | `DELETE /api/conversations/{id}`（二重ゲート） |
| `delete_notify_channel` | destructive | `DELETE /api/notify/channels/{id}`（二重ゲート） |
| `delete_llm_profile` | destructive | `DELETE /api/llm/profiles/{id}`（二重ゲート） |
| `delete_custom_tool` | destructive | `DELETE /api/tools/custom/{key}`（二重ゲート、confirm=key） |

read グループは `export_findings` 以外すべて `readOnlyHint` 付きです。`export_findings` は `output_path` 指定時にローカルへ新規ファイル（0600）を作るため読み取り専用扱いにしていません（既存ファイルは上書きしません）。control / config / triage は書き込み、destructive は削除・一括消去です。

## 書き込みツール（control モード・8 個）

`ARTEX_MCP_MODE` に `control` を含めたときだけ登録されます。いずれも Artex の状態を変えるため `readOnlyHint` は付きません。

| ツール | Artex API | 備考 |
|---|---|---|
| `create_task` | `POST /api/tasks` | `dry_run:true` で送信ペイロードのプレビューのみ（作成しない） |
| `control_task` | `POST /api/tasks/{id}/control` | `pause` / `resume` |
| `set_active_task` | `POST /api/active` | アクティブタスクの切り替え |
| `add_goal` | `POST /api/tasks/{id}/goals` | ゴール追加（終了タスクも復帰して着手） |
| `add_constraint` | `POST /api/tasks/{id}/constraints` | 制約の追加 |
| `rerun_intent` | `POST /api/tasks/{id}/intents/{iid}/rerun` | 1 つの intent を再実行 |
| `rerun_blocked` | `POST /api/tasks/{id}/intents/rerun-blocked` | blocked な intent を一括再開 |
| `send_worker_message` | `POST /api/tasks/{id}/intents/{iid}/messages` | 稼働中 worker への指示差し込み |

破壊的操作（タスク/Finding 削除、トラフィック・LLM 記録の一括消去、GC、自己更新など）は Phase 2a/2b では**登録しません**。

## 設定ツール（config モード・2 個）

`ARTEX_MCP_MODE` に `config` を含めたときだけ登録されます。

| ツール | Artex API | 備考 |
|---|---|---|
| `set_setting` | `PUT /api/settings` | **キー許可リスト式**。bool キーは `true`/`false`、件数キーは正整数。シークレット（API キー）・プロキシ・Python インタプリタパスは変更不可 |
| `set_agent_mcp_visibility` | `PUT /api/agents/{key}/visibility` | 指定した次元（mcp / skill）だけ置換。省略側は現状を GET して保持（誤消去防止） |

`set_setting` の許可キー: `traffic_capture`, `agent_traffic_binding`, `llm_record`, `web_search_enabled`, `task_concurrency_enabled`, `llm_pool_enabled`, `constraints_inject_planner`, `constraints_inject_worker`, `noa_compaction`, `notify_enabled`, `workers`, `task_concurrency_limit`。

## Finding 運用ツール（triage モード・3 個）

`ARTEX_MCP_MODE` に `triage` を含めたときだけ登録されます。

| ツール | Artex API | 備考 |
|---|---|---|
| `update_finding` | `PATCH /api/exploration/findings/{id}` | status / severity / name / vulnclass を変更（enum 検証、最低 1 つ必須） |
| `request_finding_retest` | `POST /api/exploration/findings/{id}/retests` | 再現性の再検査を開始 |
| `deepen_finding` | `POST /api/exploration/findings/{id}/deepen` | 指定方針で追加調査を起動 |

## 会話ツール（converse モード・5 個）

`ARTEX_MCP_MODE` に `converse` を含めたときだけ登録されます。メインエージェント（`mainagent` / `pentest` など）との対話チャットを参照・駆動します。

| ツール | Artex API | 備考 |
|---|---|---|
| `list_conversations` / `get_conversation` | `GET /api/conversations`・`/{id}/messages` | 一覧と履歴（readOnly） |
| `start_conversation` | `POST /api/conversations` | `agent_key` 必須。会話を新規作成 |
| `send_conversation_message` | `POST /api/conversations/{id}/messages` | メッセージ投稿。**エージェントが実際に動き出す**。返信は `get_conversation(id)` でポーリング（`running` が false になれば完了） |
| `stop_conversation` | `POST /api/conversations/{id}/stop` | 実行中の生成を停止 |

> 補足: Artex の「side-question（곁질문/btw）」は人間が答える HITL ではなく**別の LLM が自動回答**する内部機構のため、MCP ツール化していません。

## 管理ツール（admin モード・9 個）

`ARTEX_MCP_MODE` に `admin` を含めたときだけ登録されます。運用系（test/retry/activate/bind）に加え、チャネル・LLM プロファイル・カスタムツールの**作成/更新**を含みます。

| ツール | Artex API | 備考 |
|---|---|---|
| `test_notify_channel` | `POST /api/notify/channels/{id}/test` | 既存チャネルにテスト通知 |
| `retry_delivery` | `POST /api/notify/deliveries/{id}/retry` | 失敗した配信を再送 |
| `set_active_llm_profile` | `POST /api/llm/profiles/active` | 既存プロファイルをアクティブ化 |
| `test_llm` | `POST /api/llm/test` | 保存プロファイルの接続確認（保存キーを再利用し、鍵は渡さない） |
| `set_task_llm` | `PUT /api/tasks/{id}/llm` | タスクに既存プロファイルを割り当て |
| `add_notify_channel` / `update_notify_channel` | `POST`・`PATCH /api/notify/channels[/{id}]` | チャネル作成・更新。config 内のシークレットは Artex がマスク保存・マスク返却 |
| `add_llm_profile` | `POST /api/llm/profiles` | OpenAI 互換プロファイル作成。`api_key` は保存されるが全文は返らない |
| `add_custom_tool` | `POST /api/tools/custom` | command/script/http/shell のカスタムツール登録 |

> シークレットの扱い: `api_key` やトークンは**入力時のみ平文**で渡し、Artex が保存・返却時にマスクします（`set_setting` と同方針）。URL は Artex 側の SSRF ガードによりローカル/リンクローカル宛が拒否されます。カスタムツール/LLM プロファイル/チャネル/会話の**削除**は破壊的ゲート側（`delete_custom_tool` など）で提供します。

## 破壊的ツール（二重ゲート・8 個）

`ARTEX_ALLOW_DESTRUCTIVE=1`（1 つめのゲート）で登録され、さらに各ツールの `confirm` 引数が対象と一致したときだけ実行されます（2 つめのゲート）。モードとは独立で、取り消しできません。

| ツール | Artex API | `confirm` に渡す値 |
|---|---|---|
| `delete_task` | `DELETE /api/tasks/{id}` | タスク id |
| `delete_finding` | `DELETE /api/exploration/findings/{id}` | finding id（通常は `update_finding` で false_positive 等にする方が無難） |
| `delete_llm_records` | `DELETE /api/llm/records?task={id}` | タスク id |
| `delete_all_traffic` | `DELETE /api/traffic/all` | 完全一致の語句 `DELETE ALL TRAFFIC` |
| `delete_conversation` | `DELETE /api/conversations/{id}` | 会話 id |
| `delete_notify_channel` | `DELETE /api/notify/channels/{id}` | チャネル id |
| `delete_llm_profile` | `DELETE /api/llm/profiles/{id}` | プロファイル id |
| `delete_custom_tool` | `DELETE /api/tools/custom/{key}` | ツール key |

いずれも `destructiveHint` 付きで、対応クライアントは実行前に警告できます。タスク/Finding の削除以外（GC・自己更新・企業/エージェント/カスタムツールの削除）は未実装です。

## MCP リソース / プロンプト

ツールとは別に、対応クライアント（Claude、Kiro など）向けに MCP リソースとプロンプトを提供します。モード不要・常時有効で、副作用はありません。対応しないクライアント（pi 等）は無視します。

**リソース（4）** — URI で添付・引用できる読み取りデータ:

| URI | 内容 |
|---|---|
| `artex://report` | エンゲージメントレポート（Markdown） |
| `artex://findings` | Finding 一覧（JSON、evidence/report は省略） |
| `artex://findings/{id}` | 単一 Finding の全文（テンプレート） |
| `artex://tasks` | タスク一覧（JSON） |

**プロンプト（3）** — 定型ワークフローのテンプレート（副作用なし・ツール名を参照）:

| 名前 | 用途 |
|---|---|
| `triage_findings` | Finding を順に確認し status を設定（引数 `task` 任意） |
| `summarize_report` | レポートを読んで要約 |
| `investigate_finding` | 単一 Finding を深掘り評価（引数 `id` 必須） |

## 出力の調整

- 一覧系は大きなフィールドを省き、要約などを短縮します。詳細は `get_*` 系で取得します。
- 長い文字列は `...[truncated: showing N of M chars]` を付けて切り詰めます。
- 結果全体は `ARTEX_MAX_CHARS` で上限をかけます。

## ナビゲーション補助（小さなモデル向け）

次に何をどの順で呼ぶかで迷いやすい小さな LLM 向けに、多くの結果へ案内を添えています。

- `_hint`: 次に呼ぶべきツールを文章で示します。
- `_next`: 同じ内容を `[{ "tool": ..., "arg": {...} }]` の形で持ちます（pi の Codemode のように、コードでツール呼び出しを組み立てるクライアント向け）。具体 ID を埋め、ID が取れないときはその項目を落とすので、無効な呼び出しは示しません。

ID は種類ごとに別です。`list_findings` が返す **finding record id** と、`get_finding_lineage` の中に出てくる **探索ノード ID** は別物で、`get_finding` には前者を渡します。

## Artex API との差分（補正しているところ）

- `get_task`: Artex の `GET /api/tasks/{id}` は findings / tokens / goal 進捗を 0 で返すため、一覧エンドポイントの集計値を補完して返します。
- `list_activity`: 既定セッション `main` は自律タスクでは空になるため、セッション未指定で `main` が空のときは `plan`（プランナー）へフォールバックします。

## セキュリティ上の注意

- Artex のユーザーは管理者 1 アカウントのみのため、このツールには管理者パスワードを渡します。「読み取り専用」はこのツール側で守っている制限です。
- トークンはメモリ上にだけ保持し、ディスクには書きません。401 を受けたときは 1 回だけ再ログインします。
- Finding や通信ログには対象システムの内容（攻撃者が仕込んだ文字列を含みうる）が入ります。AI に渡すデータとして扱ってください。

## 構成

```
cmd/artex-mcp/     エントリポイント（stdio、-check、-version）
internal/config/   環境変数の読み込み
internal/client/   Artex REST クライアント（ログイン・再ログイン・エラー整形）
internal/shape/    AI 向けの出力整形（切り詰め・項目選択）
internal/tools/    MCP ツール定義（register.go でモード別に登録）
```
