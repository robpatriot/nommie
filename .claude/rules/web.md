---
paths: "web/**/*"
---
# Traps in the front end

- The linter reads a variable set in a callback, or a signal aborted by one,
  as never changing across an `await`, and calls its check unnecessary. Read
  it through a function or an object's field.
- Text hidden for screen readers with `position: absolute` needs a
  positioned ancestor inside a scroller, or it is placed against the page
  and makes the page scroll.
