import react from "@vitejs/plugin-react";
import { defineConfig } from "vitest/config";

export default defineConfig({
  plugins: [react()],
  server: {
    proxy: {
      // 画面は、ページと同じホストの /ws につなぐ。開発のときは、それを Go のサーバーへ中継する。
      // rewriteWsOrigin は付けない。付けると Origin が中継先に合わせて書き換えられ、
      // サーバーで接続元を確かめられなくなるため。
      "/ws": { target: "http://127.0.0.1:8080", ws: true },
    },
  },
  test: {
    environment: "jsdom",
    setupFiles: ["./src/test/setup.ts"],
    // 既定では CSS ファイルを読み込まず、改行を表示するスタイルのように
    // CSS ファイルで付けるものをテストで確かめられないため。
    css: true,
  },
});
