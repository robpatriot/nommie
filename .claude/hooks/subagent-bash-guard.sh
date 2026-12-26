#!/usr/bin/env bash
# PreToolUse (Bash) for the project's subagents: allow only the commands the
# named agent needs. Exit 2 blocks the command and sends stderr to the agent.
#
# Usage: subagent-bash-guard.sh code-reviewer|test-engineer
agent=${1:-}
cmd=$(jq -r '.tool_input.command // empty')

case "$agent" in
  code-reviewer)
    allowed="scripts/test with the tests named after -- (-run, -t or a .test.ts file) and git diff|log|show|status|blame"
    ;;
  test-engineer)
    allowed="scripts/test, scripts/lint, go doc and git diff|log|show|status|blame"
    ;;
  *)
    echo "subagent-bash-guard: unknown agent '$agent'; blocking every command." >&2
    exit 2
    ;;
esac

deny() {
  echo "Blocked: $cmd" >&2
  echo "$agent may run only $allowed, one command per call, no chaining, redirection, quotes or backslashes, and none of { } ~ * ? ( ) [ ]." >&2
  exit 2
}

# No chaining, substitution, redirection or multi-line commands.
case "$cmd" in
  *[';&|<>`$']* | *$'\n'* | *--output*) deny ;;
esac

# The checks below read the words as typed, so each word must reach the
# program as it is read here: no character the shell expands in an unquoted
# word (braces, tilde, globs, parentheses), and no quote or backslash, which
# the shell would strip.
case "$cmd" in
  *['{}~*?()']* | *'['* | *']'*) deny ;;
  *[\'\"\\]*) deny ;;
esac

read -r -a words <<<"$cmd"

if [[ "$agent" == test-engineer && "$cmd" =~ ^(\./)?scripts/lint$ ]]; then
  exit 0
fi

# scripts/test checks its own arguments. Those after "--" go to the test
# runner, which has flags that write files or run programs (-o, -exec,
# -coverprofile, --config), so only flags that select or repeat tests pass.
# The reviewer runs a test to confirm a suspected bug, never a whole tier, so
# it must name one.
if [[ "$cmd" =~ ^(\./)?scripts/test([[:space:]]|$) ]]; then
  runner=0
  named=0
  for w in "${words[@]:1}"; do
    if ((!runner)); then
      [[ "$w" == "--" ]] && runner=1
      continue
    fi
    case "$w" in
      -run | -run=* | -t | --testNamePattern | --testNamePattern=* | *.test.ts | *.test.tsx) named=1 ;;
    esac
    case "$w" in
      -run | -skip | -count | -timeout | -v | -short | -failfast) ;;
      -run=* | -skip=* | -count=* | -timeout=*) ;;
      -rapid.checks=* | -rapid.steps=* | -rapid.seed=*) ;;
      -t | --testNamePattern | --testNamePattern=*) ;;
      -*) deny ;;
    esac
  done
  if [[ "$agent" == code-reviewer ]] && ((!named)) && [[ "${words[*]:1}" != --help ]]; then
    deny
  fi
  exit 0
fi

if [[ "$cmd" =~ ^git[[:space:]]+(diff|log|show|status|blame)([[:space:]]|$) ]]; then
  exit 0
fi

# go doc: -http would download and start a web server.
if [[ "$agent" == test-engineer && "$cmd" =~ ^go[[:space:]]+doc([[:space:]]|$) ]]; then
  for w in "${words[@]:2}"; do
    case "$w" in
      -all | -short | -src | -u | -c | -cmd) ;;
      -*) deny ;;
    esac
  done
  exit 0
fi
deny
