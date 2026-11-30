package board

import (
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
)

const (
	idA       = "11111111-1111-4111-8111-111111111111"
	idB       = "22222222-2222-4222-8222-222222222222"
	idC       = "33333333-3333-4333-8333-333333333333"
	idMissing = "99999999-9999-4999-8999-999999999999"
)

// 付箋を ids の順に追加したボードを作る。位置は 100, 200, 300… と付箋ごとに変える。
func newBoardWith(t *testing.T, ids ...string) *Board {
	t.Helper()
	b := &Board{}
	for i, id := range ids {
		p := float64(100 * (i + 1))
		if _, err := b.Create(id, p, p); err != nil {
			t.Fatalf("準備の追加に失敗した: %v", err)
		}
	}
	return b
}

func assertCode(t *testing.T, err error, want ErrorCode) {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, *Error を期待した", err)
	}
	if e.Code != want {
		t.Fatalf("code = %q, want %q", e.Code, want)
	}
}

func assertNotes(t *testing.T, b *Board, want []Note) {
	t.Helper()
	if got := b.Notes(); !slices.Equal(got, want) {
		t.Fatalf("一覧が違う\n got  %+v\n want %+v", got, want)
	}
}

func TestCreateAccepts(t *testing.T) {
	tests := []struct {
		name  string
		id    string
		x, y  float64
		wantX int
		wantY int
	}{
		{"左上の端", idA, 0, 0, 0, 0},
		{"右下の端", idA, MaxX, MaxY, MaxX, MaxY},
		{"小数点の付いた整数", idA, 10.0, 20.0, 10, 20},
		{"マイナスのゼロは 0 にする", idA, math.Copysign(0, -1), 0, 0, 0},
		{"大文字の UUID", "ABCDEFAB-CDEF-4ABC-8DEF-ABCDEFABCDEF", 10, 20, 10, 20},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := &Board{}
			got, err := b.Create(tt.id, tt.x, tt.y)
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			want := Note{ID: tt.id, Text: "", X: tt.wantX, Y: tt.wantY}
			if got != want {
				t.Fatalf("返した付箋 = %+v, want %+v", got, want)
			}
			assertNotes(t, b, []Note{want})
		})
	}
}

func TestCreateAppendsToEnd(t *testing.T) {
	b := newBoardWith(t, idA, idB)
	if _, err := b.Create(idC, 500, 600); err != nil {
		t.Fatalf("err = %v", err)
	}
	assertNotes(t, b, []Note{
		{ID: idA, X: 100, Y: 100},
		{ID: idB, X: 200, Y: 200},
		{ID: idC, X: 500, Y: 600},
	})
}

func TestCreateRejectsInvalidID(t *testing.T) {
	tests := []struct {
		name string
		id   string
	}{
		{"空", ""},
		{"UUID でない文字列", "not-a-uuid"},
		{"ハイフンがない", "11111111111141118111111111111111"},
		{"波かっこで囲んだ", "{" + idB + "}"},
		{"桁が足りない", "1111111-1111-4111-8111-111111111111"},
		{"16進数でない字", "g1111111-1111-4111-8111-111111111111"},
		{"前に空白", " " + idB},
		{"最後に改行", idB + "\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newBoardWith(t, idA)
			before := b.Notes()
			_, err := b.Create(tt.id, 100, 100)
			assertCode(t, err, CodeInvalid)
			assertNotes(t, b, before)
		})
	}
}

func TestCreateRejectsInvalidPosition(t *testing.T) {
	for _, tt := range invalidPositions() {
		t.Run(tt.name, func(t *testing.T) {
			b := newBoardWith(t, idA)
			before := b.Notes()
			_, err := b.Create(idB, tt.x, tt.y)
			assertCode(t, err, CodeInvalid)
			assertNotes(t, b, before)
		})
	}
}

func TestCreateRejectsDuplicateID(t *testing.T) {
	b := newBoardWith(t, idA, idB)
	before := b.Notes()
	_, err := b.Create(idA, 500, 500)
	assertCode(t, err, CodeAlreadyExists)
	assertNotes(t, b, before)
}

// 2つの決まりに同時に合わない操作で、先に確かめる決まりのエラーが返ることを確かめる。
func TestCreateChecksPositionBeforeDuplicate(t *testing.T) {
	b := newBoardWith(t, idA)
	before := b.Notes()
	_, err := b.Create(idA, 10.5, 100)
	assertCode(t, err, CodeInvalid)
	assertNotes(t, b, before)
}

func TestMove(t *testing.T) {
	t.Run("位置を変えて一覧の最後に移す", func(t *testing.T) {
		b := newBoardWith(t, idA, idB, idC)
		got, err := b.Move(idA, 700, 800)
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		want := Note{ID: idA, X: 700, Y: 800}
		if got != want {
			t.Fatalf("返した付箋 = %+v, want %+v", got, want)
		}
		assertNotes(t, b, []Note{
			{ID: idB, X: 200, Y: 200},
			{ID: idC, X: 300, Y: 300},
			want,
		})
	})
	t.Run("今と同じ位置でも一覧の最後に移す", func(t *testing.T) {
		b := newBoardWith(t, idA, idB)
		if _, err := b.Move(idA, 100, 100); err != nil {
			t.Fatalf("err = %v", err)
		}
		assertNotes(t, b, []Note{
			{ID: idB, X: 200, Y: 200},
			{ID: idA, X: 100, Y: 100},
		})
	})
	t.Run("文字は変えない", func(t *testing.T) {
		b := newBoardWith(t, idA)
		if _, err := b.UpdateText(idA, "メモ"); err != nil {
			t.Fatalf("err = %v", err)
		}
		got, err := b.Move(idA, 0, 0)
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		if got.Text != "メモ" {
			t.Fatalf("Text = %q, want %q", got.Text, "メモ")
		}
	})
}

func TestMoveRejectsInvalidPosition(t *testing.T) {
	for _, tt := range invalidPositions() {
		t.Run(tt.name, func(t *testing.T) {
			b := newBoardWith(t, idA, idB)
			before := b.Notes()
			_, err := b.Move(idA, tt.x, tt.y)
			assertCode(t, err, CodeInvalid)
			assertNotes(t, b, before)
		})
	}
}

func TestMoveRejectsMissingNote(t *testing.T) {
	tests := []struct {
		name string
		id   string
	}{
		{"一覧にない id", idMissing},
		{"UUID の形でない id", "not-a-uuid"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newBoardWith(t, idA)
			before := b.Notes()
			_, err := b.Move(tt.id, 100, 100)
			assertCode(t, err, CodeNotFound)
			assertNotes(t, b, before)
		})
	}
}

func TestMoveChecksPositionBeforeExistence(t *testing.T) {
	b := newBoardWith(t, idA)
	before := b.Notes()
	_, err := b.Move(idMissing, -1, 100)
	assertCode(t, err, CodeInvalid)
	assertNotes(t, b, before)
}

func TestUpdateText(t *testing.T) {
	tests := []struct {
		name string
		text string
	}{
		{"ふつうの文字", "買い物メモ"},
		{"空の文字", ""},
		{"改行を含む", "1行目\n2行目"},
		{"200字ちょうど", strings.Repeat("あ", MaxTextLength)},
		// 絵文字は UTF-16 では2単位、UTF-8 では4バイトになる。コードポイントで数えて200字なら受け付ける。
		{"絵文字で200字ちょうど", strings.Repeat("😀", MaxTextLength)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newBoardWith(t, idA, idB, idC)
			got, err := b.UpdateText(idA, tt.text)
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			want := Note{ID: idA, Text: tt.text, X: 100, Y: 100}
			if got != want {
				t.Fatalf("返した付箋 = %+v, want %+v", got, want)
			}
			assertNotes(t, b, []Note{
				{ID: idB, X: 200, Y: 200},
				{ID: idC, X: 300, Y: 300},
				want,
			})
		})
	}
}

func TestUpdateTextMovesToEndEvenIfSameText(t *testing.T) {
	b := newBoardWith(t, idA, idB)
	if _, err := b.UpdateText(idA, ""); err != nil {
		t.Fatalf("err = %v", err)
	}
	assertNotes(t, b, []Note{
		{ID: idB, X: 200, Y: 200},
		{ID: idA, X: 100, Y: 100},
	})
}

func TestUpdateTextRejectsTooLongText(t *testing.T) {
	tests := []struct {
		name string
		text string
	}{
		{"201字", strings.Repeat("あ", MaxTextLength+1)},
		{"絵文字で201字", strings.Repeat("😀", MaxTextLength+1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newBoardWith(t, idA, idB)
			before := b.Notes()
			_, err := b.UpdateText(idA, tt.text)
			assertCode(t, err, CodeInvalid)
			assertNotes(t, b, before)
		})
	}
}

func TestUpdateTextRejectsMissingNote(t *testing.T) {
	b := newBoardWith(t, idA)
	before := b.Notes()
	_, err := b.UpdateText(idMissing, "メモ")
	assertCode(t, err, CodeNotFound)
	assertNotes(t, b, before)
}

func TestUpdateTextChecksExistenceBeforeLength(t *testing.T) {
	b := newBoardWith(t, idA)
	before := b.Notes()
	_, err := b.UpdateText(idMissing, strings.Repeat("あ", MaxTextLength+1))
	assertCode(t, err, CodeNotFound)
	assertNotes(t, b, before)
}

func TestDelete(t *testing.T) {
	b := newBoardWith(t, idA, idB, idC)
	if err := b.Delete(idB); err != nil {
		t.Fatalf("err = %v", err)
	}
	assertNotes(t, b, []Note{
		{ID: idA, X: 100, Y: 100},
		{ID: idC, X: 300, Y: 300},
	})
}

func TestDeleteRejectsMissingNote(t *testing.T) {
	b := newBoardWith(t, idA)
	before := b.Notes()
	err := b.Delete(idMissing)
	assertCode(t, err, CodeNotFound)
	assertNotes(t, b, before)
}

func TestNotesOfEmptyBoardIsNotNil(t *testing.T) {
	b := &Board{}
	got := b.Notes()
	if got == nil || len(got) != 0 {
		t.Fatalf("Notes() = %#v, 空で nil でない slice を期待した", got)
	}
}

func TestNotesReturnsCopy(t *testing.T) {
	b := newBoardWith(t, idA, idB)
	got := b.Notes()
	got[0].Text = "書き換えた"
	got[1] = Note{ID: idC}
	assertNotes(t, b, []Note{
		{ID: idA, X: 100, Y: 100},
		{ID: idB, X: 200, Y: 200},
	})
}

type positionCase struct {
	name string
	x, y float64
}

func invalidPositions() []positionCase {
	return []positionCase{
		{"x が整数でない", 10.5, 100},
		{"y が整数でない", 100, 0.5},
		{"x が負", -1, 100},
		{"y が負", 100, -1},
		{"x が範囲を超える", MaxX + 1, 100},
		{"y が範囲を超える", 100, MaxY + 1},
		{"int に収まらないほど大きい", 1e20, 100},
		{"NaN", math.NaN(), 100},
		{"正の無限大", math.Inf(1), 100},
		{"負の無限大", 100, math.Inf(-1)},
	}
}
