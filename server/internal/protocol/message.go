package protocol

import (
	"encoding/json"
	"fmt"

	"github.com/och-kazuki/realtime-board/server/internal/board"
)

type noteMessage struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	X    int    `json:"x"`
	Y    int    `json:"y"`
}

// EncodeSnapshot は、接続した直後に送るボードの中身を JSON にする。notes は重なりの順番に並べて渡す。
func EncodeSnapshot(notes []board.Note) []byte {
	// 付箋がないときも notes を [] にするため、nil ではない slice を作る。nil の slice は null になり、
	// 画面が一覧として読めない。
	noteMessages := make([]noteMessage, len(notes))
	for i, n := range notes {
		noteMessages[i] = noteMessage{ID: n.ID, Text: n.Text, X: n.X, Y: n.Y}
	}
	return marshalMessage(struct {
		Type  string        `json:"type"`
		Notes []noteMessage `json:"notes"`
	}{Type: "snapshot", Notes: noteMessages})
}

type notePositionMessage struct {
	Type      string `json:"type"`
	RequestID string `json:"requestId"`
	NoteID    string `json:"id"`
	X         int    `json:"x"`
	Y         int    `json:"y"`
}

func EncodeNoteCreated(requestID string, note board.Note) []byte {
	return marshalMessage(notePositionMessage{
		Type: "note.created", RequestID: requestID, NoteID: note.ID, X: note.X, Y: note.Y,
	})
}

func EncodeNoteMoved(requestID string, note board.Note) []byte {
	return marshalMessage(notePositionMessage{
		Type: "note.moved", RequestID: requestID, NoteID: note.ID, X: note.X, Y: note.Y,
	})
}

func EncodeNoteTextUpdated(requestID string, note board.Note) []byte {
	return marshalMessage(struct {
		Type      string `json:"type"`
		RequestID string `json:"requestId"`
		NoteID    string `json:"id"`
		Text      string `json:"text"`
	}{Type: "note.textUpdated", RequestID: requestID, NoteID: note.ID, Text: note.Text})
}

func EncodeNoteDeleted(requestID, noteID string) []byte {
	return marshalMessage(struct {
		Type      string `json:"type"`
		RequestID string `json:"requestId"`
		NoteID    string `json:"id"`
	}{Type: "note.deleted", RequestID: requestID, NoteID: noteID})
}

// EncodePresence は、ボードを開いている画面の数を JSON にする。
func EncodePresence(count int) []byte {
	return marshalMessage(struct {
		Type  string `json:"type"`
		Count int    `json:"count"`
	}{Type: "presence", Count: count})
}

// EncodeError は、受け付けなかった操作の理由を、操作を送った画面に返すための JSON にする。
func EncodeError(requestID string, rejection *board.Error) []byte {
	return marshalMessage(struct {
		Type      string `json:"type"`
		RequestID string `json:"requestId"`
		Code      string `json:"code"`
		Message   string `json:"message"`
	}{Type: "error", RequestID: requestID, Code: string(rejection.Code), Message: rejection.Message})
}

// json.Marshal が失敗するのは、JSON にできない値（channel、関数、NaN や無限大の float64 など）を
// 含むときだけ。ここで JSON にするのは文字列と整数だけで失敗しないので、error を返して呼び出す側に
// 起きない失敗の扱いを書かせることはせず、失敗したらコードの誤りとして panic する。
// float64 の項目を持つメッセージを足すときは、この前提が崩れないかを確かめる。
func marshalMessage(message any) []byte {
	data, err := json.Marshal(message)
	if err != nil {
		panic(fmt.Sprintf("サーバーから送るメッセージを JSON にできない: %v", err))
	}
	return data
}
