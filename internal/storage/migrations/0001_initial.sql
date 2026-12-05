-- The whole schema. Until go-live this file is edited in place and no second
-- migration is added (D-16): a database that has already applied it must be
-- recreated to pick up a change.

-- +goose Up

CREATE TABLE users (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down

DROP TABLE users;
