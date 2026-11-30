import type { BoardSocket } from "../sync/boardConnection";
import type { ClientMessage, ServerMessage } from "../sync/messages";

// 接続に渡す偽の WebSocket。テストからサーバーの側の出来事（開いた、届いた、閉じた）を起こし、
// 接続が送ったものを sentData に残す。
export class FakeSocket implements BoardSocket {
  readonly sentData: string[] = [];
  onopen: ((event: Event) => void) | null = null;
  onmessage: ((event: MessageEvent) => void) | null = null;
  onclose: ((event: CloseEvent) => void) | null = null;

  send(data: string): void {
    this.sentData.push(data);
  }

  // 送ったものを JSON から読む。形を確かめるのはテストの期待値に任せる。
  sentMessages(): ClientMessage[] {
    return this.sentData.map((data) => JSON.parse(data) as ClientMessage);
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
