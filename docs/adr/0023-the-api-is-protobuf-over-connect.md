# 23. The API is defined in protobuf and served with Connect

Status: accepted, on 2026-12-13

## Context
The page and the server need one definition of the calls between them,
with types generated for Go and for TypeScript, and server streams that
reach a browser through a proxy.

## Decision
- The API is defined in protobuf, and its Go and TypeScript code is
  generated from the definitions.
- Connect is the RPC layer: `connect-go` on the server and `connect-es`
  in the browser. Buf lints the definitions, generates the code and
  checks a change for breaking a page already loaded.
- The server accepts the binary and the JSON encoding.
- Error codes, the parameters of their messages and the trace id are
  defined in protobuf too, and travel in Connect's error details.

Before anything was built on it, a spike proved a long-lived server
stream from a browser through Caddy: the proxy did not buffer it, a
forced drop of the network was recovered from, and two streams shared a
tab with unary calls.

## Alternatives rejected
- **gRPC-Web.** It needs a translating proxy. Connect's handlers are
  plain `net/http`, and its calls can be made with ordinary HTTP tools.

## Consequences
- A change to the API is a change to the definitions, and the code on
  both sides is generated again.
- The page can use the JSON encoding, which reads in a browser's network
  tab; binary is a change of one option.
- The same server still answers gRPC and gRPC-Web clients, so the choice
  is cheap to go back on.
- Connect answers some malformed requests itself, before the server's
  code sees them.
