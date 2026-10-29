-- +goose Up
-- Add missing starter merchants from spec (A&W, Tiket.Com, Indodana)
INSERT INTO merchants (name, default_category_id, default_platform_id) VALUES
    ('A&W', (SELECT id FROM categories WHERE name = 'Food'), NULL),
    ('Tiket.Com', (SELECT id FROM categories WHERE name = 'Transport & travel'), NULL),
    ('Indodana', (SELECT id FROM categories WHERE name = 'PayLater'), NULL);

-- Add remaining starter rules from spec
INSERT INTO category_rules (priority, match_field, pattern, category_id, platform_id, merchant_id, kind_override) VALUES
    (15, 'raw_description', 'A&W', (SELECT id FROM categories WHERE name = 'Food'), NULL, (SELECT id FROM merchants WHERE name = 'A&W'), NULL),
    (85, 'raw_description', 'Paket Data', (SELECT id FROM categories WHERE name = 'Bills & utilities'), NULL, (SELECT id FROM merchants WHERE name = 'Indosat'), NULL),
    (95, 'raw_description', 'Tiket.Com', (SELECT id FROM categories WHERE name = 'Transport & travel'), NULL, (SELECT id FROM merchants WHERE name = 'Tiket.Com'), NULL),
    (105, 'raw_description', 'Beli Online', (SELECT id FROM categories WHERE name = 'Shopping'), (SELECT id FROM platforms WHERE name = 'Shopee'), (SELECT id FROM merchants WHERE name = 'Shopee'), NULL),
    (25, 'raw_description', 'Indodana', (SELECT id FROM categories WHERE name = 'PayLater'), NULL, (SELECT id FROM merchants WHERE name = 'Indodana'), 'spend');

-- +goose Down
DELETE FROM category_rules WHERE pattern IN ('A&W', 'Paket Data', 'Tiket.Com', 'Beli Online', 'Indodana');
DELETE FROM merchants WHERE name IN ('A&W', 'Tiket.Com', 'Indodana');

