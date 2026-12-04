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

# Run the server.
run:
    go run ./cmd/server

# Run the front-end dev server.
run-web:
    pnpm --dir web dev
