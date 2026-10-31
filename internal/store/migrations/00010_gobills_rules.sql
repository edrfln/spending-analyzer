-- +goose Up
-- GoPay labels bill payments (electricity, phone credit, ...) "GoTagihan" and, on the paying
-- bank's side, "GoBills". Neither names the biller, so keep them out of the broad GoPay rule.
INSERT INTO category_rules (priority, match_field, pattern, category_id, platform_id, merchant_id, kind_override) VALUES
    (110, 'raw_description', 'GoTagihan', (SELECT id FROM categories WHERE name = 'Bills & utilities'), NULL, NULL, NULL),
    (110, 'raw_description', 'GoBills',   (SELECT id FROM categories WHERE name = 'Bills & utilities'), NULL, NULL, NULL);

-- +goose Down
DELETE FROM category_rules WHERE pattern IN ('GoTagihan', 'GoBills') AND priority = 110;
