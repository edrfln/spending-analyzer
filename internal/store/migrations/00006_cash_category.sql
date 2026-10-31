-- +goose Up
-- Cash withdrawals count as spending in their own category: purchases made with the
-- cash never appear on a statement, so setting withdrawals aside would hide that money.
INSERT OR IGNORE INTO categories (name, color, parent_id, excluded_from_spending) VALUES
    ('Cash', '#6B7F1F', NULL, 0);

-- "Biaya Tarik Tunai" (the ATM fee) is detected as a fee first and folded into the withdrawal.
INSERT INTO category_rules (priority, match_field, pattern, category_id, platform_id, merchant_id, kind_override) VALUES
    (150, 'raw_description', 'Tarik Tunai', (SELECT id FROM categories WHERE name = 'Cash'), NULL, NULL, NULL);

-- +goose Down
DELETE FROM category_rules WHERE pattern = 'Tarik Tunai';
DELETE FROM categories WHERE name = 'Cash';
