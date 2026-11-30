import { act, renderHook } from "@testing-library/react";
import { describe, expect, test, vi } from "vitest";
import {
  type BoardConnection,
  type ConnectionEvent,
  openBoardConnection,
} from "../sync/boardConnection";
import type { ServerMessage } from "../sync/messages";
import { FakeSocket } from "../test/fakeSocket";
import type { Note } from "./notesReducer";
import type { NotePosition } from "./position";
import { type Board, useBoard } from "./useBoard";

type BoardResult = { readonly current: Board };

const uuidPattern =
  /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;

// requestId は送るたびに作る UUID なので、形だけを比べる
const anyUuid = expect.stringMatching(uuidPattern) as string;

const p: Note = { id: "note-p", text: "P", x: 0, y: 0 };
const q: Note = { id: "note-q", text: "Q", x: 100, y: 100 };

function openConnection(): { socket: FakeSocket; connection: BoardConnection } {
  const socket = new FakeSocket();
  const connection = openBoardConnection(
    "ws://localhost:5173/ws",
    () => socket,
  );
  socket.open();
  return { socket, connection };
}

// 描く前に snapshot を届ける。main.tsx と同じく、接続は描く前に開くため。
function renderConnectedBoard(notes: Note[]): {
  socket: FakeSocket;
  connection: BoardConnection;
  board: BoardResult;
} {
  const { socket, connection } = openConnection();
  socket.receiveMessage({ type: "snapshot", notes });
  const board = renderHook(() => useBoard(connection)).result;
  return { socket, connection, board };
}

function receive(socket: FakeSocket, message: ServerMessage): void {
  act(() => {
    socket.receiveMessage(message);
  });
}

function createNoteOn(
  board: BoardResult,
  position: NotePosition,
): string | null {
  let id: string | null = null;
  act(() => {
    id = board.current.createNote(position);
  });
  return id;
}

describe("サーバーから届いたもの", () => {
  test("描く前に届いていた snapshot の一覧を並び順のまま表示し、接続の状態を connected にする", () => {
    const { board } = renderConnectedBoard([q, p]);

    expect(board.current.notes).toEqual([q, p]);
    expect(board.current.connectionStatus).toBe("connected");
  });

  test("StrictMode で購読をやり直しても、描く前に届いていた snapshot を表示する", () => {
    const { socket, connection } = openConnection();
    socket.receiveMessage({ type: "snapshot", notes: [p] });

    const board = renderHook(() => useBoard(connection), {
      reactStrictMode: true,
    }).result;

    expect(board.current.notes).toEqual([p]);
    expect(board.current.connectionStatus).toBe("connected");
  });

  test("snapshot が届くまでは接続の状態が connecting で、届いたら表示する", () => {
    const { socket, connection } = openConnection();
    const board = renderHook(() => useBoard(connection)).result;
    expect(board.current.connectionStatus).toBe("connecting");
    expect(board.current.notes).toEqual([]);

    receive(socket, { type: "snapshot", notes: [p] });

    expect(board.current.connectionStatus).toBe("connected");
    expect(board.current.notes).toEqual([p]);
  });

  test("届いた note.created の付箋を、一覧の最後に表示する", () => {
    const { socket, board } = renderConnectedBoard([p]);

    receive(socket, {
      type: "note.created",
      requestId: "req-other",
      id: "note-r",
      x: 10,
      y: 20,
    });

    expect(board.current.notes).toEqual([
      p,
      { id: "note-r", text: "", x: 10, y: 20 },
    ]);
  });

  test("届いた note.moved で付箋を動かし、一覧の最後に移す", () => {
    const { socket, board } = renderConnectedBoard([p, q]);

    receive(socket, {
      type: "note.moved",
      requestId: "req-other",
      id: "note-p",
      x: 300,
      y: 400,
    });

    expect(board.current.notes).toEqual([q, { ...p, x: 300, y: 400 }]);
  });

  test("届いた note.textUpdated で付箋の文字を変え、一覧の最後に移す", () => {
    const { socket, board } = renderConnectedBoard([p, q]);

    receive(socket, {
      type: "note.textUpdated",
      requestId: "req-other",
      id: "note-p",
      text: "買い物",
    });

    expect(board.current.notes).toEqual([q, { ...p, text: "買い物" }]);
  });

  test("届いた note.deleted で、その付箋だけを消す", () => {
    const { socket, board } = renderConnectedBoard([p, q]);

    receive(socket, {
      type: "note.deleted",
      requestId: "req-other",
      id: "note-p",
    });

    expect(board.current.notes).toEqual([q]);
  });

  test("presence で届いた数を渡す。届くまでは null", () => {
    const { socket, board } = renderConnectedBoard([]);
    expect(board.current.openScreenCount).toBeNull();

    receive(socket, { type: "presence", count: 3 });

    expect(board.current.openScreenCount).toBe(3);
  });

  test("接続が閉じたら、接続の状態を disconnected にする", () => {
    const { socket, board } = renderConnectedBoard([p]);

    act(() => {
      socket.closeByServer();
    });

    expect(board.current.connectionStatus).toBe("disconnected");
  });

  test("描くのをやめたら購読をやめ、そのあと届いたものは接続がためておく", () => {
    const { socket, connection } = openConnection();
    const { unmount } = renderHook(() => useBoard(connection));
    unmount();

    socket.receiveMessage({ type: "presence", count: 2 });
    const events: ConnectionEvent[] = [];
    connection.subscribe((event) => {
      events.push(event);
    });

    expect(events).toEqual([
      { type: "received", message: { type: "presence", count: 2 } },
    ]);
  });
});

describe("付箋の追加", () => {
  test("位置を整数にしてボードの範囲に収めた note.create を送り、結果を待たずに表示に出して、作った id を返す", () => {
    const { socket, board } = renderConnectedBoard([]);

    const id = createNoteOn(board, { x: 3500.4, y: -10 });

    expect(id).toMatch(uuidPattern);
    expect(socket.sentMessages()).toEqual([
      {
        type: "note.create",
        requestId: anyUuid,
        id,
        x: 2800,
        y: 0,
      },
    ]);
    expect(board.current.notes).toEqual([{ id, text: "", x: 2800, y: 0 }]);
  });

  test("追加するたびに、違う id と requestId を作る", () => {
    const { socket, board } = renderConnectedBoard([]);

    const first = createNoteOn(board, { x: 0, y: 0 });
    const second = createNoteOn(board, { x: 0, y: 0 });

    expect(first).not.toBe(second);
    const [firstSent, secondSent] = socket.sentMessages();
    expect(firstSent?.requestId).not.toBe(secondSent?.requestId);
  });

  test("位置が数でないときは、送らずに null を返す", () => {
    const { socket, board } = renderConnectedBoard([]);

    const id = createNoteOn(board, { x: Number.NaN, y: 0 });

    expect(id).toBeNull();
    expect(socket.sentMessages()).toEqual([]);
  });
});

describe("付箋の移動", () => {
  test("位置を整数にしてボードの範囲に収めた note.move を送り、結果を待たずに表示を動かす", () => {
    const { socket, board } = renderConnectedBoard([p, q]);

    act(() => {
      board.current.moveNote("note-p", { x: 300.6, y: 5000 });
    });

    expect(socket.sentMessages()).toEqual([
      {
        type: "note.move",
        requestId: anyUuid,
        id: "note-p",
        x: 301,
        y: 1800,
      },
    ]);
    expect(board.current.notes).toEqual([q, { ...p, x: 301, y: 1800 }]);
  });

  test("範囲に収めたあとの位置が今と同じなら、送らない", () => {
    const { socket, board } = renderConnectedBoard([p, q]);

    act(() => {
      board.current.moveNote("note-p", { x: -50, y: 0.4 });
    });

    expect(socket.sentMessages()).toEqual([]);
    expect(board.current.notes).toEqual([p, q]);
  });

  test("今の位置は、確定待ちの操作を反映した表示中の一覧で比べる", () => {
    const { socket, board } = renderConnectedBoard([p]);

    act(() => {
      board.current.moveNote("note-p", { x: 300, y: 400 });
    });
    act(() => {
      board.current.moveNote("note-p", { x: 300, y: 400 });
    });

    expect(socket.sentMessages()).toHaveLength(1);
  });

  test("表示中の一覧にない id や、数でない位置なら送らない", () => {
    const { socket, board } = renderConnectedBoard([p]);

    act(() => {
      board.current.moveNote("note-x", { x: 300, y: 400 });
      board.current.moveNote("note-p", { x: Number.POSITIVE_INFINITY, y: 0 });
    });

    expect(socket.sentMessages()).toEqual([]);
  });
});

describe("付箋の文字の変更", () => {
  test("note.updateText を送り、結果を待たずに表示を変える", () => {
    const { socket, board } = renderConnectedBoard([p, q]);

    act(() => {
      board.current.updateNoteText("note-p", "買い物\n牛乳");
    });

    expect(socket.sentMessages()).toEqual([
      {
        type: "note.updateText",
        requestId: anyUuid,
        id: "note-p",
        text: "買い物\n牛乳",
      },
    ]);
    expect(board.current.notes).toEqual([q, { ...p, text: "買い物\n牛乳" }]);
  });

  test("今と同じ文字なら送らない", () => {
    const { socket, board } = renderConnectedBoard([p]);

    act(() => {
      board.current.updateNoteText("note-p", "P");
    });

    expect(socket.sentMessages()).toEqual([]);
  });

  test("200字を超える文字なら送らない。200字なら送る", () => {
    const { socket, board } = renderConnectedBoard([p]);

    act(() => {
      board.current.updateNoteText("note-p", "あ".repeat(201));
    });
    expect(socket.sentMessages()).toEqual([]);

    act(() => {
      board.current.updateNoteText("note-p", "あ".repeat(200));
    });
    expect(socket.sentMessages()).toHaveLength(1);
  });

  test("表示中の一覧にない id なら送らない", () => {
    const { socket, board } = renderConnectedBoard([p]);

    act(() => {
      board.current.updateNoteText("note-x", "買い物");
    });

    expect(socket.sentMessages()).toEqual([]);
  });
});

describe("付箋の削除", () => {
  test("note.delete を送り、結果を待たずに表示から消す", () => {
    const { socket, board } = renderConnectedBoard([p, q]);

    act(() => {
      board.current.deleteNote("note-p");
    });

    expect(socket.sentMessages()).toEqual([
      {
        type: "note.delete",
        requestId: anyUuid,
        id: "note-p",
      },
    ]);
    expect(board.current.notes).toEqual([q]);
  });

  test("表示中の一覧にない id なら送らない", () => {
    const { socket, board } = renderConnectedBoard([p]);

    act(() => {
      board.current.deleteNote("note-x");
    });

    expect(socket.sentMessages()).toEqual([]);
  });
});

describe("接続していない間", () => {
  // 閉じたあとは接続も送らずに捨てるので、送るのを止めたのがフックであることを、
  // 接続の send が呼ばれないことで確かめる
  test.each<{
    description: string;
    prepare: (socket: FakeSocket) => void;
  }>([
    { description: "snapshot が届く前", prepare: () => undefined },
    {
      description: "接続が閉じたあと",
      prepare: (socket) => {
        socket.receiveMessage({ type: "snapshot", notes: [p] });
        socket.closeByServer();
      },
    },
  ])("4つの関数は送らず、追加は null を返す（$description）", ({ prepare }) => {
    const { socket, connection } = openConnection();
    prepare(socket);
    const send = vi.spyOn(connection, "send");
    const board = renderHook(() => useBoard(connection)).result;

    const id = createNoteOn(board, { x: 0, y: 0 });
    act(() => {
      board.current.moveNote("note-p", { x: 300, y: 400 });
      board.current.updateNoteText("note-p", "買い物");
      board.current.deleteNote("note-p");
    });

    expect(id).toBeNull();
    expect(send).not.toHaveBeenCalled();
  });
});
