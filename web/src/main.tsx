import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { signOut } from "./api/auth";
import { networkTransport } from "./api/client";
import { createApp } from "./app/createApp";
import "./styles/tokens.css";
import "./styles/global.css";

const root = document.getElementById("root");
if (!root) {
  throw new Error("index.html has no #root element");
}

// The table's gallery is for development only. The condition is false in a
// production build, which therefore leaves the gallery out altogether.
if (import.meta.env.DEV && location.pathname === "/dev/table") {
  const { TableGallery } = await import("./dev/TableGallery");
  createRoot(root).render(
    <StrictMode>
      <TableGallery search={location.search} />
    </StrictMode>,
  );
} else {
  createRoot(root).render(
    <StrictMode>
      {createApp({
        transport: networkTransport(),
        signOut,
        languages: navigator.languages,
      })}
    </StrictMode>,
  );
}
