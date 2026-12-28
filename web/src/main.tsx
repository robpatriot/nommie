import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { signOut, signOutEverywhere } from "./api/auth";
import { buildIdOf } from "./api/build";
import { networkTransport } from "./api/client";
import { createApp } from "./app/createApp";
import "./styles/tokens.css";
import "./styles/global.css";
import "./styles/oldtime.css";

const root = document.getElementById("root");
if (!root) {
  throw new Error("index.html has no #root element");
}

// The galleries are for development only. The condition is false in a
// production build, which therefore leaves them out altogether.
// Every gallery is under /dev/, and none follows the browser's copy.
if (import.meta.env.DEV && location.pathname.startsWith("/dev/")) {
  const { applyGalleryLook } = await import("./dev/galleryLook");
  applyGalleryLook(location.search);
}
if (import.meta.env.DEV && location.pathname === "/dev/table") {
  const { TableGallery } = await import("./dev/TableGallery");
  createRoot(root).render(
    <StrictMode>
      <TableGallery search={location.search} />
    </StrictMode>,
  );
} else if (import.meta.env.DEV && location.pathname === "/dev/setup") {
  const { SetupGallery } = await import("./dev/SetupGallery");
  createRoot(root).render(
    <StrictMode>
      <SetupGallery search={location.search} />
    </StrictMode>,
  );
} else if (import.meta.env.DEV && location.pathname === "/dev/gameover") {
  const { GameOverGallery } = await import("./dev/GameOverGallery");
  createRoot(root).render(
    <StrictMode>
      <GameOverGallery search={location.search} />
    </StrictMode>,
  );
} else if (import.meta.env.DEV && location.pathname === "/dev/history") {
  const { HistoryGallery } = await import("./dev/HistoryGallery");
  createRoot(root).render(
    <StrictMode>
      <HistoryGallery search={location.search} />
    </StrictMode>,
  );
} else if (import.meta.env.DEV && location.pathname === "/dev/stats") {
  const { StatsGallery } = await import("./dev/StatsGallery");
  createRoot(root).render(
    <StrictMode>
      <StatsGallery search={location.search} />
    </StrictMode>,
  );
} else if (import.meta.env.DEV && location.pathname === "/dev/admin") {
  const { AdminGallery } = await import("./dev/AdminGallery");
  createRoot(root).render(
    <StrictMode>
      <AdminGallery search={location.search} />
    </StrictMode>,
  );
} else if (import.meta.env.DEV && location.pathname === "/dev/messages") {
  const { MessageGallery } = await import("./dev/MessageGallery");
  createRoot(root).render(
    <StrictMode>
      <MessageGallery search={location.search} />
    </StrictMode>,
  );
} else {
  createRoot(root).render(
    <StrictMode>
      {createApp({
        transport: networkTransport(),
        build: buildIdOf(document.documentElement.outerHTML) ?? "",
        signOut,
        signOutEverywhere,
        languages: navigator.languages,
      })}
    </StrictMode>,
  );
}
