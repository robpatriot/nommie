#!/usr/bin/env bash
# PostToolUse (Edit|Write): format the edited file.
# Exit 2 sends stderr back to Claude.
file=$(jq -r '.tool_input.file_path // empty')
[ -f "$file" ] || exit 0

case "$file" in
  *.go)
    out=$(gofmt -w "$file" 2>&1) || { echo "gofmt failed: $out" >&2; exit 2; }
    ;;
  # SLOT (pass 2): front-end formatter
esac
exit 0
