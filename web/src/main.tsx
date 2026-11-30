import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "./index.css";
import { App } from "./App";
import { openBoardConnection, toBoardSocketUrl } from "./sync/boardConnection";

const rootElement = document.getElementById("root");
if (rootElement === null) {
  throw new Error("画面を描く場所（id が root の要素）が見つからない");
}

// 接続は React の外で1つだけ作る。開発中の StrictMode は effect を2回動かすので、effect の中で
// 作ると接続が2つでき、開いている画面の数が一瞬増えて見えるため。
const connection = openBoardConnection(toBoardSocketUrl(window.location));

createRoot(rootElement).render(
  <StrictMode>
    <App connection={connection} />
  </StrictMode>,
);
