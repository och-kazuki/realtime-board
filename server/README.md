# ボードのサーバー

画面と WebSocket でつながり、付箋の操作を受け付けて、ボードを開いている全員に配る Go のサーバーです。ボードは1つで、付箋はメモリに持ちます。サーバーを止めると付箋は消えます。

設計は [docs/features/board-server.md](../docs/features/board-server.md)、画面とやり取りするメッセージの形は [docs/interfaces/messages.md](../docs/interfaces/messages.md) にあります。

## 必要なもの

- Go 1.27 以上

Go を入れていなければ、[nix](https://nixos.org/) で一時的に使えます。下のコマンドの `go` を `nix shell nixpkgs#go -c go` に置き換えて実行します。

## 起動する

```bash
cd server
go run ./cmd/board-server
```

`127.0.0.1:8080` で待ち受け、`/ws` で WebSocket の接続を受け付けます。ほかのパソコンからはつなげません。画面とつないで動かす手順は [web/README.md](../web/README.md) にあります。

| 設定 | 初期値 | 内容 |
|---|---|---|
| `-addr` | `127.0.0.1:8080` | 待ち受けるアドレス |
| `-allowed-origins` | `localhost:5173,127.0.0.1:5173` | 接続を許可するページの Origin のホストとポート。`,` で区切る。初期値は画面の開発サーバー |

```bash
go run ./cmd/board-server -addr 127.0.0.1:9000 -allowed-origins localhost:5173
```

待ち受けるアドレスを変えたときは、画面の開発サーバーの中継先（`web/vite.config.ts` の `server.proxy`）も合わせます。

接続したときと切れたときに、そのときの接続の数をログに出します。

Ctrl+C で止めます。開いている接続をすべてコード 1013 で閉じ、接続ごとの goroutine が終わってから止まります。止まるのを待たずに終わらせたいときは、もう一度 Ctrl+C を押します。

## テストする

```bash
cd server
go test -race ./...
```

`-race` を付けると、データ競合を見つけたときにテストが失敗します（M2 の受け入れ条件 M2-AC-14）。

コミットの前に、書式と、よくある誤りも確かめます。

```bash
gofmt -l .
go vet ./...
```

`gofmt -l .` は、書式が整っていないファイルの名前を表示します。何も表示されなければ整っています。

## コードの置き場所

| 場所 | 役割 |
|---|---|
| `cmd/board-server` | 設定を読み、Hub と HTTP のサーバーを動かし、止める |
| `internal/board` | 付箋の一覧を持ち、操作を確かめて反映する |
| `internal/protocol` | メッセージの形と、JSON との変換 |
| `internal/hub` | ボードの状態と接続の一覧を1つの goroutine で持ち、操作を1つずつ処理して全員に配る |
| `internal/transport` | WebSocket の接続を受け付け、メッセージを読み書きする |
