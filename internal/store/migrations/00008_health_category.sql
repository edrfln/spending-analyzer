-- +goose Up
-- Medical spending is lumpy and often large (dentist, clinic, pharmacy), so it gets its own
-- category instead of hiding in Bills & utilities or Uncategorized.
INSERT OR IGNORE INTO categories (name, color, parent_id, excluded_from_spending) VALUES
    ('Health', '#D45D8A', NULL, 0);

-- Starter keywords; they match anywhere in the description, case-insensitively.
INSERT INTO category_rules (priority, match_field, pattern, category_id, platform_id, merchant_id, kind_override) VALUES
    (110, 'raw_description', 'Apotek',      (SELECT id FROM categories WHERE name = 'Health'), NULL, NULL, NULL),
    (110, 'raw_description', 'Klinik',      (SELECT id FROM categories WHERE name = 'Health'), NULL, NULL, NULL),
    (110, 'raw_description', 'Dokter',      (SELECT id FROM categories WHERE name = 'Health'), NULL, NULL, NULL),
    (110, 'raw_description', 'Dental',      (SELECT id FROM categories WHERE name = 'Health'), NULL, NULL, NULL),
    (110, 'raw_description', 'Rumah Sakit', (SELECT id FROM categories WHERE name = 'Health'), NULL, NULL, NULL),
    (110, 'raw_description', 'Kimia Farma', (SELECT id FROM categories WHERE name = 'Health'), NULL, NULL, NULL),
    (110, 'raw_description', 'Halodoc',     (SELECT id FROM categories WHERE name = 'Health'), NULL, NULL, NULL);

-- +goose Down
DELETE FROM category_rules WHERE category_id = (SELECT id FROM categories WHERE name = 'Health');
DELETE FROM categories WHERE name = 'Health';
