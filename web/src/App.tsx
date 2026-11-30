import { useRef, useState } from "react";
import "./App.css";
import { BoardSurface } from "./components/BoardSurface";
import { ConnectionOverlay } from "./components/ConnectionOverlay";
import { calculateNotePositionAtCenter } from "./notes/position";
import { useBoard } from "./notes/useBoard";
import type { BoardConnection } from "./sync/boardConnection";

export function App({ connection }: { connection: BoardConnection }) {
  const {
    notes,
    connectionStatus,
    openScreenCount,
    createNote,
    moveNote,
    updateNoteText,
    deleteNote,
  } = useBoard(connection);
  const viewportRef = useRef<HTMLElement>(null);
  const [startedEditingNoteId, setEditingNoteId] = useState<string | null>(
    null,
  );
  const isConnected = connectionStatus === "connected";
  // 接続が切れたら編集を終え、入力していた文字は確定せずに捨てる。送れない文字を入力欄に残すと、
  // 確定できるように見えてしまうため。
  const editingNoteId = isConnected ? startedEditingNoteId : null;

  function createNoteAtViewCenter() {
    const viewport = viewportRef.current;
    if (viewport === null) {
      return;
    }
    // ボードを領域の左上に余白なしで置いているので、スクロールの位置がそのまま、
    // 見えている範囲の左上のボードの上での位置になる。領域に余白を足すときは、ここも直す。
    const id = createNote(
      calculateNotePositionAtCenter({
        left: viewport.scrollLeft,
        top: viewport.scrollTop,
        width: viewport.clientWidth,
        height: viewport.clientHeight,
      }),
    );
    setEditingNoteId(id);
  }

  function confirmEditing(id: string, text: string) {
    updateNoteText(id, text);
    setEditingNoteId(null);
  }

  function cancelEditing() {
    setEditingNoteId(null);
  }

  function deleteNoteAndEndEditing(id: string) {
    deleteNote(id);
    if (id === editingNoteId) {
      setEditingNoteId(null);
    }
  }

  return (
    <div className="app">
      <header className="top-bar">
        <h1 className="app-name">リアルタイム共有ボード</h1>
        <div className="top-bar-actions">
          {isConnected && openScreenCount !== null && (
            <p className="open-screen-count">
              {openScreenCount}人が開いています
            </p>
          )}
          <button
            type="button"
            className="add-note-button"
            disabled={!isConnected}
            onClick={createNoteAtViewCenter}
          >
            付箋を追加
          </button>
        </div>
      </header>
      <div className="board-area">
        <main ref={viewportRef} className="board-viewport">
          <BoardSurface
            notes={notes}
            editingNoteId={editingNoteId}
            onMoveNote={moveNote}
            onDeleteNote={deleteNoteAndEndEditing}
            onStartEditing={setEditingNoteId}
            onConfirmEditing={confirmEditing}
            onCancelEditing={cancelEditing}
          />
        </main>
        {!isConnected && <ConnectionOverlay status={connectionStatus} />}
      </div>
    </div>
  );
}
