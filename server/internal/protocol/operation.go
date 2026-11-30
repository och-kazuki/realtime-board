// Package protocol は、画面とサーバーが WebSocket でやり取りするメッセージの形を決め、JSON と変換する。
//
// メッセージの形が正しいかだけを見て、値が決まりに合うか（id が UUID の形か、位置が範囲の中か、など）は
// 見ない。2つを分けるのは、扱いが違うため。値が決まりに合わない操作には、画面に error のメッセージを
// 返す。形の壊れたメッセージは正しく作った画面からは届かないので、error のメッセージを返さずに接続を切る。
package protocol

import (
	"encoding/json"
	"fmt"
)

// Operation は画面から届いた付箋の操作で、CreateNote、MoveNote、UpdateNoteText、DeleteNote のどれか。
// 受け取った側は型で分けて扱う。
//
// 中身のない operation メソッドは、ほかのパッケージの型が Operation にならないようにするためのもの。
// 小文字で始まるメソッドは、ほかのパッケージの型には書けない。
type Operation interface {
	operation()
}

// CreateNote と MoveNote が位置を float64 で持つのは、整数でない位置を JSON の読み取りの失敗
// （接続を切る）にせず、値が決まりに合わない操作（error のメッセージを返す）として扱うため。
type CreateNote struct {
	RequestID string
	NoteID    string
	X, Y      float64
}

type MoveNote struct {
	RequestID string
	NoteID    string
	X, Y      float64
}

type UpdateNoteText struct {
	RequestID string
	NoteID    string
	Text      string
}

type DeleteNote struct {
	RequestID string
	NoteID    string
}

func (CreateNote) operation()     {}
func (MoveNote) operation()       {}
func (UpdateNoteText) operation() {}
func (DeleteNote) operation()     {}

// DecodeOperation は画面から届いた1つのメッセージを操作に変える。
//
// error を返すのは形の壊れたメッセージのときで、次のどれかに当たる。
//   - JSON のオブジェクト1つとして読めない
//   - type が4つの操作のどれでもない
//   - その操作の項目が足りないか、null か、型が違う
//
// 知らない項目は無視する。あとで画面が項目を足しても、この関数を変えずに読めるようにするため。
//
// encoding/json は項目名の大文字と小文字を区別せずに読む（"ID" も id として読む）。区別して
// 読む encoding/json/v2 は Go 1.27 でもまだ試験的な機能で、正しく作った画面は決まった名前で
// 送るので、ここでは区別しない。
func DecodeOperation(data []byte) (Operation, error) {
	// 項目の読み方は type で決まるので、先に type だけを読む。全部の項目を1つの構造体で
	// 一度に読むと、その操作にない項目（削除の x など）の型の違いでも接続を切ることになる。
	var envelope struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, fmt.Errorf("JSON のオブジェクトとして読めません: %w", err)
	}

	switch envelope.Type {
	case "note.create":
		var m positionMessage
		if err := decodeFields(data, &m); err != nil {
			return nil, err
		}
		if m.RequestID == nil || m.NoteID == nil || m.X == nil || m.Y == nil {
			return nil, missingFieldError(envelope.Type)
		}
		return CreateNote{RequestID: *m.RequestID, NoteID: *m.NoteID, X: *m.X, Y: *m.Y}, nil

	case "note.move":
		var m positionMessage
		if err := decodeFields(data, &m); err != nil {
			return nil, err
		}
		if m.RequestID == nil || m.NoteID == nil || m.X == nil || m.Y == nil {
			return nil, missingFieldError(envelope.Type)
		}
		return MoveNote{RequestID: *m.RequestID, NoteID: *m.NoteID, X: *m.X, Y: *m.Y}, nil

	case "note.updateText":
		var m textMessage
		if err := decodeFields(data, &m); err != nil {
			return nil, err
		}
		if m.RequestID == nil || m.NoteID == nil || m.Text == nil {
			return nil, missingFieldError(envelope.Type)
		}
		return UpdateNoteText{RequestID: *m.RequestID, NoteID: *m.NoteID, Text: *m.Text}, nil

	case "note.delete":
		var m deleteMessage
		if err := decodeFields(data, &m); err != nil {
			return nil, err
		}
		if m.RequestID == nil || m.NoteID == nil {
			return nil, missingFieldError(envelope.Type)
		}
		return DeleteNote{RequestID: *m.RequestID, NoteID: *m.NoteID}, nil

	default:
		return nil, fmt.Errorf("知らない type です: %q", envelope.Type)
	}
}

// 項目をポインタで受けるのは、項目がないことを見分けるため。ポインタでないと、項目がないときも
// 0 や "" が入り、x が 0 の操作や文字を空にする操作と区別できない。null のときも nil のままに
// なるので、項目がないときと同じに扱う。
type positionMessage struct {
	RequestID *string  `json:"requestId"`
	NoteID    *string  `json:"id"`
	X         *float64 `json:"x"`
	Y         *float64 `json:"y"`
}

type textMessage struct {
	RequestID *string `json:"requestId"`
	NoteID    *string `json:"id"`
	Text      *string `json:"text"`
}

type deleteMessage struct {
	RequestID *string `json:"requestId"`
	NoteID    *string `json:"id"`
}

func decodeFields(data []byte, m any) error {
	if err := json.Unmarshal(data, m); err != nil {
		return fmt.Errorf("項目の型が違います: %w", err)
	}
	return nil
}

func missingFieldError(messageType string) error {
	return fmt.Errorf("%s の項目が足りないか、null です", messageType)
}
