# Streaming spike

Throwaway code for step 2 of the build order (D-51): a Connect stream from a
browser through Caddy to Go. This branch is never merged. Its findings are
recorded in `docs/rewrite/decisions.md` on `main`.

## Run it

Needs Go, pnpm, `buf` and Docker.

    buf generate
    CGO_ENABLED=0 go build -o bin/server ./server
    (cd web && pnpm install && pnpm run build)
    docker compose up -d

- https://localhost:8443/ uses HTTP/2; https://localhost:8444/ is limited to
  HTTP/1.1. The certificate is issued by Caddy's local authority, so the
  browser warns.
- `?format=json` switches the encoding; `?silence=6000` sets how long the page
  waits in silence before it reconnects.

## Scenarios

    (cd test && pnpm install && pnpm exec playwright install chromium && node run.mjs)

By hand, with the page open:

    docker pause spike-caddy-1      # dead-but-open connection
    docker unpause spike-caddy-1
    docker kill -s TERM spike-backend-1 && docker start spike-backend-1

Stop everything with `docker compose down`.
