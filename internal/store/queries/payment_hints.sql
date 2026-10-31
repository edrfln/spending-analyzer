-- name: InsertPaymentHint :exec
INSERT INTO payment_hints (import_id, posted_at, amount_minor, merchant, ref)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT DO NOTHING;

-- name: ListPaymentHints :many
SELECT * FROM payment_hints
ORDER BY posted_at ASC, id ASC;
