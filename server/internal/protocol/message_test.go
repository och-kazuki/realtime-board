package protocol

import (
	"encoding/json"
	"testing"

	"github.com/och-kazuki/realtime-board/server/internal/board"
)

// 期待する JSON を文字列で書き、画面が受け取るメッセージの形をそのまま読めるようにしている。
// 項目の順番は Go の構造体の順番で決まる。
func TestEncodeMessages(t *testing.T) {
	note := board.Note{ID: noteID, Text: "買い物", X: 120, Y: 340}

	tests := []struct {
		name string
		got  []byte
		want string
	}{
		{
			"付箋のあるスナップショットは、渡した順番のまま並べる",
			EncodeSnapshot([]board.Note{
				{ID: "b", Text: "上", X: 10, Y: 20},
				{ID: "a", Text: "", X: 0, Y: 0},
			}),
			`{"type":"snapshot","notes":[{"id":"b","text":"上","x":10,"y":20},{"id":"a","text":"","x":0,"y":0}]}`,
		},
		{
			"付箋のないスナップショットの notes は null ではなく空の配列",
			EncodeSnapshot([]board.Note{}),
			`{"type":"snapshot","notes":[]}`,
		},
		{
			"nil を渡したスナップショットの notes も空の配列",
			EncodeSnapshot(nil),
			`{"type":"snapshot","notes":[]}`,
		},
		{
			"追加の結果",
			EncodeNoteCreated("r1", note),
			`{"type":"note.created","requestId":"r1","id":"` + noteID + `","x":120,"y":340}`,
		},
		{
			"移動の結果",
			EncodeNoteMoved("r2", note),
			`{"type":"note.moved","requestId":"r2","id":"` + noteID + `","x":120,"y":340}`,
		},
		{
			"文字の変更の結果",
			EncodeNoteTextUpdated("r3", note),
			`{"type":"note.textUpdated","requestId":"r3","id":"` + noteID + `","text":"買い物"}`,
		},
		{
			"文字を空にした結果",
			EncodeNoteTextUpdated("r4", board.Note{ID: noteID}),
			`{"type":"note.textUpdated","requestId":"r4","id":"` + noteID + `","text":""}`,
		},
		{
			"削除の結果",
			EncodeNoteDeleted("r5", noteID),
			`{"type":"note.deleted","requestId":"r5","id":"` + noteID + `"}`,
		},
		{
			"開いている画面の数",
			EncodePresence(2),
			`{"type":"presence","count":2}`,
		},
		{
			"受け付けなかった理由",
			EncodeError("r6", &board.Error{Code: board.CodeNotFound, Message: "その id の付箋がありません"}),
			`{"type":"error","requestId":"r6","code":"not_found","message":"その id の付箋がありません"}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if string(tt.got) != tt.want {
				t.Fatalf("JSON が違う\n got  %s\n want %s", tt.got, tt.want)
			}
		})
	}
}

// 文字は画面の入力をそのまま運ぶので、改行や引用符、HTML の記号、絵文字を含んでも、
// JSON として読めば元の文字に戻る形にする。
func TestEncodeNoteTextUpdatedKeepsTextAsIs(t *testing.T) {
	text := "1行目\n\"2行目\" <b>&\\ 😀"
	data := EncodeNoteTextUpdated("r", board.Note{ID: "n", Text: text})

	var decoded struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("JSON として読めない: %v\n%s", err, data)
	}
	if decoded.Text != text {
		t.Fatalf("文字が違う\n got  %q\n want %q", decoded.Text, text)
	}
}
