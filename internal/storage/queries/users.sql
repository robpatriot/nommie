-- name: CreateUser :one
INSERT INTO users DEFAULT VALUES
RETURNING id;
