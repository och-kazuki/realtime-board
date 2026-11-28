package board

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// 画面のテストも同じ例を読み、画面とサーバーで一覧の変え方が同じであることを確かめる。
// 片方だけ決まりがずれると、あとから開いた画面だけ重なりの順番が食い違うため。
const fixturePath = "../../../docs/interfaces/note-operations.json"

type fixtureOperation struct {
	Type string  `json:"type"`
	ID   string  `json:"id"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Text string  `json:"text"`
}

type fixtureNote struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	X    int    `json:"x"`
	Y    int    `json:"y"`
}

type fixtureCase struct {
	Name       string             `json:"name"`
	Operations []fixtureOperation `json:"operations"`
	Notes      []fixtureNote      `json:"notes"`
}

func TestNoteOperationsFixture(t *testing.T) {
	f, err := os.Open(fixturePath)
	if err != nil {
		t.Fatalf("例を開けない: %v", err)
	}
	defer f.Close()

	var fixture struct {
		Cases []fixtureCase `json:"cases"`
	}
	dec := json.NewDecoder(f)
	// 例の項目名を書き間違えたときに、その項目を黙って 0 や空として読まないようにする
	dec.DisallowUnknownFields()
	if err := dec.Decode(&fixture); err != nil {
		t.Fatalf("例を読めない: %v", err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("例が1つもない")
	}

	for _, c := range fixture.Cases {
		t.Run(c.Name, func(t *testing.T) {
			b := &Board{}
			// 例にはサーバーが受け付ける操作だけを入れているので、どの操作もエラーにならないはず
			for i, op := range c.Operations {
				if err := apply(b, op); err != nil {
					t.Fatalf("%d 番目の操作 %+v: %v", i+1, op, err)
				}
			}
			want := make([]Note, len(c.Notes))
			for i, n := range c.Notes {
				want[i] = Note{ID: n.ID, Text: n.Text, X: n.X, Y: n.Y}
			}
			if got := b.Notes(); !slices.Equal(got, want) {
				t.Fatalf("一覧が例と違う\n got  %+v\n want %+v", got, want)
			}
		})
	}
}

func apply(b *Board, op fixtureOperation) error {
	switch op.Type {
	case "note.create":
		_, err := b.Create(op.ID, op.X, op.Y)
		return err
	case "note.move":
		_, err := b.Move(op.ID, op.X, op.Y)
		return err
	case "note.updateText":
		_, err := b.UpdateText(op.ID, op.Text)
		return err
	case "note.delete":
		return b.Delete(op.ID)
	default:
		return &Error{Code: CodeInvalid, Message: "例に知らない type がある: " + op.Type}
	}
}
