-- +goose Up
-- A bill paid with GoPay Later is credit to be repaid, not a bill paid from your own money. The
-- GoPay importer tags those rows "(GoPay Later)".
INSERT INTO category_rules (priority, match_field, pattern, category_id, platform_id, merchant_id, kind_override) VALUES
    (120, 'raw_description', 'GoTagihan (GoPay Later)', (SELECT id FROM categories WHERE name = 'PayLater'), NULL, NULL, NULL),
    (120, 'raw_description', 'GoBills (GoPay Later)',   (SELECT id FROM categories WHERE name = 'PayLater'), NULL, NULL, NULL);

-- +goose Down
DELETE FROM category_rules WHERE pattern IN ('GoTagihan (GoPay Later)', 'GoBills (GoPay Later)');
