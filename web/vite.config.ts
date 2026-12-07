import react from "@vitejs/plugin-react";
import { loadEnv } from "vite";
import { defineConfig } from "vitest/config";

export default defineConfig(({ mode }) => {
  // A worktree's dev server has a port of its own: scripts/dev-env sets the
  // offset. It fails if that port is taken, because moving to the next one
  // would land on another checkout's.
  const env = loadEnv(mode, ".", "WORKTREE_");
  const portOffset = Number(env.WORKTREE_PORT_OFFSET ?? 0);

  return {
    plugins: [react()],
    server: {
      port: 5173 + portOffset,
      strictPort: portOffset > 0,
    },
    test: {
      environment: "jsdom",
      setupFiles: ["src/test/setup.ts"],
    },
  };
});
