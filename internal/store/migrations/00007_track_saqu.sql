-- +goose Up
-- Bank Saqu statements can now be imported, so Saqu is a tracked account: its income
-- (e.g. salary) counts, and transfers between it and the other accounts pair up.
UPDATE accounts SET tracked = 1 WHERE provider = 'saqu';

-- +goose Down
UPDATE accounts SET tracked = 0 WHERE provider = 'saqu';
