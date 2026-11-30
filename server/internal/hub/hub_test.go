package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/och-kazuki/realtime-board/server/internal/board"
	"github.com/och-kazuki/realtime-board/server/internal/protocol"
)

const (
	idA = "11111111-1111-4111-8111-111111111111"
	idB = "22222222-2222-4222-8222-222222222222"
	idC = "33333333-3333-4333-8333-333333333333"
	idD = "44444444-4444-4444-8444-444444444444"
)

// テストはすべて synctest.Test の中で動かす。synctest.Wait は、Hub の goroutine が channel を待つ状態に
// なるまで（届いたものをすべて処理し終えるまで）待つので、時間を決めて待たずに送信待ちの中身を確かめられる。
// また、synctest.Test は中で動かした goroutine が終わるのを待つので、Run が終わらなければテストが失敗する。

// startHub は Hub を動かす。t.Context はテストの関数が終わると取り消されるので、Hub もそこで止まる。
func startHub(t *testing.T) *Hub {
	t.Helper()
	h := New(slog.New(slog.DiscardHandler))
	go h.Run(t.Context())
	return h
}

func register(t *testing.T, h *Hub) *Client {
	t.Helper()
	c, ok := h.Register()
	if !ok {
		t.Fatal("Hub が止まっていて登録できない")
	}
	return c
}

// 送信待ちにたまっているメッセージを取り出す。closed は、送信待ちが閉じられていたか。
func takeQueued(c *Client) (messages []string, closed bool) {
	for {
		select {
		case m, ok := <-c.Outbox():
			if !ok {
				return messages, true
			}
			messages = append(messages, string(m))
		default:
			return messages, false
		}
	}
}

// assertReceived は、Hub が処理を終えるのを待ち、送信待ちにたまっているメッセージが want と同じかを確かめる。
func assertReceived(t *testing.T, c *Client, want ...[]byte) {
	t.Helper()
	synctest.Wait()
	got, closed := takeQueued(c)
	if closed {
		t.Fatalf("送信待ちが閉じられた（受け取ったメッセージ %q）", got)
	}
	wantStrings := make([]string, len(want))
	for i, w := range want {
		wantStrings[i] = string(w)
	}
	if !slices.Equal(got, wantStrings) {
		t.Fatalf("受け取ったメッセージが違う\n got  %q\n want %q", got, wantStrings)
	}
}

func assertDetached(t *testing.T, c *Client) {
	t.Helper()
	synctest.Wait()
	if _, closed := takeQueued(c); !closed {
		t.Fatal("送信待ちが閉じられていない")
	}
}

func TestRegisterSendsSnapshotThenPresenceToAll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startHub(t)

		a := register(t, h)
		assertReceived(t, a, protocol.EncodeSnapshot(nil), protocol.EncodePresence(1))

		b := register(t, h)
		assertReceived(t, b, protocol.EncodeSnapshot(nil), protocol.EncodePresence(2))
		assertReceived(t, a, protocol.EncodePresence(2))
	})
}

// あとから開いた画面のスナップショットが、前から開いている画面が受け取った操作と同じ一覧になる（M2-AC-01）
func TestSnapshotHasNotesInStackingOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startHub(t)
		a := register(t, h)
		h.Submit(a, protocol.CreateNote{RequestID: "r1", NoteID: idA, X: 10, Y: 20})
		h.Submit(a, protocol.CreateNote{RequestID: "r2", NoteID: idB, X: 30, Y: 40})
		h.Submit(a, protocol.UpdateNoteText{RequestID: "r3", NoteID: idA, Text: "上"})

		b := register(t, h)

		assertReceived(t, b,
			protocol.EncodeSnapshot([]board.Note{
				{ID: idB, X: 30, Y: 40},
				{ID: idA, Text: "上", X: 10, Y: 20},
			}),
			protocol.EncodePresence(2),
		)
	})
}

func TestAcceptedOperationsAreSentToAll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startHub(t)
		a := register(t, h)
		b := register(t, h)
		synctest.Wait()
		takeQueued(a)
		takeQueued(b)

		h.Submit(a, protocol.CreateNote{RequestID: "r1", NoteID: idA, X: 10, Y: 20})
		h.Submit(b, protocol.MoveNote{RequestID: "r2", NoteID: idA, X: 30, Y: 40})
		h.Submit(a, protocol.UpdateNoteText{RequestID: "r3", NoteID: idA, Text: "買い物"})
		h.Submit(b, protocol.DeleteNote{RequestID: "r4", NoteID: idA})

		want := [][]byte{
			protocol.EncodeNoteCreated("r1", board.Note{ID: idA, X: 10, Y: 20}),
			protocol.EncodeNoteMoved("r2", board.Note{ID: idA, X: 30, Y: 40}),
			protocol.EncodeNoteTextUpdated("r3", board.Note{ID: idA, Text: "買い物", X: 30, Y: 40}),
			protocol.EncodeNoteDeleted("r4", idA),
		}
		assertReceived(t, a, want...)
		assertReceived(t, b, want...)
	})
}

// 複数の画面から同時に操作しても、全員に同じ順番で配る（M2-AC-06）
func TestConcurrentOperationsAreSentToAllInSameOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startHub(t)
		clients := []*Client{register(t, h), register(t, h), register(t, h)}
		synctest.Wait()
		for _, c := range clients {
			takeQueued(c)
		}

		// 3つの画面が、同じ付箋の移動と、自分の付箋の追加を同時に送る
		h.Submit(clients[0], protocol.CreateNote{RequestID: "shared", NoteID: idA, X: 0, Y: 0})
		ownIDs := []string{idB, idC, idD}
		var wg sync.WaitGroup
		for i, c := range clients {
			wg.Go(func() {
				h.Submit(c, protocol.CreateNote{RequestID: "create" + ownIDs[i], NoteID: ownIDs[i], X: 1, Y: 1})
				h.Submit(c, protocol.MoveNote{RequestID: "move" + ownIDs[i], NoteID: idA, X: float64(i), Y: float64(i)})
			})
		}
		wg.Wait()
		synctest.Wait()

		first, _ := takeQueued(clients[0])
		// 最初の追加と、3つの画面のそれぞれ2つの操作
		if len(first) != 1+len(clients)*2 {
			t.Fatalf("受け取ったメッセージの数 = %d, want %d\n%q", len(first), 1+len(clients)*2, first)
		}
		for _, c := range clients[1:] {
			got, _ := takeQueued(c)
			if !slices.Equal(got, first) {
				t.Fatalf("画面によって順番が違う\n got  %q\n want %q", got, first)
			}
		}
	})
}

// 受け付けなかった操作の error は、送った画面にだけ届き、ボードも変わらない（M2-AC-10）
func TestRejectedOperationSendsErrorOnlyToSender(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startHub(t)
		a := register(t, h)
		b := register(t, h)
		synctest.Wait()
		takeQueued(a)
		takeQueued(b)

		h.Submit(a, protocol.MoveNote{RequestID: "r1", NoteID: idA, X: 10, Y: 20})
		h.Submit(a, protocol.CreateNote{RequestID: "r2", NoteID: "not-a-uuid", X: 10, Y: 20})
		synctest.Wait()

		got, _ := takeQueued(a)
		// message は調べるときのための説明なので、確かめない
		want := []errorMessage{
			{Type: "error", RequestID: "r1", Code: "not_found"},
			{Type: "error", RequestID: "r2", Code: "invalid"},
		}
		if len(got) != len(want) {
			t.Fatalf("送った画面が受け取ったメッセージ = %q, want %d 個の error", got, len(want))
		}
		for i, m := range got {
			var e errorMessage
			if err := json.Unmarshal([]byte(m), &e); err != nil {
				t.Fatalf("JSON として読めない: %v", err)
			}
			if e != want[i] {
				t.Fatalf("%d 番目の error = %+v, want %+v", i+1, e, want[i])
			}
		}
		assertReceived(t, b)

		c := register(t, h)
		assertReceived(t, c, protocol.EncodeSnapshot(nil), protocol.EncodePresence(3))
	})
}

type errorMessage struct {
	Type      string `json:"type"`
	RequestID string `json:"requestId"`
	Code      string `json:"code"`
}

func TestUnregisterClosesOutboxAndSendsPresenceToOthers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startHub(t)
		a := register(t, h)
		b := register(t, h)
		synctest.Wait()
		takeQueued(a)
		takeQueued(b)

		h.Unregister(b)

		assertDetached(t, b)
		assertReceived(t, a, protocol.EncodePresence(1))
	})
}

func TestUnregisterTwiceDoesNothingTheSecondTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startHub(t)
		a := register(t, h)
		b := register(t, h)
		h.Unregister(b)
		synctest.Wait()
		takeQueued(a)

		h.Unregister(b)

		assertReceived(t, a)
	})
}

func TestSubmitFromUnregisteredClientIsIgnored(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startHub(t)
		a := register(t, h)
		b := register(t, h)
		h.Unregister(b)
		synctest.Wait()
		takeQueued(a)

		h.Submit(b, protocol.CreateNote{RequestID: "r1", NoteID: idA, X: 10, Y: 20})

		assertReceived(t, a)
		c := register(t, h)
		assertReceived(t, c, protocol.EncodeSnapshot(nil), protocol.EncodePresence(2))
	})
}

// 送信待ちを読まない画面があっても、Hub は待たずにその画面を切り離し、ほかの画面へ配り続ける（M2-AC-12）
func TestClientNotReadingOutboxIsDetachedAndOthersKeepReceiving(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startHub(t)
		reading := register(t, h)
		notReading := register(t, h)
		synctest.Wait()
		takeQueued(reading)
		// notReading の送信待ちには snapshot と presence の2つがたまっている。あと outboxCapacity-2 個で満杯になる
		for i := range outboxCapacity - 2 {
			id := noteIDFor(i)
			h.Submit(reading, protocol.CreateNote{RequestID: id, NoteID: id, X: 0, Y: 0})
			assertReceived(t, reading, protocol.EncodeNoteCreated(id, board.Note{ID: id}))
		}

		h.Submit(reading, protocol.CreateNote{RequestID: "last", NoteID: idA, X: 0, Y: 0})

		assertReceived(t, reading,
			protocol.EncodeNoteCreated("last", board.Note{ID: idA}),
			protocol.EncodePresence(1),
		)
		assertDetached(t, notReading)
	})
}

// error を入れるときも Hub は待たず、送信待ちが満杯なら送った画面を切り離す
func TestSenderWithFullOutboxIsDetachedInsteadOfReceivingError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startHub(t)
		reading := register(t, h)
		notReading := register(t, h)
		synctest.Wait()
		takeQueued(reading)
		for i := range outboxCapacity - 2 {
			id := noteIDFor(i)
			h.Submit(reading, protocol.CreateNote{RequestID: id, NoteID: id, X: 0, Y: 0})
			synctest.Wait()
			takeQueued(reading)
		}

		h.Submit(notReading, protocol.DeleteNote{RequestID: "r1", NoteID: idA})

		assertDetached(t, notReading)
		assertReceived(t, reading, protocol.EncodePresence(1))
	})
}

func TestStoppingHubDetachesAllClients(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := New(slog.New(slog.DiscardHandler))
		ctx, cancel := context.WithCancel(context.Background())
		go h.Run(ctx)
		a := register(t, h)
		b := register(t, h)

		cancel()

		assertDetached(t, a)
		assertDetached(t, b)
	})
}

// Hub が止まったあとに呼んでも、誰も受け取らない channel に送ろうとして止まったままにならない
func TestCallsAfterHubStoppedReturnWithoutBlocking(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := New(slog.New(slog.DiscardHandler))
		ctx, cancel := context.WithCancel(context.Background())
		go h.Run(ctx)
		a := register(t, h)
		cancel()
		synctest.Wait()

		if _, ok := h.Register(); ok {
			t.Fatal("止まった Hub に登録できた")
		}
		h.Submit(a, protocol.DeleteNote{RequestID: "r1", NoteID: idA})
		h.Unregister(a)
	})
}

// 付箋ごとに違う UUID を作る
func noteIDFor(i int) string {
	return fmt.Sprintf("00000000-0000-4000-8000-%012d", i)
}
