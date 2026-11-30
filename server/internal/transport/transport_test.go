package transport

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/och-kazuki/realtime-board/server/internal/board"
	"github.com/och-kazuki/realtime-board/server/internal/hub"
	"github.com/och-kazuki/realtime-board/server/internal/protocol"
)

const (
	allowedOrigin = "http://localhost:5173"
	noteID        = "11111111-1111-4111-8111-111111111111"
)

type testServer struct {
	url     string
	stopHub context.CancelFunc
}

// startServer は、Hub と、それにつないだ Handler を httptest のサーバーで動かす。
func startServer(t *testing.T) *testServer {
	t.Helper()
	logger := slog.New(slog.DiscardHandler)
	h := hub.New(logger)
	ctx, cancel := context.WithCancel(context.Background())
	hubDone := make(chan struct{})
	go func() {
		h.Run(ctx)
		close(hubDone)
	}()
	server := httptest.NewServer(NewHandler(h, []string{"localhost:5173"}, logger))
	t.Cleanup(func() {
		cancel()
		<-hubDone
		server.Close()
	})
	return &testServer{url: "ws" + strings.TrimPrefix(server.URL, "http"), stopHub: cancel}
}

func dial(t *testing.T, s *testServer, origin string) *websocket.Conn {
	t.Helper()
	conn, _, err := dialWithOrigin(s, origin)
	if err != nil {
		t.Fatalf("つなげない: %v", err)
	}
	t.Cleanup(func() { conn.CloseNow() })
	return conn
}

func dialWithOrigin(s *testServer, origin string) (*websocket.Conn, *http.Response, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	header := http.Header{}
	if origin != "" {
		header.Set("Origin", origin)
	}
	return websocket.Dial(ctx, s.url, &websocket.DialOptions{HTTPHeader: header})
}

func read(t *testing.T, conn *websocket.Conn) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, data, err := conn.Read(ctx)
	return string(data), err
}

func assertReceived(t *testing.T, conn *websocket.Conn, want ...[]byte) {
	t.Helper()
	for i, w := range want {
		got, err := read(t, conn)
		if err != nil {
			t.Fatalf("%d 番目のメッセージを読めない: %v", i+1, err)
		}
		if got != string(w) {
			t.Fatalf("%d 番目のメッセージが違う\n got  %s\n want %s", i+1, got, w)
		}
	}
}

func send(t *testing.T, conn *websocket.Conn, messageType websocket.MessageType, data string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := conn.Write(ctx, messageType, []byte(data)); err != nil {
		t.Fatalf("送れない: %v", err)
	}
}

// サーバーが接続を閉じるまで読み、閉じたときのコードを確かめる
func assertClosedWith(t *testing.T, conn *websocket.Conn, want websocket.StatusCode) {
	t.Helper()
	for {
		message, err := read(t, conn)
		if err == nil {
			// 閉じる前に届いた presence などは読み飛ばす
			t.Logf("閉じる前に届いたメッセージ: %s", message)
			continue
		}
		if got := websocket.CloseStatus(err); got != want {
			t.Fatalf("閉じたときのコード = %v, want %v（err = %v）", got, want, err)
		}
		return
	}
}

func TestAcceptsAllowedOriginAndSendsSnapshot(t *testing.T) {
	s := startServer(t)
	conn := dial(t, s, allowedOrigin)
	assertReceived(t, conn, protocol.EncodeSnapshot(nil), protocol.EncodePresence(1))
}

// ブラウザで開いたほかのサイトのページからの接続は断る（M2-AC-11）
func TestRejectsOtherOrigins(t *testing.T) {
	s := startServer(t)
	for _, origin := range []string{
		"http://evil.example",
		"http://localhost:3000",
		"null", // ファイルを直接開いたページや sandbox の iframe
	} {
		t.Run(origin, func(t *testing.T) {
			conn, resp, err := dialWithOrigin(s, origin)
			if err == nil {
				conn.CloseNow()
				t.Fatal("ほかのサイトからの接続を受け付けた")
			}
			if resp == nil || resp.StatusCode != http.StatusForbidden {
				t.Fatalf("応答 = %v, want 403（err = %v）", resp, err)
			}
		})
	}
}

// ブラウザは必ず Origin を付けるので、Origin のない要求はブラウザ以外のプログラムから届く。
// coder/websocket はこれを確かめずに受け付ける。
func TestAcceptsRequestWithoutOrigin(t *testing.T) {
	s := startServer(t)
	conn := dial(t, s, "")
	assertReceived(t, conn, protocol.EncodeSnapshot(nil), protocol.EncodePresence(1))
}

// 1つの画面の操作が、つないでいるすべての画面に届く（M2-AC-02）
func TestOperationIsSentToAllConnections(t *testing.T) {
	s := startServer(t)
	a := dial(t, s, allowedOrigin)
	assertReceived(t, a, protocol.EncodeSnapshot(nil), protocol.EncodePresence(1))
	b := dial(t, s, allowedOrigin)
	assertReceived(t, b, protocol.EncodeSnapshot(nil), protocol.EncodePresence(2))
	assertReceived(t, a, protocol.EncodePresence(2))

	send(t, a, websocket.MessageText, `{"type":"note.create","requestId":"r1","id":"`+noteID+`","x":10,"y":20}`)

	want := protocol.EncodeNoteCreated("r1", board.Note{ID: noteID, X: 10, Y: 20})
	assertReceived(t, a, want)
	assertReceived(t, b, want)
}

// 形の壊れたメッセージには error を返さず、コード 1008 で接続を閉じる（M2-AC-10）
func TestClosesConnectionOnMalformedMessage(t *testing.T) {
	tests := []struct {
		name        string
		messageType websocket.MessageType
		data        string
	}{
		{"JSON でない", websocket.MessageText, `note.create`},
		{"知らない type", websocket.MessageText, `{"type":"note.archive","requestId":"r","id":"n"}`},
		{"位置が文字列", websocket.MessageText, `{"type":"note.move","requestId":"r","id":"n","x":"10","y":20}`},
		{"テキストでないメッセージ", websocket.MessageBinary, `{"type":"note.delete","requestId":"r","id":"n"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := startServer(t)
			conn := dial(t, s, allowedOrigin)
			assertReceived(t, conn, protocol.EncodeSnapshot(nil), protocol.EncodePresence(1))

			send(t, conn, tt.messageType, tt.data)

			assertClosedWith(t, conn, websocket.StatusPolicyViolation)
		})
	}
}

// 値が決まりに合わないだけのメッセージには、接続を切らずに error を返す
func TestKeepsConnectionOnInvalidOperation(t *testing.T) {
	s := startServer(t)
	conn := dial(t, s, allowedOrigin)
	assertReceived(t, conn, protocol.EncodeSnapshot(nil), protocol.EncodePresence(1))

	send(t, conn, websocket.MessageText, `{"type":"note.create","requestId":"r1","id":"`+noteID+`","x":10.5,"y":20}`)
	send(t, conn, websocket.MessageText, `{"type":"note.create","requestId":"r2","id":"`+noteID+`","x":10,"y":20}`)

	message, err := read(t, conn)
	if err != nil || !strings.Contains(message, `"type":"error"`) || !strings.Contains(message, `"requestId":"r1"`) {
		t.Fatalf("r1 の error が届かない: %s（err = %v）", message, err)
	}
	assertReceived(t, conn, protocol.EncodeNoteCreated("r2", board.Note{ID: noteID, X: 10, Y: 20}))
}

// 4096 バイトまでのメッセージは受け付け、超えたらコード 1009 で接続を閉じる（M2-AC-11）
func TestMessageSizeLimit(t *testing.T) {
	// 知らない項目で長さを合わせた、ちょうど n バイトの追加の操作
	createOfSize := func(n int) string {
		prefix := `{"type":"note.create","requestId":"r1","id":"` + noteID + `","x":10,"y":20,"padding":"`
		suffix := `"}`
		return prefix + strings.Repeat("a", n-len(prefix)-len(suffix)) + suffix
	}

	t.Run("ちょうど上限の大きさは受け付ける", func(t *testing.T) {
		s := startServer(t)
		conn := dial(t, s, allowedOrigin)
		assertReceived(t, conn, protocol.EncodeSnapshot(nil), protocol.EncodePresence(1))

		send(t, conn, websocket.MessageText, createOfSize(maxMessageBytes))

		assertReceived(t, conn, protocol.EncodeNoteCreated("r1", board.Note{ID: noteID, X: 10, Y: 20}))
	})
	t.Run("上限を1バイト超えたら閉じる", func(t *testing.T) {
		s := startServer(t)
		conn := dial(t, s, allowedOrigin)
		assertReceived(t, conn, protocol.EncodeSnapshot(nil), protocol.EncodePresence(1))

		send(t, conn, websocket.MessageText, createOfSize(maxMessageBytes+1))

		assertClosedWith(t, conn, websocket.StatusMessageTooBig)
	})
}

// サーバーを止めると、コード 1013 で接続を閉じる
func TestClosesConnectionWhenHubStops(t *testing.T) {
	s := startServer(t)
	conn := dial(t, s, allowedOrigin)
	assertReceived(t, conn, protocol.EncodeSnapshot(nil), protocol.EncodePresence(1))

	s.stopHub()

	assertClosedWith(t, conn, websocket.StatusTryAgainLater)
}

// 接続がどう終わっても、その接続のために動いていた goroutine がすべて終わる（M2-AC-13）
func TestGoroutinesEndAfterConnectionEnds(t *testing.T) {
	endings := []struct {
		name string
		end  func(t *testing.T, s *testServer, conn *websocket.Conn)
	}{
		{"画面が閉じる", func(t *testing.T, s *testServer, conn *websocket.Conn) {
			conn.Close(websocket.StatusNormalClosure, "")
		}},
		{"画面が閉じずに切れる", func(t *testing.T, s *testServer, conn *websocket.Conn) {
			conn.CloseNow()
		}},
		{"形の壊れたメッセージ", func(t *testing.T, s *testServer, conn *websocket.Conn) {
			send(t, conn, websocket.MessageText, `not json`)
			assertClosedWith(t, conn, websocket.StatusPolicyViolation)
		}},
		{"大きすぎるメッセージ", func(t *testing.T, s *testServer, conn *websocket.Conn) {
			send(t, conn, websocket.MessageText, strings.Repeat("a", maxMessageBytes+1))
			assertClosedWith(t, conn, websocket.StatusMessageTooBig)
		}},
		{"サーバーを止める", func(t *testing.T, s *testServer, conn *websocket.Conn) {
			s.stopHub()
			assertClosedWith(t, conn, websocket.StatusTryAgainLater)
		}},
	}
	for _, ending := range endings {
		t.Run(ending.name, func(t *testing.T) {
			s := startServer(t)
			before := runtime.NumGoroutine()

			conn := dial(t, s, allowedOrigin)
			assertReceived(t, conn, protocol.EncodeSnapshot(nil), protocol.EncodePresence(1))
			ending.end(t, s, conn)
			conn.CloseNow()

			// 後始末は別の goroutine で進むので、すぐには戻らない。少し待ちながら確かめる
			if err := waitForGoroutines(before, 5*time.Second); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func waitForGoroutines(want int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		got := runtime.NumGoroutine()
		if got <= want {
			return nil
		}
		if time.Now().After(deadline) {
			stacks := make([]byte, 1<<16)
			n := runtime.Stack(stacks, true)
			return fmt.Errorf("goroutine の数が、接続する前の %d 個に戻らない（今は %d 個）\n%s", want, got, stacks[:n])
		}
		time.Sleep(10 * time.Millisecond)
	}
}
