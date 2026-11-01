-- +goose Up
-- BCA statements can now be imported, so BCA is a tracked account: its income counts,
-- and transfers between it and the other accounts pair up.
UPDATE accounts SET tracked = 1 WHERE provider = 'bca';

-- +goose Down
UPDATE accounts SET tracked = 0 WHERE provider = 'bca';
