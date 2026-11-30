import { useEffect, useMemo, useReducer } from "react";
import type { BoardConnection } from "../sync/boardConnection";
import type { ClientMessage } from "../sync/messages";
import {
  type ConnectionStatus,
  buildDisplayedNotes,
  initialSyncState,
  syncReducer,
} from "../sync/syncReducer";
import type { Note } from "./notesReducer";
import { type NotePosition, toPositionOnBoard } from "./position";
import { exceedsNoteTextLimit } from "./text";

export type Board = {
  readonly notes: readonly Note[];
  readonly connectionStatus: ConnectionStatus;
  readonly openScreenCount: number | null;
  // 追加しなかったときは null を返す
  readonly createNote: (position: NotePosition) => string | null;
  readonly moveNote: (id: string, position: NotePosition) => void;
  readonly updateNoteText: (id: string, text: string) => void;
  readonly deleteNote: (id: string) => void;
};

// 画面の部品は付箋について、このフックだけを使い、接続や状態の関数を直接使わない。
// 付箋の操作をメッセージにして送るのを、このフックの中だけにするため（M2-AC-17）。
export function useBoard(connection: BoardConnection): Board {
  const [state, dispatch] = useReducer(syncReducer, initialSyncState);
  const notes = useMemo(() => buildDisplayedNotes(state), [state]);
  const isConnected = state.connectionStatus === "connected";

  useEffect(() => connection.subscribe(dispatch), [connection]);

  function send(operation: ClientMessage): void {
    connection.send(operation);
    dispatch({ type: "sent", operation });
  }

  function findNote(id: string): Note | undefined {
    return notes.find((note) => note.id === id);
  }

  // サーバーは範囲の外の位置を収めずに受け付けないので（ADR-017）、送る前に収める。
  // id と requestId を作る crypto.randomUUID() は、HTTPS か localhost で開いたときにしか使えない
  // （https://developer.mozilla.org/en-US/docs/Web/API/Crypto/randomUUID ）。
  // M2 も localhost で開くので足りるが、HTTP でほかのパソコンから開くときは使えない。
  function createNote(requested: NotePosition): string | null {
    const position = toPositionOnBoard(requested);
    if (!isConnected || position === null) {
      return null;
    }
    const id = crypto.randomUUID();
    send({
      type: "note.create",
      requestId: crypto.randomUUID(),
      id,
      ...position,
    });
    return id;
  }

  // 今と同じ位置や同じ文字なら送らない。送ると付箋が一番上に移り、つまみを押しただけのときや
  // 文字を変えずに確定したときにも重なりの順番が変わるため。比べるのは、利用者が見ている
  // 表示中の一覧（確定待ちの操作を反映したもの）。
  function moveNote(id: string, requested: NotePosition): void {
    const note = findNote(id);
    const position = toPositionOnBoard(requested);
    if (!isConnected || note === undefined || position === null) {
      return;
    }
    if (note.x === position.x && note.y === position.y) {
      return;
    }
    send({
      type: "note.move",
      requestId: crypto.randomUUID(),
      id,
      ...position,
    });
  }

  function updateNoteText(id: string, text: string): void {
    const note = findNote(id);
    if (!isConnected || note === undefined || note.text === text) {
      return;
    }
    if (exceedsNoteTextLimit(text)) {
      return;
    }
    send({
      type: "note.updateText",
      requestId: crypto.randomUUID(),
      id,
      text,
    });
  }

  function deleteNote(id: string): void {
    if (!isConnected || findNote(id) === undefined) {
      return;
    }
    send({ type: "note.delete", requestId: crypto.randomUUID(), id });
  }

  return {
    notes,
    connectionStatus: state.connectionStatus,
    openScreenCount: state.openScreenCount,
    createNote,
    moveNote,
    updateNoteText,
    deleteNote,
  };
}
