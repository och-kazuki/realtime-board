import {
  type Note,
  type NotesAction,
  notesReducer,
} from "../notes/notesReducer";
import type { ConnectionEvent } from "./boardConnection";
import type { ClientMessage, ServerMessage } from "./messages";

export type ConnectionStatus = "connecting" | "connected" | "disconnected";

export type SyncState = {
  // サーバーから届いた snapshot と結果だけを、届いた順に反映した一覧
  readonly confirmedNotes: readonly Note[];
  // 送ったが、まだ結果も error も届いていない自分の操作。送った順に並べる
  readonly pendingOperations: readonly ClientMessage[];
  readonly connectionStatus: ConnectionStatus;
  readonly openScreenCount: number | null;
};

export type SyncAction =
  ConnectionEvent | { type: "sent"; operation: ClientMessage };

export const initialSyncState: SyncState = {
  confirmedNotes: [],
  pendingOperations: [],
  connectionStatus: "connecting",
  openScreenCount: null,
};

export function syncReducer(state: SyncState, action: SyncAction): SyncState {
  switch (action.type) {
    // ボードのフックは接続していないときは送らない。ただ、閉じた知らせを反映した画面を描き直す前に
    // 操作されると、フックはまだ connected だと見て sent を渡す。結果が届かない操作を表示に残さない
    // ため、ここでも加えない。
    case "sent":
      if (state.connectionStatus !== "connected") {
        return state;
      }
      return {
        ...state,
        pendingOperations: [...state.pendingOperations, action.operation],
      };
    case "received":
      return applyServerMessage(state, action.message);
    // つなぎ直さないので、確定待ちの操作の結果はもう届かない。受け付けられたか分からない操作を
    // 表示に残さないために捨てる。
    case "closed":
      return {
        ...state,
        connectionStatus: "disconnected",
        pendingOperations: [],
      };
  }
}

// 確定待ちの操作も表示に出す。自分の操作をサーバーの結果を待たずに表示し、追加した付箋に
// すぐ文字を入力できるようにするため（ADR-021）。
export function buildDisplayedNotes(state: SyncState): readonly Note[] {
  return state.pendingOperations
    .map(toNotesAction)
    .reduce<readonly Note[]>(notesReducer, state.confirmedNotes);
}

function applyServerMessage(
  state: SyncState,
  message: ServerMessage,
): SyncState {
  switch (message.type) {
    // WebSocket が開いたときではなく、snapshot が届いたときに connected にする。snapshot が
    // 届くまでは付箋の一覧がなく、操作しても反映する先がないため。
    case "snapshot":
      return {
        ...state,
        confirmedNotes: notesReducer(state.confirmedNotes, {
          type: "notesReplaced",
          notes: message.notes,
        }),
        connectionStatus: "connected",
      };
    case "note.created":
      return applyResult(state, message.requestId, {
        type: "noteCreated",
        id: message.id,
        x: message.x,
        y: message.y,
      });
    case "note.moved":
      return applyResult(state, message.requestId, {
        type: "noteMoved",
        id: message.id,
        x: message.x,
        y: message.y,
      });
    case "note.textUpdated":
      return applyResult(state, message.requestId, {
        type: "noteTextUpdated",
        id: message.id,
        text: message.text,
      });
    case "note.deleted":
      return applyResult(state, message.requestId, {
        type: "noteDeleted",
        id: message.id,
      });
    case "error":
      return {
        ...state,
        pendingOperations: withoutRequest(
          state.pendingOperations,
          message.requestId,
        ),
      };
    case "presence":
      return { ...state, openScreenCount: message.count };
  }
}

// 自分の操作の結果でも、確定待ちの操作を一覧へ移すのではなく、届いた結果のほうを反映する。
// ほかの人の操作と入れ違ったときも、確定した一覧をサーバーと同じ順番で作るため。
function applyResult(
  state: SyncState,
  requestId: string,
  action: NotesAction,
): SyncState {
  return {
    ...state,
    confirmedNotes: notesReducer(state.confirmedNotes, action),
    pendingOperations: withoutRequest(state.pendingOperations, requestId),
  };
}

function withoutRequest(
  operations: readonly ClientMessage[],
  requestId: string,
): readonly ClientMessage[] {
  return operations.filter((operation) => operation.requestId !== requestId);
}

function toNotesAction(operation: ClientMessage): NotesAction {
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
