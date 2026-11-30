import type { ConnectionStatus } from "../sync/syncReducer";
import "./ConnectionOverlay.css";

type ConnectionOverlayProps = {
  readonly status: Exclude<ConnectionStatus, "connected">;
};

const messages = {
  connecting: "サーバーに接続しています",
  disconnected:
    "サーバーとの接続が切れました。ページを再読み込みすると、つなぎ直します",
} as const satisfies Record<ConnectionOverlayProps["status"], string>;

// 付箋の部品を1つずつ操作できなくする代わりに、ボードの領域ごと覆って押せなくする
export function ConnectionOverlay({ status }: ConnectionOverlayProps) {
  return (
    <div className="connection-overlay" role="status">
      <p className="connection-overlay-message">{messages[status]}</p>
    </div>
  );
}
