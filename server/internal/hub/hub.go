// Package hub は、ボードの状態と、ボードを開いている接続の一覧を1つの goroutine で持ち、
// 届いた操作を1つずつ反映して、結果を全員に配る。
//
// ボードの状態と接続の一覧を読み書きするのは Run を動かす goroutine だけで、ほかの goroutine は
// channel で頼むだけにする。mutex を使わずにデータ競合を防げ、操作の順番も Hub が1つに決める。
package hub

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/och-kazuki/realtime-board/server/internal/board"
	"github.com/och-kazuki/realtime-board/server/internal/protocol"
)

// 送信待ちにためられるメッセージの数。これを超えてたまった接続は、メッセージを受け取れていないと
// みなして切り離す。
const outboxCapacity = 32

// Client は、Hub から見た1つの接続。
type Client struct {
	outbox chan []byte
}

// Outbox は、この接続へ送るメッセージを送る順に取り出す channel を返す。Hub が接続を切り離すと閉じる。
//
// 取り出した []byte は、ほかの接続と同じものを共有している。全員に配るメッセージを JSON にするのを
// 1回で済ませるため。書き換えてはいけない。
func (c *Client) Outbox() <-chan []byte {
	return c.outbox
}

// 送信待ちに空きがなければ、待たずに false を返す。Hub が1つの遅い接続を待つと、
// ほかの全員への配信も止まるため。
func (c *Client) tryEnqueue(message []byte) bool {
	select {
	case c.outbox <- message:
		return true
	default:
		return false
	}
}

type submission struct {
	client    *Client
	operation protocol.Operation
}

type Hub struct {
	register    chan *Client
	unregister  chan *Client
	submissions chan submission
	// Run が終わると閉じる。Run が終わったあとに Register などを呼んでも、誰も受け取らない channel に
	// 送ろうとして止まったままにならないようにするため。
	stopped chan struct{}
	logger  *slog.Logger
}

func New(logger *slog.Logger) *Hub {
	return &Hub{
		register:    make(chan *Client),
		unregister:  make(chan *Client),
		submissions: make(chan submission),
		stopped:     make(chan struct{}),
		logger:      logger,
	}
}

// Run は、ctx が取り消されるまで、届いた登録、登録の取り消し、操作を1つずつ処理する。
// 取り消されたら、すべての接続を切り離して終わる。1つの Hub につき1回だけ呼ぶ。
func (h *Hub) Run(ctx context.Context) {
	defer close(h.stopped)

	// room を Run の中で作り、ほかの goroutine に渡さない。こうしておけば、ボードの状態と接続の一覧に
	// ほかの goroutine から触れられないことを、この関数を読むだけで確かめられる。
	r := newRoom(h.logger)
	for {
		select {
		case c := <-h.register:
			r.add(c)
		case c := <-h.unregister:
			r.remove(c)
		case s := <-h.submissions:
			r.apply(s.client, s.operation)
		case <-ctx.Done():
			r.detachAll()
			return
		}
		r.announcePresence()
	}
}

// Register は、新しい接続を Hub に加えて返す。加えた接続の送信待ちには、まずボードの中身（snapshot）が入る。
// Hub が止まっていたら false を返す。
func (h *Hub) Register() (*Client, bool) {
	c := &Client{outbox: make(chan []byte, outboxCapacity)}
	select {
	case h.register <- c:
		return c, true
	case <-h.stopped:
		return nil, false
	}
}

// Unregister は、接続を Hub から除く。Hub がすでに切り離した接続や、Hub が止まったあとに呼んでもよい。
func (h *Hub) Unregister(c *Client) {
	select {
	case h.unregister <- c:
	case <-h.stopped:
	}
}

// Submit は、接続から届いた操作を Hub に渡す。反映するのは Hub の goroutine で、結果はこの関数ではなく、
// 送信待ちに届く。Hub が切り離した接続からの操作は反映しない。
func (h *Hub) Submit(c *Client, op protocol.Operation) {
	select {
	case h.submissions <- submission{client: c, operation: op}:
	case <-h.stopped:
	}
}

// room は、ボードと、そのボードを開いている接続の一覧。Run の goroutine だけが使う。
type room struct {
	board   board.Board
	clients map[*Client]struct{}
	// 最後に presence で知らせた接続の数
	announcedCount int
	logger         *slog.Logger
}

func newRoom(logger *slog.Logger) *room {
	return &room{clients: make(map[*Client]struct{}), logger: logger}
}

func (r *room) add(c *Client) {
	r.clients[c] = struct{}{}
	r.logger.Info("接続しました", "connections", len(r.clients))
	// snapshot と、このあとに配る結果は同じ送信待ちに順に入るので、その間の操作を取りこぼさない
	r.sendTo(c, protocol.EncodeSnapshot(r.board.Notes()))
}

func (r *room) remove(c *Client) {
	if _, ok := r.clients[c]; !ok {
		return
	}
	r.detach(c)
	r.logger.Info("接続が切れました", "connections", len(r.clients))
}

func (r *room) apply(sender *Client, op protocol.Operation) {
	if _, ok := r.clients[sender]; !ok {
		return
	}
	switch op := op.(type) {
	case protocol.CreateNote:
		note, err := r.board.Create(op.NoteID, op.X, op.Y)
		if err != nil {
			r.reject(sender, op.RequestID, err)
			return
		}
		r.broadcast(protocol.EncodeNoteCreated(op.RequestID, note))

	case protocol.MoveNote:
		note, err := r.board.Move(op.NoteID, op.X, op.Y)
		if err != nil {
			r.reject(sender, op.RequestID, err)
			return
		}
		r.broadcast(protocol.EncodeNoteMoved(op.RequestID, note))

	case protocol.UpdateNoteText:
		note, err := r.board.UpdateText(op.NoteID, op.Text)
		if err != nil {
			r.reject(sender, op.RequestID, err)
			return
		}
		r.broadcast(protocol.EncodeNoteTextUpdated(op.RequestID, note))

	case protocol.DeleteNote:
		if err := r.board.Delete(op.NoteID); err != nil {
			r.reject(sender, op.RequestID, err)
			return
		}
		r.broadcast(protocol.EncodeNoteDeleted(op.RequestID, op.NoteID))

	default:
		// 操作の種類を足したのにここで扱い忘れると、画面は結果を待ち続ける。黙って無視せず、すぐ気づけるようにする
		panic(fmt.Sprintf("扱い方を決めていない操作です: %T", op))
	}
}

func (r *room) reject(sender *Client, requestID string, err error) {
	var rejection *board.Error
	if !errors.As(err, &rejection) {
		// board は受け付けない理由を *board.Error で返す。ほかの error が来るのはコードの誤り
		panic(fmt.Sprintf("board から想定していない error が返りました: %v", err))
	}
	r.sendTo(sender, protocol.EncodeError(requestID, rejection))
}

func (r *room) broadcast(message []byte) {
	// range の途中で map から消してもよい（Go の決まり）。消した接続はこのあとの繰り返しに出てこない
	for c := range r.clients {
		r.sendTo(c, message)
	}
}

func (r *room) sendTo(c *Client, message []byte) {
	if c.tryEnqueue(message) {
		return
	}
	r.detach(c)
	r.logger.Warn("送信待ちがあふれたので切り離しました", "connections", len(r.clients))
}

// announcePresence は、接続の数が最後に知らせた数から変わっていたら、全員に presence を配る。
// 接続が増えたり減ったりする場所ごとに配らず、Hub が1つの処理を終えるたびにここで配る。presence を
// 配るときにも、あふれた接続を切り離して数が変わることがある。場所ごとに配ると、配る処理が自分自身を
// 呼ぶ形になって追いにくいため。
func (r *room) announcePresence() {
	for r.announcedCount != len(r.clients) {
		r.announcedCount = len(r.clients)
		r.broadcast(protocol.EncodePresence(r.announcedCount))
	}
}

// 送信待ちを閉じるのはここだけで、閉じる前に必ず一覧から除く。一覧にある接続にだけ送るので
// 閉じた channel に送ることはなく、一覧にない接続は閉じないので2回閉じることもない。
func (r *room) detach(c *Client) {
	delete(r.clients, c)
	close(c.outbox)
}

func (r *room) detachAll() {
	for c := range r.clients {
		r.detach(c)
	}
	r.logger.Info("Hub を止めたので、すべての接続を切り離しました")
}
