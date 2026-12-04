#!/usr/bin/env bash
# PostToolUse (Edit|Write): format the edited file.
# Exit 2 sends stderr back to Claude.
file=$(jq -r '.tool_input.file_path // empty')
[ -f "$file" ] || exit 0

case "$file" in
  *.go)
    out=$(gofmt -w "$file" 2>&1) || { echo "gofmt failed: $out" >&2; exit 2; }
    ;;
  "${CLAUDE_PROJECT_DIR}"/web/*)
    # Called directly, not through pnpm, to keep the hook fast.
    prettier="${CLAUDE_PROJECT_DIR}/web/node_modules/.bin/prettier"
    [ -x "$prettier" ] || { echo "prettier is missing: run pnpm install in web/" >&2; exit 2; }
    out=$(cd "${CLAUDE_PROJECT_DIR}/web" && "$prettier" --write --ignore-unknown --log-level warn "$file" 2>&1) ||
      { echo "prettier failed: $out" >&2; exit 2; }
    ;;
esac
exit 0
