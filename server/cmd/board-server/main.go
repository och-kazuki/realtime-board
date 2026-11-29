// board-server は、ボードを1つだけ持つ WebSocket のサーバー。付箋はメモリに持ち、止めると消える。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/och-kazuki/realtime-board/server/internal/hub"
	"github.com/och-kazuki/realtime-board/server/internal/transport"
)

type config struct {
	addr           string
	allowedOrigins []string
}

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// 1回目の合図で止め始めたら、合図の受け取りをやめる。止めるのが長引いても、2回目の Ctrl+C で
	// すぐに終われるようにするため。
	context.AfterFunc(ctx, stop)

	if err := run(ctx, os.Args[1:], logger); err != nil {
		logger.Error("サーバーを動かせませんでした", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, logger *slog.Logger) error {
	cfg, err := parseFlags(args)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", cfg.addr)
	if err != nil {
		return err
	}
	return serve(ctx, listener, cfg.allowedOrigins, logger)
}

func parseFlags(args []string) (config, error) {
	flags := flag.NewFlagSet("board-server", flag.ContinueOnError)
	// 127.0.0.1 で待ち受け、ほかのパソコンからつなげないようにする
	addr := flags.String("addr", "127.0.0.1:8080", "待ち受けるアドレス")
	allowedOrigins := flags.String("allowed-origins", "localhost:5173,127.0.0.1:5173",
		"接続を許可するページの Origin のホストとポート（, で区切る）")
	if err := flags.Parse(args); err != nil {
		return config{}, err
	}
	if flags.NArg() > 0 {
		return config{}, fmt.Errorf("知らない引数があります: %q", flags.Args())
	}
	return config{addr: *addr, allowedOrigins: splitOrigins(*allowedOrigins)}, nil
}

// "localhost:5173, 127.0.0.1:5173" のように , のあとに空白を入れても読めるようにする
func splitOrigins(s string) []string {
	var origins []string
	for origin := range strings.SplitSeq(s, ",") {
		if origin = strings.TrimSpace(origin); origin != "" {
			origins = append(origins, origin)
		}
	}
	return origins
}

// serve は、ctx が取り消されるまで listener で接続を受け付ける。取り消されたら、すべての接続を閉じて、
// 接続ごとの goroutine が終わるのを待ってから返る。
func serve(ctx context.Context, listener net.Listener, allowedOrigins []string, logger *slog.Logger) error {
	// Hub の context を ctx から作らないのは、止める順番を下でこの関数が決めるため
	hubCtx, stopHub := context.WithCancel(context.Background())
	defer stopHub()
	h := hub.New(logger)
	hubDone := make(chan struct{})
	go func() {
		h.Run(hubCtx)
		close(hubDone)
	}()

	// http.Server.Shutdown は、WebSocket にした（Hijack した）接続の終わりを待たない。
	// 接続ごとの goroutine が終わるのを待つために、ここで数える。
	var connections sync.WaitGroup
	wsHandler := transport.NewHandler(h, allowedOrigins, logger)
	mux := http.NewServeMux()
	mux.Handle("GET /ws", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connections.Add(1)
		defer connections.Done()
		wsHandler.ServeHTTP(w, r)
	}))
	server := &http.Server{
		Handler: mux,
		// 要求のヘッダーをゆっくり送り続けて、接続を占め続けることができないようにする
		ReadHeaderTimeout: 10 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- server.Serve(listener)
	}()
	logger.Info("待ち受けを始めました", "addr", listener.Addr().String(), "allowedOrigins", allowedOrigins)

	var err error
	select {
	case err = <-serveErr:
	case <-ctx.Done():
		logger.Info("止める合図を受け取りました")
	}

	// 新しい接続を受け付けるのをやめてから Hub を止める。Hub がすべての送信待ちを閉じると、
	// 書き込みの goroutine がコード 1013 で接続を閉じ、読み取りの goroutine も終わる。
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if shutdownErr := server.Shutdown(shutdownCtx); shutdownErr != nil {
		logger.Warn("HTTP のサーバーを止めきれませんでした", "error", shutdownErr)
	}
	stopHub()
	<-hubDone
	// 時間の上限は付けない。接続を閉じる処理は coder/websocket が合わせて10秒ほどで打ち切るので、
	// 相手が応答しなくても、ここで待ち続けることはない。
	// Wait は Shutdown が返ってから呼ぶ。Shutdown は WebSocket にする前の要求の処理が終わるのを待つので、
	// そのあとに Add が呼ばれることはない（WaitGroup は、Wait と同時に数が0から増えると正しく待てない）。
	connections.Wait()
	logger.Info("止まりました")

	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
