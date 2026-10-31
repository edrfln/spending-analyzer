-- name: InsertPaymentHint :exec
INSERT INTO payment_hints (import_id, posted_at, amount_minor, merchant, ref)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT DO NOTHING;

-- name: ListPaymentHints :many
SELECT * FROM payment_hints
ORDER BY posted_at ASC, id ASC;

-- name: ClearTransactionHints :exec
DELETE FROM transaction_hints;

-- name: SetTransactionHint :exec
INSERT INTO transaction_hints (transaction_id, merchant) VALUES (?, ?)
ON CONFLICT (transaction_id) DO UPDATE SET merchant = excluded.merchant;
