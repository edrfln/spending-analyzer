-- +goose Up
-- GoPay Later purchases are imported from the GoPay statement and categorised by merchant, so
-- paying the GoPay Later bill from a bank is only money moving to settle them: set it aside.
DELETE FROM category_rules WHERE pattern IN ('GoTagihan (GoPay Later)', 'GoBills (GoPay Later)');
INSERT INTO category_rules (priority, match_field, pattern, category_id, platform_id, merchant_id, kind_override) VALUES
    (130, 'raw_description', 'GoPay Later', NULL, NULL, NULL, 'untracked_transfer');

-- +goose Down
DELETE FROM category_rules WHERE pattern = 'GoPay Later' AND priority = 130;
