import { afterEach, describe, expect, test, vi } from "vitest";
import {
  type BoardConnection,
  type BoardSocket,
  type ConnectionEvent,
  openBoardConnection,
  toBoardSocketUrl,
} from "./boardConnection";
import type { ClientMessage, ServerMessage } from "./messages";

class FakeSocket implements BoardSocket {
  readonly sentData: string[] = [];
  onopen: ((event: Event) => void) | null = null;
  onmessage: ((event: MessageEvent) => void) | null = null;
  onclose: ((event: CloseEvent) => void) | null = null;

  send(data: string): void {
    this.sentData.push(data);
  }

  open(): void {
    this.onopen?.(new Event("open"));
  }

  receive(data: unknown): void {
    this.onmessage?.(new MessageEvent("message", { data }));
  }

  receiveMessage(message: ServerMessage): void {
    this.receive(JSON.stringify(message));
  }

  closeByServer(): void {
    this.onclose?.(new CloseEvent("close", { code: 1013 }));
  }
}

function openWithFakeSocket(): {
  socket: FakeSocket;
  connection: BoardConnection;
} {
  const socket = new FakeSocket();
  const connection = openBoardConnection(
    "ws://localhost:5173/ws",
    () => socket,
  );
  return { socket, connection };
}

function subscribeAndCollect(connection: BoardConnection): ConnectionEvent[] {
  const events: ConnectionEvent[] = [];
  connection.subscribe((event) => {
    events.push(event);
  });
  return events;
}

const noteId = "9f2e4c1a-3b5d-4e6f-8a7b-0c1d2e3f4a5b";
const snapshot: ServerMessage = {
  type: "snapshot",
  notes: [{ id: noteId, text: "", x: 10, y: 20 }],
};
const presence: ServerMessage = { type: "presence", count: 2 };
const createNote: ClientMessage = {
  type: "note.create",
  requestId: "5b0c7d8e-1f2a-4b3c-9d4e-5f6a7b8c9d0e",
  id: noteId,
  x: 10,
  y: 20,
};

afterEach(() => {
  vi.restoreAllMocks();
});

describe("つなぐ先", () => {
  test("http: で開いたページからは、同じホストの /ws に ws: でつなぐ", () => {
    expect(
      toBoardSocketUrl({ protocol: "http:", host: "localhost:5173" }),
    ).toBe("ws://localhost:5173/ws");
  });

  test("https: で開いたページからは、同じホストの /ws に wss: でつなぐ", () => {
    expect(
      toBoardSocketUrl({ protocol: "https:", host: "board.example" }),
    ).toBe("wss://board.example/ws");
  });

  test("渡した URL で WebSocket を1つだけ作る", () => {
    const createSocket = vi.fn<(url: string) => BoardSocket>(
      () => new FakeSocket(),
    );

    openBoardConnection("ws://localhost:5173/ws", createSocket);

    expect(createSocket).toHaveBeenCalledExactlyOnceWith(
      "ws://localhost:5173/ws",
    );
  });
});

describe("届いたものを渡す", () => {
  test("購読している間に届いたメッセージと閉じた知らせを、届いたときに渡す", () => {
    const { socket, connection } = openWithFakeSocket();
    const events = subscribeAndCollect(connection);

    socket.open();
    socket.receiveMessage(snapshot);
    expect(events).toEqual([{ type: "received", message: snapshot }]);

    socket.closeByServer();
    expect(events).toEqual([
      { type: "received", message: snapshot },
      { type: "closed" },
    ]);
  });

  test("購読する前に届いたメッセージと閉じた知らせを、購読したときに届いた順に渡す", () => {
    const { socket, connection } = openWithFakeSocket();
    socket.open();
    socket.receiveMessage(snapshot);
    socket.receiveMessage(presence);
    socket.closeByServer();

    const events = subscribeAndCollect(connection);

    expect(events).toEqual([
      { type: "received", message: snapshot },
      { type: "received", message: presence },
      { type: "closed" },
    ]);
  });

  // 開発中の StrictMode は、ボードのフックの購読を一度やめさせてから、もう一度購読させる
  test("ためていたものは一度だけ渡し、購読をやめている間に届いたものは次に購読した側に渡す", () => {
    const { socket, connection } = openWithFakeSocket();
    socket.open();
    socket.receiveMessage(snapshot);
    const firstEvents: ConnectionEvent[] = [];
    const unsubscribe = connection.subscribe((event) => {
      firstEvents.push(event);
    });
    unsubscribe();

    socket.receiveMessage(presence);
    const secondEvents = subscribeAndCollect(connection);

    expect(firstEvents).toEqual([{ type: "received", message: snapshot }]);
    expect(secondEvents).toEqual([{ type: "received", message: presence }]);
  });

  test("購読をやめた側には、そのあと届いたものを渡さない", () => {
    const { socket, connection } = openWithFakeSocket();
    const stoppedEvents: ConnectionEvent[] = [];
    const unsubscribe = connection.subscribe((event) => {
      stoppedEvents.push(event);
    });
    const activeEvents = subscribeAndCollect(connection);
    unsubscribe();

    socket.open();
    socket.receiveMessage(snapshot);

    expect(stoppedEvents).toEqual([]);
    expect(activeEvents).toEqual([{ type: "received", message: snapshot }]);
  });

  test.each<ServerMessage>([
    snapshot,
    { type: "note.created", requestId: "r1", id: noteId, x: 10, y: 20 },
    { type: "note.moved", requestId: "r2", id: noteId, x: 30, y: 40 },
    { type: "note.textUpdated", requestId: "r3", id: noteId, text: "買い物" },
    { type: "note.deleted", requestId: "r4", id: noteId },
    presence,
    {
      type: "error",
      requestId: "r5",
      code: "not_found",
      message: "付箋がありません",
    },
  ])("取り決めにある $type を渡す", (message) => {
    const { socket, connection } = openWithFakeSocket();
    const events = subscribeAndCollect(connection);
    socket.open();

    socket.receiveMessage(message);

    expect(events).toEqual([{ type: "received", message }]);
  });

  test("読めないメッセージを捨てたあとも、続けて届いたものを渡す", () => {
    vi.spyOn(console, "warn").mockImplementation(() => undefined);
    const { socket, connection } = openWithFakeSocket();
    const events = subscribeAndCollect(connection);
    socket.open();

    socket.receive("{");
    socket.receiveMessage(snapshot);

    expect(events).toEqual([{ type: "received", message: snapshot }]);
  });
});

describe("読めないメッセージは、渡さずに捨ててコンソールに出す", () => {
  test.each([
    {
      description: "JSON として読めないメッセージ",
      data: '{"type":"snapshot"',
    },
    { description: "中身が null のメッセージ", data: "null" },
    { description: "中身が配列のメッセージ", data: '[{"type":"snapshot"}]' },
    { description: "中身が文字列のメッセージ", data: '"snapshot"' },
    { description: "type のないメッセージ", data: '{"notes":[]}' },
    { description: "type が文字列でないメッセージ", data: '{"type":1}' },
    {
      description: "画面からサーバーへ送る種類のメッセージ",
      data: JSON.stringify(createNote),
    },
    {
      description: "type がオブジェクトの元から持つ名前のメッセージ",
      data: '{"type":"toString"}',
    },
    { description: "バイナリのメッセージ", data: new ArrayBuffer(8) },
  ])("$description", ({ data }) => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => undefined);
    const { socket, connection } = openWithFakeSocket();
    const events = subscribeAndCollect(connection);
    socket.open();

    socket.receive(data);

    expect(events).toEqual([]);
    expect(warn).toHaveBeenCalledOnce();
  });
});

describe("送る", () => {
  test("開いている間は、メッセージを JSON にして送る", () => {
    const { socket, connection } = openWithFakeSocket();
    socket.open();

    connection.send(createNote);

    expect(socket.sentData.map((data) => JSON.parse(data) as unknown)).toEqual([
      createNote,
    ]);
  });

  test("開く前に送ろうとしたものは捨て、開いたあとにも送らない", () => {
    const { socket, connection } = openWithFakeSocket();

    connection.send(createNote);
    socket.open();

    expect(socket.sentData).toEqual([]);
  });

  test("閉じたあとは送らない", () => {
    const { socket, connection } = openWithFakeSocket();
    socket.open();
    socket.closeByServer();

    connection.send(createNote);

    expect(socket.sentData).toEqual([]);
  });
});
