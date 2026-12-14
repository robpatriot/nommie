#!/usr/bin/env bash
# PreToolUse (Edit, Write) for the test-engineer subagent: allow changes to
# test files only, so it cannot make a failing test pass by changing the code.
# Exit 2 blocks the edit and sends stderr to the agent.
file=$(jq -r '.tool_input.file_path // empty')

deny() {
  echo "Blocked: $file" >&2
  echo "test-engineer may write only Go test files (*_test.go) and front-end test files (*.test.ts, *.test.tsx under web/, and *.spec.ts under web/e2e/), and nothing under .claude/, .git/, .github/ or scripts/. Report a fault in other code; do not change it." >&2
  exit 2
}

[[ -n "$file" && -n "${CLAUDE_PROJECT_DIR:-}" ]] || deny

# Resolve .. and symlinks so a path cannot leave the project or disguise its
# real target. -m: the file may not exist yet.
root=$(realpath -m -- "$CLAUDE_PROJECT_DIR") || deny
path=$(realpath -m -- "$file") || deny
case "$path" in
  "$root"/*) rel=${path#"$root"/} ;;
  *) deny ;;
esac

case "$rel" in
  .claude/* | .git/* | .github/* | scripts/*) deny ;;
  *_test.go) exit 0 ;;
  web/*.test.ts | web/*.test.tsx) exit 0 ;;
  web/e2e/*.spec.ts) exit 0 ;;
esac
deny
