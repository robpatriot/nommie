# 22. The front end is a static single-page app

Status: accepted, on 2026-12-13

## Context
The version this one replaces built its front end on a framework with a
server of its own. That server stood between the browser and the back
end, and held a session beside the back end's.

## Decision
The front end is a React and TypeScript app built with Vite into static
files.

- The page loads as an empty shell and fetches everything from the
  server through the API.
- The browser calls the server directly for everything. Nothing stands
  between them but a proxy.
- No Node server runs in production, and the Go server serves no static
  files.

## Alternatives rejected
- **A framework that renders on a server of its own.** A second server
  to run and deploy, and a second place for a session and for reading
  data.

## Consequences
- Production runs one kind of server.
- The page still loads while no server is up, so it can show that it is
  reconnecting.
- Nothing is rendered before the page's code runs: every screen waits
  for a call. The site is used signed in, so nothing is lost to search
  engines.
- The page and the API must share an origin for the session cookie, so
  development needs a proxy from the dev server to the Go server.
