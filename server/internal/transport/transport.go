// Package transport は、画面からの WebSocket の接続を受け付け、メッセージを読み書きする。
//
// 1つの接続につき、読み取りと書き込みの2つの goroutine を動かす。接続に書き込むのは書き込みの
// goroutine だけで、読み取りの goroutine と Hub は書き込まない。
package transport

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/coder/websocket"

	"github.com/och-kazuki/realtime-board/server/internal/hub"
	"github.com/och-kazuki/realtime-board/server/internal/protocol"
)

const (
	// 画面から届く1つのメッセージの上限。200字の文字を、1字6バイトのエスケープで書いても収まる大きさ。
	maxMessageBytes = 4096
	writeTimeout    = 5 * time.Second
)

// Handler は、WebSocket の接続を受け付けて Hub につなぐ http.Handler。
type Handler struct {
	hub            *hub.Hub
	allowedOrigins []string
	logger         *slog.Logger
}

// NewHandler の allowedOrigins は、接続を許可するページの Origin のホストとポート（"localhost:5173" など）。
//
// Origin を付けない要求（ブラウザ以外のプログラム）は、coder/websocket が確かめずに受け付ける。
// また、要求の Host と Origin のホストが同じなら、allowedOrigins になくても受け付ける。
func NewHandler(h *hub.Hub, allowedOrigins []string, logger *slog.Logger) *Handler {
	return &Handler{hub: h, allowedOrigins: allowedOrigins, logger: logger}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// InsecureSkipVerify は使わない。使うと Origin を確かめなくなり、ブラウザで開いたほかのサイトの
	// ページからもつなげてしまう。
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: h.allowedOrigins})
	if err != nil {
		// 断ったときの応答（Origin が違えば 403）は、Accept が書いている
		h.logger.Warn("接続を受け付けませんでした", "origin", r.Header.Get("Origin"), "error", err)
		return
	}
	// 上限を超えると、ライブラリが接続をコード 1009 で閉じ、Read が error を返す
	conn.SetReadLimit(maxMessageBytes)

	client, ok := h.hub.Register()
	if !ok {
		conn.Close(websocket.StatusTryAgainLater, "server is stopping")
		return
	}

	writerCtx, stopWriter := context.WithCancel(context.Background())
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		writeMessages(writerCtx, conn, client.Outbox())
	}()

	malformed := h.readOperations(conn, client)

	// 書き込みの goroutine を止めてから登録を取り消す。先に取り消すと、Hub が送信待ちを閉じ、
	// 書き込みの goroutine がコード 1013 で接続を閉じてしまい、形の壊れたメッセージに 1008 を返せない
	// ことがある（先に取り消す形で、形の壊れたメッセージのテストを -race 付きで1200回動かすと1回起きた）。
	stopWriter()
	<-writerDone
	h.hub.Unregister(client)

	if malformed != nil {
		h.logger.Warn("形の壊れたメッセージが届いたので接続を切ります", "error", malformed)
		conn.Close(websocket.StatusPolicyViolation, "malformed message")
		return
	}
	// 読み取りに失敗したときは、ほとんどの場合ライブラリがすでに接続を閉じている。閉じていなかったときに
	// 接続が残らないように閉じる（閉じたあとに呼んでも何もしない）。
	conn.CloseNow()
}

// readOperations は、届いたメッセージを操作に変えて Hub に渡し続ける。形の壊れたメッセージが届いたら、
// その理由を返す。読み取りに失敗したら（相手が閉じた、大きすぎる、書き込みの goroutine が閉じた）nil を返す。
func (h *Handler) readOperations(conn *websocket.Conn, client *hub.Client) (malformed error) {
	for {
		// 読み取りには時間の上限を付けない。画面は操作しなければ何も送らないので、待ち続けるのが正しい。
		// また、coder/websocket の Accept の説明は、Accept のあとに要求の Context を使わないよう求めている。
		messageType, data, err := conn.Read(context.Background())
		if err != nil {
			return nil
		}
		if messageType != websocket.MessageText {
			return errors.New("テキストでないメッセージが届きました")
		}
		op, err := protocol.DecodeOperation(data)
		if err != nil {
			return err
		}
		h.hub.Submit(client, op)
	}
}

// writeMessages は、送信待ちから取り出したメッセージを、届いた順に接続へ書き込む。
// ctx が取り消されるか、送信待ちが閉じられるか、書き込みに失敗すると終わる。
func writeMessages(ctx context.Context, conn *websocket.Conn, outbox <-chan []byte) {
	for {
		select {
		case <-ctx.Done():
			return
		case message, ok := <-outbox:
			if !ok {
				// Hub が切り離した（送信待ちがあふれた、またはサーバーを止める）。閉じると読み取りが
				// 失敗するので、読み取りの goroutine も終わる。
				conn.Close(websocket.StatusTryAgainLater, "disconnected by server")
				return
			}
			if err := writeWithTimeout(conn, message); err != nil {
				// 書き込めない接続を残すと、読み取りの goroutine が終わらない
				conn.CloseNow()
				return
			}
		}
	}
}

// 書き込みの context は ctx から作らない。ctx を取り消したときに書き込みの途中だと、ライブラリが
// 接続を閉じてしまい、読み取りの goroutine が送りたい 1008 のコードを送れなくなる。
func writeWithTimeout(conn *websocket.Conn, message []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()
	if err := conn.Write(ctx, websocket.MessageText, message); err != nil {
		return fmt.Errorf("メッセージを書き込めませんでした: %w", err)
	}
	return nil
}
