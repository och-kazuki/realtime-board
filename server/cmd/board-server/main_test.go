package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/och-kazuki/realtime-board/server/internal/protocol"
)

func TestParseFlagsDefaults(t *testing.T) {
	cfg, err := parseFlags(nil)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if cfg.addr != "127.0.0.1:8080" {
		t.Fatalf("addr = %q", cfg.addr)
	}
	if want := []string{"localhost:5173", "127.0.0.1:5173"}; !slices.Equal(cfg.allowedOrigins, want) {
		t.Fatalf("allowedOrigins = %q, want %q", cfg.allowedOrigins, want)
	}
}

func TestParseFlagsTrimsSpacesAndSkipsEmptyOrigins(t *testing.T) {
	cfg, err := parseFlags([]string{"-addr", "127.0.0.1:9000", "-allowed-origins", " example.com:443 , ,localhost:3000,"})
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if cfg.addr != "127.0.0.1:9000" {
		t.Fatalf("addr = %q", cfg.addr)
	}
	if want := []string{"example.com:443", "localhost:3000"}; !slices.Equal(cfg.allowedOrigins, want) {
		t.Fatalf("allowedOrigins = %q, want %q", cfg.allowedOrigins, want)
	}
}

func TestParseFlagsRejectsUnknownArguments(t *testing.T) {
	for _, args := range [][]string{{"-port", "8080"}, {"extra"}} {
		if _, err := parseFlags(args); err == nil {
			t.Fatalf("%q を受け付けた", args)
		}
	}
}

// /ws で WebSocket の接続を受け付け、止める合図で接続をコード 1013 で閉じてから返る
func TestServeAcceptsWebSocketAndClosesConnectionsOnStop(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	served := make(chan error, 1)
	go func() {
		served <- serve(ctx, listener, []string{"localhost:5173"}, slog.New(slog.DiscardHandler))
	}()
	baseURL := "http://" + listener.Addr().String()

	dialCtx, cancelDial := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelDial()
	conn, _, err := websocket.Dial(dialCtx, "ws://"+listener.Addr().String()+"/ws", &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": {"http://localhost:5173"}},
	})
	if err != nil {
		t.Fatalf("つなげない: %v", err)
	}
	defer conn.CloseNow()
	_, snapshot, err := conn.Read(dialCtx)
	if err != nil || string(snapshot) != string(protocol.EncodeSnapshot(nil)) {
		t.Fatalf("最初のメッセージ = %s（err = %v）, want snapshot", snapshot, err)
	}

	resp, err := http.Get(baseURL + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("/ への応答 = %d, want 404", resp.StatusCode)
	}

	stop()

	for {
		_, _, err := conn.Read(dialCtx)
		if err == nil {
			continue // presence は読み飛ばす
		}
		if got := websocket.CloseStatus(err); got != websocket.StatusTryAgainLater {
			t.Fatalf("閉じたときのコード = %v, want %v（err = %v）", got, websocket.StatusTryAgainLater, err)
		}
		break
	}
	select {
	case err := <-served:
		if err != nil {
			t.Fatalf("serve の err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("止める合図のあと serve が返らない")
	}
}
