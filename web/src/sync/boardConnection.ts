import type { ClientMessage, ServerMessage } from "./messages";

export type ConnectionEvent =
  { type: "received"; message: ServerMessage } | { type: "closed" };

export type ConnectionListener = (event: ConnectionEvent) => void;

export type Unsubscribe = () => void;

export type BoardConnection = {
  readonly send: (message: ClientMessage) => void;
  readonly subscribe: (listener: ConnectionListener) => Unsubscribe;
};

// 接続が使う WebSocket の機能だけを並べる。テストで偽の WebSocket を渡せるようにするため。
export type BoardSocket = {
  send(data: string): void;
  onopen: ((event: Event) => void) | null;
  onmessage: ((event: MessageEvent) => void) | null;
  onclose: ((event: CloseEvent) => void) | null;
};

export function toBoardSocketUrl(page: {
  readonly protocol: string;
  readonly host: string;
}): string {
  const scheme = page.protocol === "https:" ? "wss:" : "ws:";
  return `${scheme}//${page.host}/ws`;
}

export function openBoardConnection(
  url: string,
  createSocket: (url: string) => BoardSocket = (url) => new WebSocket(url),
): BoardConnection {
  let isOpen = false;
  const listeners = new Set<ConnectionListener>();
  // 接続は React で画面を描く前に開くので、ボードのフックが購読を始める前に snapshot が
  // 届くことがある。捨てると画面がずっと「接続しています」のままになるので、ためておく。
  const undeliveredEvents: ConnectionEvent[] = [];

  function deliver(event: ConnectionEvent): void {
    if (listeners.size === 0) {
      undeliveredEvents.push(event);
      return;
    }
    for (const listener of listeners) {
      listener(event);
    }
  }

  const socket = createSocket(url);
  socket.onopen = () => {
    isOpen = true;
  };
  socket.onmessage = (event) => {
    const message = parseServerMessage(event.data);
    if (message === null) {
      console.warn(
        "サーバーから届いたメッセージを読めないので捨てました",
        event.data,
      );
      return;
    }
    deliver({ type: "received", message });
  };
  // つなぎ直さない（M2 の要件）。閉じたときのコードも、どれでも同じに扱うので見ない。
  socket.onclose = () => {
    isOpen = false;
    deliver({ type: "closed" });
  };

  return {
    // 開く前と閉じたあとの操作は、ためずに捨てる。ボードのフックは snapshot が届くまで送らず、
    // 閉じたあとはつなぎ直さないので、ためても送れるときが来ないため。
    send(message) {
      if (!isOpen) {
        return;
      }
      socket.send(JSON.stringify(message));
    },
    subscribe(listener) {
      listeners.add(listener);
      for (const event of undeliveredEvents.splice(0)) {
        listener(event);
      }
      return () => {
        listeners.delete(listener);
      };
    },
  };
}

// 型は実行時に残らないので、種類の一覧を別に書く。Record にしておくと、ServerMessage に
// 種類を足して一覧に書き漏らしたときに、型の検査で失敗する。
const serverMessageTypes: Record<ServerMessage["type"], true> = {
  snapshot: true,
  "note.created": true,
  "note.moved": true,
  "note.textUpdated": true,
  "note.deleted": true,
  presence: true,
  error: true,
};

// type のほかの項目は確かめない。サーバーは取り決めどおりに作ったメッセージだけを送るので、
// 項目まで確かめても、サーバーの誤りを見つけることにしか役立たないため。
function parseServerMessage(data: unknown): ServerMessage | null {
  if (typeof data !== "string") {
    return null;
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(data);
  } catch {
    return null;
  }
  if (
    typeof parsed !== "object" ||
    parsed === null ||
    !("type" in parsed) ||
    typeof parsed.type !== "string" ||
    !Object.hasOwn(serverMessageTypes, parsed.type)
  ) {
    return null;
  }
  return parsed as ServerMessage;
}
