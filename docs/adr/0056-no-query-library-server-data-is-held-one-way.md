# 56. No query library: the page holds server data one way

Status: accepted, on 2026-12-18

## Context
Almost all of the page's data arrives on server streams. The server pushes
every change as a whole state (record 17), so nothing the page holds goes
stale and nothing needs invalidating: the stream is the cache. What is
left is a few paged lists (the finished games, the admin's users and the
audit log), each read on one page and never refreshed in the background,
and two changes (granting and revoking the admin role). After either
change the row takes the user the server answered with, and the search
is not run again, so the admin keeps their place.

A query library such as TanStack Query is the usual way a React app holds
server data. It brings its own cache, retries and background refetching.

## Decision
- No query library. Every piece of server data is held one way: a plain
  object made outside React that components subscribe to, or, for a
  request answered once, a small hook in the same style. The hook holds
  the loading state, the answer or the error, and ignores an answer that
  comes too late.
- Errors and retries follow the app's own rules, the same for every kind
  of data: the back-off with the reconnecting indicator, an error toast for
  a failed action, and an error with a retry button for a page that cannot
  load.

## Alternatives rejected
- **A query library for request-and-response data alone.** The app would
  hold server data two ways for two kinds of feature, and the library's
  retry and refetch defaults would each have to be overridden to match the
  app's rules.
- **A query library for everything, the streams included.** The streams
  would still need all their own code: the stream's life, the back-off,
  versions, pending moves and holds. Each message would then be pushed
  into the library's cache, whose own refetching and garbage collection
  can act on data a stream is meant to own. The version this one replaces
  did this, and ended up with hand-written flags and latches inside the
  cache's data.

## Consequences
- One model for server data, and one dependency fewer.
- Each paged list fetches afresh on every visit, with nothing kept between
  visits.
- Bring a query library in, for request-and-response data alone, if a list
  comes to need a cache shared between pages, invalidation from more than
  one place, duplicate requests merged, or refreshing in the background.
