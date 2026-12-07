# Development settings come from .env; .env.example lists them.
set dotenv-load

compose := "docker compose -f deploy/compose.yaml -f deploy/compose.dev.yaml"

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

# Start Postgres and wait until it accepts connections.
db-up:
    {{compose}} up --detach --wait postgres

# Stop Postgres. Its data is kept.
db-down:
    {{compose}} down

# Apply the schema to the development database.
migrate: db-up
    scripts/pretty-logs go run ./cmd/migrate

# Recreate the development database from the schema, losing its data. Needed
# after every change to the schema file.
db-reset: db-up
    {{compose}} exec -T postgres psql -U nommie -d postgres -q -c 'DROP DATABASE IF EXISTS nommie WITH (FORCE)' -c 'CREATE DATABASE nommie'
    scripts/pretty-logs go run ./cmd/migrate

# Run the server. Its JSON log lines are shown in a readable form.
run:
    scripts/pretty-logs go run ./cmd/server

# Run the front-end dev server.
run-web:
    pnpm --dir web dev

# Run the fake identity provider that development signs in with. It listens
# on this machine only.
fakeidp *args:
    go run ./cmd/fakeidp {{args}}
