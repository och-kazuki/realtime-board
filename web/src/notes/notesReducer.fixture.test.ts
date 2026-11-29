import { describe, expect, test } from "vitest";
import fixture from "../../../docs/interfaces/note-operations.json";
import { type Note, type NotesAction, notesReducer } from "./notesReducer";

// サーバーのテストも同じ例を読み、画面とサーバーで一覧の変え方が同じであることを確かめる。
// 片方だけ決まりがずれると、あとから開いた画面だけ重なりの順番が食い違うため。

// 例の操作は、画面とサーバーがやり取りするメッセージと同じ形（requestId は除く）で書いてある
type FixtureOperation =
  | { type: "note.create"; id: string; x: number; y: number }
  | { type: "note.move"; id: string; x: number; y: number }
  | { type: "note.updateText"; id: string; text: string }
  | { type: "note.delete"; id: string };

type FixtureCase = {
  name: string;
  operations: FixtureOperation[];
  notes: Note[];
};

// 項目名の書き間違いはここでは確かめない。サーバーのテストが、知らない項目のある例で失敗する。
const cases = fixture.cases as FixtureCase[];

function toNotesAction(operation: FixtureOperation): NotesAction {
  switch (operation.type) {
    case "note.create":
      return {
        type: "noteCreated",
        id: operation.id,
        x: operation.x,
        y: operation.y,
      };
    case "note.move":
      return {
        type: "noteMoved",
        id: operation.id,
        x: operation.x,
        y: operation.y,
      };
    case "note.updateText":
      return {
        type: "noteTextUpdated",
        id: operation.id,
        text: operation.text,
      };
    case "note.delete":
      return { type: "noteDeleted", id: operation.id };
  }
}

describe("画面とサーバーで共通の操作の例", () => {
  test("例が1つ以上ある", () => {
    expect(cases.length).toBeGreaterThan(0);
  });

  test.each(cases)("$name", ({ operations, notes }) => {
    const result = operations
      .map(toNotesAction)
      .reduce<readonly Note[]>(notesReducer, []);

    expect(result).toEqual(notes);
  });
});
