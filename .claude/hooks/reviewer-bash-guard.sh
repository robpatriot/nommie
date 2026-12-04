#!/usr/bin/env bash
# PreToolUse (Bash) for the code-reviewer subagent: allow only scripts/test,
# scripts/lint and read-only git. Exit 2 blocks the command and sends stderr to the agent.
cmd=$(jq -r '.tool_input.command // empty')

deny() {
  echo "Blocked: $cmd" >&2
  echo "code-reviewer may run only scripts/test, scripts/lint and git diff|log|show|status|blame, one command per call, no chaining or redirection." >&2
  exit 2
}

# No chaining, substitution, redirection or multi-line commands.
case "$cmd" in
  *[';&|<>`$']* | *$'\n'* | *--output*) deny ;;
esac

if [[ "$cmd" =~ ^(\./)?scripts/(test|lint)([[:space:]]|$) ]] ||
   [[ "$cmd" =~ ^git[[:space:]]+(diff|log|show|status|blame)([[:space:]]|$) ]]; then
  exit 0
fi
deny
