-- name: GetEnrichmentByTransactionID :one
SELECT * FROM enrichments
WHERE transaction_id = ? LIMIT 1;

-- name: ListAllEnrichments :many
SELECT * FROM enrichments;

-- name: UpsertEnrichment :one
INSERT INTO enrichments (
    transaction_id, kind, category_id, platform_id, merchant_id,
    parent_transaction_id, transfer_pair_id, rule_id, is_one_off, is_manual
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
)
ON CONFLICT (transaction_id) DO UPDATE SET
    kind = excluded.kind,
    category_id = excluded.category_id,
    platform_id = excluded.platform_id,
    merchant_id = excluded.merchant_id,
    parent_transaction_id = excluded.parent_transaction_id,
    transfer_pair_id = excluded.transfer_pair_id,
    rule_id = excluded.rule_id,
    is_one_off = excluded.is_one_off,
    is_manual = excluded.is_manual
RETURNING *;

-- name: DeleteEnrichment :exec
DELETE FROM enrichments
WHERE transaction_id = ?;
