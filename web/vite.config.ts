import react from "@vitejs/plugin-react";
import { loadEnv } from "vite";
import { configDefaults, defineConfig } from "vitest/config";
import { stampBuildId } from "./src/build/buildId";

export default defineConfig(({ mode }) => {
  // A worktree's dev server has a port of its own: scripts/dev-env sets the
  // offset. It fails if that port is taken: PUBLIC_URL names it, and the next
  // one may be another checkout's.
  const env = loadEnv(mode, ".", ["WORKTREE_", "LISTEN_ADDR"]);
  const portOffset = Number(env.WORKTREE_PORT_OFFSET ?? 0);
  // The Go server, where scripts/dev-env has put it for this checkout.
  const backend = `http://${env.LISTEN_ADDR ?? "localhost:8080"}`;

  return {
    plugins: [
      react(),
      // Stamps the page once it is finished, so that its id changes exactly
      // when one of the files it names does. Vite's HTML hooks are too early:
      // Vite fills in the names of files the page links to directly, such as
      // an icon, only after they have run.
      {
        name: "nommie-build-id",
        apply: "build",
        enforce: "post",
        generateBundle(_, bundle) {
          const page = bundle["index.html"];
          if (page?.type !== "asset") {
            throw new Error("The build has no index.html to stamp");
          }
          const html =
            typeof page.source === "string"
              ? page.source
              : new TextDecoder().decode(page.source);
          page.source = stampBuildId(html);
        },
      },
    ],
    server: {
      port: 5173 + portOffset,
      strictPort: true,
      // The page and the API share this origin, as they share Caddy's in
      // production, so the session cookie is the page's. The Origin header
      // passes unchanged for the server's cross-site check, and no
      // X-Forwarded-For is added: the server trusts no proxy in development.
      proxy: {
        "/api": { target: backend, changeOrigin: false, xfwd: false },
      },
    },
    test: {
      environment: "node",
      setupFiles: ["src/test/setup.ts"],
      // The browser test runs under Playwright, against local staging.
      exclude: [...configDefaults.exclude, "e2e/**"],
      // Styles are left out of tests, except the tokens a test reads as
      // text to check their contrast.
      css: { include: [/tokens\.css\?raw$/] },
    },
  };
});
