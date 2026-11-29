package protocol

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"
)

const (
	requestID = "5b0c0000-0000-4000-8000-000000000001"
	noteID    = "9f2e0000-0000-4000-8000-000000000002"
)

func TestDecodeOperationAccepts(t *testing.T) {
	tests := []struct {
		name string
		data string
		want Operation
	}{
		{
			"追加",
			`{"type":"note.create","requestId":"` + requestID + `","id":"` + noteID + `","x":120,"y":340}`,
			CreateNote{RequestID: requestID, NoteID: noteID, X: 120, Y: 340},
		},
		{
			"移動",
			`{"type":"note.move","requestId":"` + requestID + `","id":"` + noteID + `","x":0,"y":0}`,
			MoveNote{RequestID: requestID, NoteID: noteID, X: 0, Y: 0},
		},
		{
			"文字の変更",
			`{"type":"note.updateText","requestId":"` + requestID + `","id":"` + noteID + `","text":"買い物"}`,
			UpdateNoteText{RequestID: requestID, NoteID: noteID, Text: "買い物"},
		},
		{
			"削除",
			`{"type":"note.delete","requestId":"` + requestID + `","id":"` + noteID + `"}`,
			DeleteNote{RequestID: requestID, NoteID: noteID},
		},
		{
			"文字を空にする変更",
			`{"type":"note.updateText","requestId":"r","id":"n","text":""}`,
			UpdateNoteText{RequestID: "r", NoteID: "n", Text: ""},
		},
		// 値が決まりに合うかはボードの状態が確かめ、合わなければ error を返す。
		// ここで形の壊れたメッセージにすると、error を返さずに接続を切ることになる。
		{
			"整数でない位置と範囲の外の位置も、そのまま読む",
			`{"type":"note.create","requestId":"r","id":"n","x":10.5,"y":-1}`,
			CreateNote{RequestID: "r", NoteID: "n", X: 10.5, Y: -1},
		},
		{
			"UUID の形でない id と、200字を超える文字も、そのまま読む",
			`{"type":"note.updateText","requestId":"r","id":"not-a-uuid","text":"` + strings.Repeat("あ", 201) + `"}`,
			UpdateNoteText{RequestID: "r", NoteID: "not-a-uuid", Text: strings.Repeat("あ", 201)},
		},
		{
			"requestId は空の文字列でも、そのまま読む",
			`{"type":"note.delete","requestId":"","id":"n"}`,
			DeleteNote{RequestID: "", NoteID: "n"},
		},
		{
			"知らない項目は無視する",
			`{"type":"note.move","requestId":"r","id":"n","x":1,"y":2,"version":3}`,
			MoveNote{RequestID: "r", NoteID: "n", X: 1, Y: 2},
		},
		{
			"その操作にない項目は、型が違っても無視する",
			`{"type":"note.delete","requestId":"r","id":"n","x":"左","text":5}`,
			DeleteNote{RequestID: "r", NoteID: "n"},
		},
		{
			"文字の中のエスケープを戻して読む",
			`{"type":"note.updateText","requestId":"r","id":"n","text":"1行目\n\"2行目\" \u3042"}`,
			UpdateNoteText{RequestID: "r", NoteID: "n", Text: "1行目\n\"2行目\" あ"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := DecodeOperation([]byte(tt.data))
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if got != tt.want {
				t.Fatalf("操作が違う\n got  %#v\n want %#v", got, tt.want)
			}
		})
	}
}

func TestDecodeOperationRejectsMalformed(t *testing.T) {
	tests := []struct {
		name string
		data string
	}{
		{"空", ``},
		{"JSON でない", `note.delete`},
		{"途中で切れた JSON", `{"type":"note.delete","requestId":"r","id":"n"`},
		{"オブジェクトのあとに続きがある", `{"type":"note.delete","requestId":"r","id":"n"} {}`},
		{"配列", `[{"type":"note.delete","requestId":"r","id":"n"}]`},
		{"文字列", `"note.delete"`},
		{"null", `null`},
		{"type がない", `{"requestId":"r","id":"n"}`},
		{"type が文字列でない", `{"type":1,"requestId":"r","id":"n"}`},
		{"知らない type", `{"type":"note.archive","requestId":"r","id":"n"}`},
		{"サーバーから送る type", `{"type":"note.deleted","requestId":"r","id":"n"}`},
		{"type の大文字と小文字が違う", `{"type":"note.Delete","requestId":"r","id":"n"}`},
		{"位置が文字列", `{"type":"note.move","requestId":"r","id":"n","x":"10","y":20}`},
		{"位置が真偽値", `{"type":"note.create","requestId":"r","id":"n","x":10,"y":true}`},
		{"位置が float64 で表せない大きさ", `{"type":"note.move","requestId":"r","id":"n","x":1e400,"y":20}`},
		{"id が数", `{"type":"note.delete","requestId":"r","id":1}`},
		{"requestId が数", `{"type":"note.delete","requestId":1,"id":"n"}`},
		{"文字がオブジェクト", `{"type":"note.updateText","requestId":"r","id":"n","text":{"value":"a"}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertMalformed(t, tt.data)
		})
	}
}

// どの操作でも、項目が1つでも足りないか null なら、形の壊れたメッセージにする。
// 足りない項目を 0 や "" として読むと、x が 0 の操作や文字を空にする操作と区別できない。
func TestDecodeOperationRejectsMissingOrNullField(t *testing.T) {
	operations := []map[string]any{
		{"type": "note.create", "requestId": "r", "id": "n", "x": 1, "y": 2},
		{"type": "note.move", "requestId": "r", "id": "n", "x": 1, "y": 2},
		{"type": "note.updateText", "requestId": "r", "id": "n", "text": "a"},
		{"type": "note.delete", "requestId": "r", "id": "n"},
	}
	for _, operation := range operations {
		// 項目がそろっていれば受け付けることを先に確かめ、下の失敗が欠けた項目のせいだとわかるようにする
		if _, err := DecodeOperation([]byte(mustMarshalJSON(t, operation))); err != nil {
			t.Fatalf("項目がそろった %v を受け付けなかった: %v", operation, err)
		}
		for field := range operation {
			if field == "type" {
				continue
			}
			t.Run(operation["type"].(string)+" の "+field+" がない", func(t *testing.T) {
				withoutField := maps.Clone(operation)
				delete(withoutField, field)
				assertMalformed(t, mustMarshalJSON(t, withoutField))
			})
			t.Run(operation["type"].(string)+" の "+field+" が null", func(t *testing.T) {
				nullField := maps.Clone(operation)
				nullField[field] = nil
				assertMalformed(t, mustMarshalJSON(t, nullField))
			})
		}
	}
}

func assertMalformed(t *testing.T, data string) {
	t.Helper()
	got, err := DecodeOperation([]byte(data))
	if err == nil {
		t.Fatalf("形の壊れたメッセージとして扱わなかった: %#v", got)
	}
}

func mustMarshalJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("テストのメッセージを JSON にできない: %v", err)
	}
	return string(data)
}
