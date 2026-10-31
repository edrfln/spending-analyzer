-- +goose Up
-- GoTagihan (GoBills on the bank's side) is how GoPay shows paying the GoPay Later bill. The
-- purchases it settles are already counted from the GoPay statement, so set it aside.
DELETE FROM category_rules WHERE pattern IN ('GoTagihan', 'GoBills') AND priority = 110;
INSERT INTO category_rules (priority, match_field, pattern, category_id, platform_id, merchant_id, kind_override) VALUES
    (130, 'raw_description', 'GoTagihan', NULL, NULL, NULL, 'untracked_transfer'),
    (130, 'raw_description', 'GoBills',   NULL, NULL, NULL, 'untracked_transfer');

-- +goose Down
DELETE FROM category_rules WHERE pattern IN ('GoTagihan', 'GoBills') AND priority = 130;
INSERT INTO category_rules (priority, match_field, pattern, category_id, platform_id, merchant_id, kind_override) VALUES
    (110, 'raw_description', 'GoTagihan', (SELECT id FROM categories WHERE name = 'Bills & utilities'), NULL, NULL, NULL),
    (110, 'raw_description', 'GoBills',   (SELECT id FROM categories WHERE name = 'Bills & utilities'), NULL, NULL, NULL);
