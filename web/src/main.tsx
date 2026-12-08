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

createRoot(root).render(
  <StrictMode>
    {createApp({
      transport: networkTransport(),
      signOut,
      languages: navigator.languages,
    })}
  </StrictMode>,
);
