-- +goose Up
-- Jago prints "GOBILLS" inside the text of every payment GoPay routes, coffee included, so the
-- bare word says nothing. Only "GoBills - GoPay" is paying the GoPay bill.
DELETE FROM category_rules WHERE pattern = 'GoBills' AND priority = 130;
INSERT INTO category_rules (priority, match_field, pattern, category_id, platform_id, merchant_id, kind_override) VALUES
    (130, 'raw_description', 'GoBills - GoPay', NULL, NULL, NULL, 'untracked_transfer');

-- +goose Down
DELETE FROM category_rules WHERE pattern = 'GoBills - GoPay' AND priority = 130;
INSERT INTO category_rules (priority, match_field, pattern, category_id, platform_id, merchant_id, kind_override) VALUES
    (130, 'raw_description', 'GoBills', NULL, NULL, NULL, 'untracked_transfer');
