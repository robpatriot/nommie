# Development settings come from .env; .env.example lists them.
set dotenv-load

# So that a recipe can pass "$@" on: {{args}} is pasted into the shell's line,
# which would split a LogQL query and take its | for a pipe.
set positional-arguments

# In a worktree the settings are moved to that worktree's own ports and
# database before a command sees them: scripts/dev-env does it.
dev := "scripts/dev-env"

# List the commands.
default:
    @just --list

# Run tests. Arguments pass through to scripts/test.
test *args:
    @scripts/test {{args}}

# Run the linters.
lint:
    @scripts/lint

# Run the vulnerability checks.
vuln:
    @scripts/vuln

# Regenerate the generated code.
generate:
    @scripts/generate

# Manage the worktrees of parallel streams. Arguments pass through to
# scripts/worktree.
worktree *args:
    @scripts/worktree {{args}}

# Start Postgres, if it is not running, and wait until it accepts
# connections. Every checkout shares the one server.
db-up:
    @scripts/databases up

# Stop Postgres, for every checkout. Its data is kept.
db-down:
    @scripts/databases down

# Recreate Postgres from this checkout's compose file, ending every
# checkout's connections. Its data is kept. The one way a changed setting of
# the server is applied.
db-recreate:
    scripts/databases recreate

# Drop test databases that interrupted runs left behind. Arguments pass
# through to scripts/databases prune.
db-prune *args:
    @scripts/databases prune {{args}}

# Apply the schema to this checkout's development database.
migrate: db-up
    scripts/databases create-dev
    {{dev}} scripts/pretty-logs go run ./cmd/migrate

# Recreate this checkout's development database from the schema, losing its
# data. Needed after every change to the schema file.
db-reset: db-up
    scripts/databases reset-dev
    {{dev}} scripts/pretty-logs go run ./cmd/migrate

# Start Postgres, apply the schema, then run the server, fake sign-in and web.
dev: migrate
    @{{dev}} scripts/dev

# Run the server. Its JSON log lines are shown in a readable form.
run:
    {{dev}} scripts/pretty-logs go run ./cmd/server

# Play games between AI players and print the report. Arguments pass
# through: `just simulate -games 240 -o ../runs/run.jsonl reckoner random random
# random` keeps the record in the file named by -o. The program is built
# first, not run with `go run`, so that it knows the commit it was built from
# and can write it in the record. Keep records outside the checkout: a new
# file inside it marks the next build as differing from its commit, and an
# untracked file blocks the cleanup of a worktree.
simulate *args:
    @dir=$(mktemp -d) && trap 'rm -rf "$dir"' EXIT && go build -o "$dir/simulator" ./cmd/simulator && "$dir/simulator" {{args}}

# Run the front-end dev server.
run-web:
    {{dev}} pnpm --dir web dev

# Run the fake identity provider that development signs in with, at the
# address the server expects it when that is on this machine. It listens on
# this machine only.
fakeidp *args:
    {{dev}} scripts/fakeidp {{args}}

# Build the images a stack runs, tagged with the commit. Refuses
# uncommitted work unless given --allow-dirty.
build-images *args:
    @scripts/build-images {{args}}

# Build the images from the working tree and deploy local staging at
# https://localhost:8443 (docs/deployment.md).
staging:
    @scripts/staging up

# Remove local staging's stacks. Its data is kept.
staging-down:
    @scripts/staging down

# Remove local staging's stacks, its data and its secrets.
staging-reset:
    @scripts/staging reset

# Start, stop or read monitoring. Arguments pass through to the deployer's
# monitoring: `just monitoring local up`.
monitoring *args:
    @go -C deploy tool deployer monitoring "$@"
