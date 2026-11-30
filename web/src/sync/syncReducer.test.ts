import { describe, expect, test } from "vitest";
import type { Note } from "../notes/notesReducer";
import type { ClientMessage, ServerMessage } from "./messages";
import {
  type SyncAction,
  type SyncState,
  buildDisplayedNotes,
  initialSyncState,
  syncReducer,
} from "./syncReducer";

const p: Note = { id: "note-p", text: "", x: 0, y: 0 };
const q: Note = { id: "note-q", text: "", x: 0, y: 0 };

function reduceAll(actions: readonly SyncAction[]): SyncState {
  return actions.reduce(syncReducer, initialSyncState);
}

function sent(operation: ClientMessage): SyncAction {
  return { type: "sent", operation };
}

function received(message: ServerMessage): SyncAction {
  return { type: "received", message };
}

function snapshotOf(notes: Note[]): SyncAction {
  return received({ type: "snapshot", notes });
}

// サーバーが操作を受け付けたときに配る結果
function resultOf(operation: ClientMessage): ServerMessage {
  switch (operation.type) {
    case "note.create":
      return { ...operation, type: "note.created" };
    case "note.move":
      return { ...operation, type: "note.moved" };
    case "note.updateText":
      return { ...operation, type: "note.textUpdated" };
    case "note.delete":
      return { ...operation, type: "note.deleted" };
  }
}

function notFoundErrorOf(requestId: string): ServerMessage {
  return {
    type: "error",
    requestId,
    code: "not_found",
    message: "付箋がありません",
  };
}

describe("初めの状態", () => {
  test("接続の状態は connecting で、付箋の一覧と確定待ちは空。開いている画面の数はまだない", () => {
    expect(initialSyncState).toEqual({
      confirmedNotes: [],
      pendingOperations: [],
      connectionStatus: "connecting",
      openScreenCount: null,
    });
    expect(buildDisplayedNotes(initialSyncState)).toEqual([]);
  });
});

describe("snapshot", () => {
  test("確定した一覧を届いた一覧に置き換え、接続の状態を connected にする", () => {
    const state = reduceAll([snapshotOf([p, q])]);

    expect(state.confirmedNotes).toEqual([p, q]);
    expect(state.connectionStatus).toBe("connected");
    expect(buildDisplayedNotes(state)).toEqual([p, q]);
  });
});

describe("自分の操作", () => {
  const operations: ClientMessage[] = [
    { type: "note.create", requestId: "req-1", id: "note-r", x: 10, y: 20 },
    { type: "note.move", requestId: "req-2", id: "note-p", x: 30, y: 40 },
    { type: "note.updateText", requestId: "req-3", id: "note-r", text: "r" },
    { type: "note.delete", requestId: "req-4", id: "note-q" },
  ];
  const r: Note = { id: "note-r", text: "r", x: 10, y: 20 };
  const movedP: Note = { ...p, x: 30, y: 40 };

  test("送った操作は確定待ちに送った順に並び、結果を待たずに表示する一覧に出る", () => {
    const state = reduceAll([snapshotOf([p, q]), ...operations.map(sent)]);

    expect(state.pendingOperations).toEqual(operations);
    expect(state.confirmedNotes).toEqual([p, q]);
    expect(buildDisplayedNotes(state)).toEqual([movedP, r]);
  });

  test("結果が届くたびに確定した一覧に反映し、その操作だけを確定待ちから除く。表示する一覧は変わらない", () => {
    let state = reduceAll([snapshotOf([p, q]), ...operations.map(sent)]);

    operations.forEach((operation, index) => {
      state = syncReducer(state, received(resultOf(operation)));

      expect(state.pendingOperations).toEqual(operations.slice(index + 1));
      expect(buildDisplayedNotes(state)).toEqual([movedP, r]);
    });
    expect(state.confirmedNotes).toEqual([movedP, r]);
  });

  test.each<{ description: string; before: SyncAction[] }>([
    { description: "snapshot が届く前", before: [] },
    {
      description: "接続が閉じたあと",
      before: [snapshotOf([p]), { type: "closed" }],
    },
  ])(
    "接続していないときに送った操作は、確定待ちに加えない（$description）",
    ({ before }) => {
      const state = reduceAll([...before, ...operations.map(sent)]);

      expect(state.pendingOperations).toEqual([]);
    },
  );

  test("受け付けられなかった操作は確定待ちから除き、表示する一覧からも消える", () => {
    const create: ClientMessage = {
      type: "note.create",
      requestId: "req-1",
      id: "note-r",
      x: 10,
      y: 20,
    };
    const beforeError = reduceAll([snapshotOf([p]), sent(create)]);
    expect(buildDisplayedNotes(beforeError)).toEqual([
      p,
      { id: "note-r", text: "", x: 10, y: 20 },
    ]);

    const state = syncReducer(
      beforeError,
      received({
        type: "error",
        requestId: "req-1",
        code: "already_exists",
        message: "同じ id の付箋があります",
      }),
    );

    expect(state.pendingOperations).toEqual([]);
    expect(state.confirmedNotes).toEqual([p]);
    expect(buildDisplayedNotes(state)).toEqual([p]);
  });
});

describe("ほかの人の操作", () => {
  test("結果を確定した一覧に反映し、自分の確定待ちは変えない", () => {
    const move: ClientMessage = {
      type: "note.move",
      requestId: "req-mine",
      id: "note-p",
      x: 100,
      y: 200,
    };

    const state = reduceAll([
      snapshotOf([p, q]),
      sent(move),
      received({
        type: "note.textUpdated",
        requestId: "req-other",
        id: "note-q",
        text: "B",
      }),
    ]);

    expect(state.confirmedNotes).toEqual([p, { ...q, text: "B" }]);
    expect(state.pendingOperations).toEqual([move]);
  });

  // 自分が P を動かし、ほぼ同時にほかの人が P の文字を変えて、サーバーにはほかの人の操作が先に届いた
  test("入れ違ったときは、届いた結果の上に自分の確定待ちを反映し直し、最後はサーバーの順番どおりになる", () => {
    const move: ClientMessage = {
      type: "note.move",
      requestId: "req-mine",
      id: "note-p",
      x: 100,
      y: 200,
    };
    const afterSending = reduceAll([snapshotOf([p, q]), sent(move)]);
    expect(buildDisplayedNotes(afterSending)).toEqual([
      q,
      { ...p, x: 100, y: 200 },
    ]);

    const afterOthersResult = syncReducer(
      afterSending,
      received({
        type: "note.textUpdated",
        requestId: "req-other",
        id: "note-p",
        text: "B",
      }),
    );
    expect(afterOthersResult.confirmedNotes).toEqual([q, { ...p, text: "B" }]);
    expect(buildDisplayedNotes(afterOthersResult)).toEqual([
      q,
      { ...p, text: "B", x: 100, y: 200 },
    ]);

    const afterMyResult = syncReducer(
      afterOthersResult,
      received(resultOf(move)),
    );
    expect(afterMyResult.pendingOperations).toEqual([]);
    expect(afterMyResult.confirmedNotes).toEqual([
      q,
      { ...p, text: "B", x: 100, y: 200 },
    ]);
  });

  test("ほかの人が消した付箋への自分の操作は、表示する一覧で何も変えず、not_found の error で確定待ちから除く", () => {
    const updateText: ClientMessage = {
      type: "note.updateText",
      requestId: "req-mine",
      id: "note-p",
      text: "A",
    };

    const afterDeleted = reduceAll([
      snapshotOf([p, q]),
      sent(updateText),
      received({ type: "note.deleted", requestId: "req-other", id: "note-p" }),
    ]);
    expect(afterDeleted.pendingOperations).toEqual([updateText]);
    expect(buildDisplayedNotes(afterDeleted)).toEqual([q]);

    const state = syncReducer(
      afterDeleted,
      received(notFoundErrorOf("req-mine")),
    );
    expect(state.pendingOperations).toEqual([]);
    expect(buildDisplayedNotes(state)).toEqual([q]);
  });
});

describe("開いている画面の数", () => {
  test("presence で届いた数にする", () => {
    const state = reduceAll([
      snapshotOf([]),
      received({ type: "presence", count: 1 }),
      received({ type: "presence", count: 3 }),
    ]);

    expect(state.openScreenCount).toBe(3);
  });
});

describe("接続が閉じた", () => {
  test("接続の状態を disconnected にして確定待ちを捨て、表示する一覧を確定した一覧に戻す", () => {
    const state = reduceAll([
      snapshotOf([p, q]),
      sent({
        type: "note.move",
        requestId: "req-1",
        id: "note-p",
        x: 100,
        y: 200,
      }),
      { type: "closed" },
    ]);

    expect(state.connectionStatus).toBe("disconnected");
    expect(state.pendingOperations).toEqual([]);
    expect(state.confirmedNotes).toEqual([p, q]);
    expect(buildDisplayedNotes(state)).toEqual([p, q]);
  });

  test("snapshot が届く前に閉じても disconnected にする", () => {
    const state = reduceAll([{ type: "closed" }]);

    expect(state.connectionStatus).toBe("disconnected");
  });
});
