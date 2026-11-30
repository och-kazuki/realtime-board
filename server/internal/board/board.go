// Package board は、ボードの付箋の一覧を持ち、届いた操作を確かめて反映する。
//
// 通信も goroutine も扱わず、入力だけで結果が決まるので、サーバーを動かさずにテストできる。
package board

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"unicode/utf8"
)

// 付箋の左上の位置の範囲。ボード（3000×2000）から付箋の大きさ（200×200）を引いた分にして、
// 付箋がボードからはみ出さないようにしている。
const (
	MaxX = 2800
	MaxY = 1800
)

// MaxTextLength は付箋の文字の上限。画面と同じく Unicode のコードポイント（rune）で数える。
// バイト数や UTF-16 の単位で数えると、絵文字のような字で画面と数が合わなくなる。
const MaxTextLength = 200

type Note struct {
	ID   string
	Text string
	X    int
	Y    int
}

// ErrorCode は操作を受け付けなかった理由。値は、画面に返す error の code と同じ文字列にする。
type ErrorCode string

const (
	CodeInvalid       ErrorCode = "invalid"
	CodeAlreadyExists ErrorCode = "already_exists"
	CodeNotFound      ErrorCode = "not_found"
)

// Error の Message は調べるときのためのもので、画面には表示しない。
type Error struct {
	Code    ErrorCode
	Message string
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Board は付箋の一覧を、重なりの順番（後ろほど上に表示する）に並べて持つ。ゼロ値のまま使える。
//
// 複数の goroutine から同時に使ってはいけない。ボードの状態は Hub の goroutine だけが
// 読み書きする作りにして、mutex を持たずにデータ競合を防いでいるため。
type Board struct {
	notes []Note
}

// Notes は一覧の写しを返す。呼び出した側が写しを書き換えても、ボードの一覧は変わらない。
//
// 付箋がないときも nil ではなく空の slice を返す。nil の slice を JSON にすると [] ではなく
// null になり、画面がスナップショットの一覧として読めなくなるため。
func (b *Board) Notes() []Note {
	return append(make([]Note, 0, len(b.notes)), b.notes...)
}

// Create は文字が空の付箋を一覧の最後に加える。
func (b *Board) Create(id string, x, y float64) (Note, error) {
	if !uuidPattern.MatchString(id) {
		return Note{}, invalid("id が UUID の形ではありません")
	}
	px, py, err := toPosition(x, y)
	if err != nil {
		return Note{}, err
	}
	if b.indexOf(id) >= 0 {
		return Note{}, &Error{Code: CodeAlreadyExists, Message: "同じ id の付箋がすでにあります"}
	}
	note := Note{ID: id, X: px, Y: py}
	b.notes = append(b.notes, note)
	return note, nil
}

// Move は付箋の位置を変え、一覧の最後に移す。今と同じ位置でも移す。
// 画面も同じ決まりで一覧を変える。ここだけ決まりを変えると、あとから開いた画面だけ
// 重なりの順番がずれる。
//
// UUID の形を確かめるのは追加のときだけ。形の違う id の付箋は一覧にないので、
// 移動、文字の変更、削除では not_found になる。
func (b *Board) Move(id string, x, y float64) (Note, error) {
	px, py, err := toPosition(x, y)
	if err != nil {
		return Note{}, err
	}
	i := b.indexOf(id)
	if i < 0 {
		return Note{}, notFound()
	}
	note := b.notes[i]
	note.X, note.Y = px, py
	b.bringToFront(i, note)
	return note, nil
}

// UpdateText は付箋の文字を変え、一覧の最後に移す。今と同じ文字でも移す（理由は Move と同じ）。
func (b *Board) UpdateText(id, text string) (Note, error) {
	i := b.indexOf(id)
	if i < 0 {
		return Note{}, notFound()
	}
	if utf8.RuneCountInString(text) > MaxTextLength {
		return Note{}, invalid(fmt.Sprintf("文字が %d 字を超えています", MaxTextLength))
	}
	note := b.notes[i]
	note.Text = text
	b.bringToFront(i, note)
	return note, nil
}

// Delete は付箋を一覧から除く。ほかの付箋の順番は変えない。
func (b *Board) Delete(id string) error {
	i := b.indexOf(id)
	if i < 0 {
		return notFound()
	}
	b.notes = slices.Delete(b.notes, i, i+1)
	return nil
}

// 付箋は多くても数百枚と見込み、id で引く map は持たずに頭から順に探す。
// map も持つと、並び順を持つ slice と食い違わないように保つ手間が増える。
func (b *Board) indexOf(id string) int {
	return slices.IndexFunc(b.notes, func(n Note) bool { return n.ID == id })
}

func (b *Board) bringToFront(i int, note Note) {
	b.notes = append(slices.Delete(b.notes, i, i+1), note)
}

// 大文字と小文字のどちらの16進数も受け付ける。画面が作る id は小文字だが、取り決めでは
// どちらも UUID の形としている。
// Go の $ は（複数行の指定がなければ）文字列の最後にだけ合うので、最後に改行が付いた id も受け付けない。
var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// 位置は JSON の数を float64 のまま受け取り、整数かどうかもここで確かめる。int で読むと、
// 10.5 のような値で JSON の読み取りそのものが失敗し、形の壊れたメッセージとして接続を
// 切ることになる。値が決まりに合わないだけの操作には、error を返したい。
//
// 範囲の外の位置や整数でない位置は、端に寄せたり丸めたりせずに受け付けない。画面は送る前に
// 範囲に収めて整数にするので、そうした位置が届くのは画面の誤りのときだけになる。
// サーバーで直して受け付けると、その誤りに気づけない。
func toPosition(x, y float64) (int, int, error) {
	if !isIntegerWithin(x, MaxX) || !isIntegerWithin(y, MaxY) {
		return 0, 0, invalid(fmt.Sprintf("位置が 0〜%d、0〜%d の整数ではありません", MaxX, MaxY))
	}
	return int(x), int(y), nil
}

// 範囲を確かめてから int にする。範囲の外の大きな値をそのまま int にすると、結果が決まらない。
// NaN はどの比較でも false になるので、ここで受け付けないことになる。
func isIntegerWithin(v float64, max int) bool {
	return v >= 0 && v <= float64(max) && v == math.Trunc(v)
}

func invalid(message string) error {
	return &Error{Code: CodeInvalid, Message: message}
}

func notFound() error {
	return &Error{Code: CodeNotFound, Message: "その id の付箋がありません"}
}
