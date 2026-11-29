import type { Note } from "../notes/notesReducer";

export type ClientMessage =
  | {
      type: "note.create";
      requestId: string;
      id: string;
      x: number;
      y: number;
    }
  | { type: "note.move"; requestId: string; id: string; x: number; y: number }
  | { type: "note.updateText"; requestId: string; id: string; text: string }
  | { type: "note.delete"; requestId: string; id: string };

export type ServerMessage =
  | { type: "snapshot"; notes: readonly Note[] }
  | {
      type: "note.created";
      requestId: string;
      id: string;
      x: number;
      y: number;
    }
  | { type: "note.moved"; requestId: string; id: string; x: number; y: number }
  | { type: "note.textUpdated"; requestId: string; id: string; text: string }
  | { type: "note.deleted"; requestId: string; id: string }
  | { type: "presence"; count: number }
  | {
      type: "error";
      requestId: string;
      code: "invalid" | "already_exists" | "not_found";
      message: string;
    };
