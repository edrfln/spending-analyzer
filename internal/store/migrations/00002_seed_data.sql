-- +goose Up
-- 1. Accounts
INSERT INTO accounts (provider, account_no, name, kind, is_own, tracked) VALUES
    ('blu', '', 'Blu (BCA Digital)', 'bank', 1, 1),
    ('jago', '', 'Jago · Kantong Utama', 'bank', 1, 1),
    ('seabank', '', 'SeaBank', 'bank', 1, 1),
    ('gopay', '', 'GoPay', 'ewallet', 1, 1),
    ('saqu', '', 'Saqu', 'bank', 1, 0),
    ('bca', '', 'BCA', 'bank', 1, 0);

-- 2. Categories (Rupiah Banknote Palette)
INSERT INTO categories (name, color, parent_id, excluded_from_spending) VALUES
    ('Food', '#C8344B', NULL, 0),
    ('Groceries', '#2E6DB4', NULL, 0),
    ('Shopping', '#3E8E5A', NULL, 0),
    ('Transport & travel', '#7A4FA0', NULL, 0),
    ('Bills & utilities', '#8C6A3A', NULL, 0),
    ('Entertainment', '#6E7B85', NULL, 0),
    ('Pets', '#2F8C8C', NULL, 0),
    ('Transfers to people', '#B4772A', NULL, 0),
    ('PayLater', '#9A3E7A', NULL, 0),
    ('Savings', '#55615F', NULL, 1),
    ('Uncategorized', '#6E7B85', NULL, 0);

-- 3. Platforms
INSERT INTO platforms (name) VALUES
    ('GoFood'),
    ('Indomaret'),
    ('Astro'),
    ('Shopee'),
    ('GoRide'),
    ('TIX ID');

-- 4. Merchants
INSERT INTO merchants (name, default_category_id, default_platform_id) VALUES
    ('Indomaret', (SELECT id FROM categories WHERE name = 'Groceries'), (SELECT id FROM platforms WHERE name = 'Indomaret')),
    ('Astro', (SELECT id FROM categories WHERE name = 'Groceries'), (SELECT id FROM platforms WHERE name = 'Astro')),
    ('Shopee', (SELECT id FROM categories WHERE name = 'Shopping'), (SELECT id FROM platforms WHERE name = 'Shopee')),
    ('GoRide', (SELECT id FROM categories WHERE name = 'Transport & travel'), (SELECT id FROM platforms WHERE name = 'GoRide')),
    ('DAMRI', (SELECT id FROM categories WHERE name = 'Transport & travel'), NULL),
    ('PLN', (SELECT id FROM categories WHERE name = 'Bills & utilities'), NULL),
    ('XL', (SELECT id FROM categories WHERE name = 'Bills & utilities'), NULL),
    ('Indosat', (SELECT id FROM categories WHERE name = 'Bills & utilities'), NULL),
    ('TIX ID', (SELECT id FROM categories WHERE name = 'Entertainment'), (SELECT id FROM platforms WHERE name = 'TIX ID')),
    ('HoYoverse', (SELECT id FROM categories WHERE name = 'Entertainment'), NULL),
    ('Kimi Petshop', (SELECT id FROM categories WHERE name = 'Pets'), NULL),
    ('SpayLater', (SELECT id FROM categories WHERE name = 'PayLater'), (SELECT id FROM platforms WHERE name = 'Shopee')),
    ('Humble Baker', (SELECT id FROM categories WHERE name = 'Food'), NULL);

-- 5. Starter Category Rules
INSERT INTO category_rules (priority, match_field, pattern, category_id, platform_id, merchant_id, kind_override) VALUES
    (140, 'raw_description', 'GO-FOOD', (SELECT id FROM categories WHERE name = 'Food'), (SELECT id FROM platforms WHERE name = 'GoFood'), NULL, NULL),
    (130, 'raw_description', 'Klik Indomaret', (SELECT id FROM categories WHERE name = 'Groceries'), (SELECT id FROM platforms WHERE name = 'Indomaret'), (SELECT id FROM merchants WHERE name = 'Indomaret'), NULL),
    (120, 'raw_description', 'ASTRO', (SELECT id FROM categories WHERE name = 'Groceries'), (SELECT id FROM platforms WHERE name = 'Astro'), (SELECT id FROM merchants WHERE name = 'Astro'), NULL),
    (110, 'raw_description', 'Shopee Indonesia', (SELECT id FROM categories WHERE name = 'Shopping'), (SELECT id FROM platforms WHERE name = 'Shopee'), (SELECT id FROM merchants WHERE name = 'Shopee'), NULL),
    (100, 'raw_description', 'GoRide', (SELECT id FROM categories WHERE name = 'Transport & travel'), (SELECT id FROM platforms WHERE name = 'GoRide'), (SELECT id FROM merchants WHERE name = 'GoRide'), NULL),
    (90, 'raw_description', 'DAMRI', (SELECT id FROM categories WHERE name = 'Transport & travel'), NULL, (SELECT id FROM merchants WHERE name = 'DAMRI'), NULL),
    (80, 'raw_description', 'PLN', (SELECT id FROM categories WHERE name = 'Bills & utilities'), NULL, (SELECT id FROM merchants WHERE name = 'PLN'), NULL),
    (70, 'raw_description', 'XL', (SELECT id FROM categories WHERE name = 'Bills & utilities'), NULL, (SELECT id FROM merchants WHERE name = 'XL'), NULL),
    (60, 'raw_description', 'INDOSAT', (SELECT id FROM categories WHERE name = 'Bills & utilities'), NULL, (SELECT id FROM merchants WHERE name = 'Indosat'), NULL),
    (50, 'raw_description', 'TIX ID', (SELECT id FROM categories WHERE name = 'Entertainment'), (SELECT id FROM platforms WHERE name = 'TIX ID'), (SELECT id FROM merchants WHERE name = 'TIX ID'), NULL),
    (40, 'raw_description', 'HoYoverse', (SELECT id FROM categories WHERE name = 'Entertainment'), NULL, (SELECT id FROM merchants WHERE name = 'HoYoverse'), NULL),
    (30, 'raw_description', 'Kimi Petshop', (SELECT id FROM categories WHERE name = 'Pets'), NULL, (SELECT id FROM merchants WHERE name = 'Kimi Petshop'), NULL),
    (20, 'raw_description', 'SpayLater', (SELECT id FROM categories WHERE name = 'PayLater'), (SELECT id FROM platforms WHERE name = 'Shopee'), (SELECT id FROM merchants WHERE name = 'SpayLater'), 'spend'),
    (10, 'raw_description', 'HUMBLE BAKER', (SELECT id FROM categories WHERE name = 'Food'), NULL, (SELECT id FROM merchants WHERE name = 'Humble Baker'), NULL);

-- +goose Down
DELETE FROM category_rules WHERE pattern IN (
    'GO-FOOD', 'Klik Indomaret', 'ASTRO', 'Shopee Indonesia', 'GoRide',
    'DAMRI', 'PLN', 'XL', 'INDOSAT', 'TIX ID', 'HoYoverse', 'Kimi Petshop',
    'SpayLater', 'HUMBLE BAKER'
);
DELETE FROM merchants WHERE name IN (
    'Indomaret', 'Astro', 'Shopee', 'GoRide', 'DAMRI', 'PLN', 'XL', 'Indosat',
    'TIX ID', 'HoYoverse', 'Kimi Petshop', 'SpayLater', 'Humble Baker'
);
DELETE FROM platforms WHERE name IN (
    'GoFood', 'Indomaret', 'Astro', 'Shopee', 'GoRide', 'TIX ID'
);
DELETE FROM categories WHERE name IN (
    'Food', 'Groceries', 'Shopping', 'Transport & travel', 'Bills & utilities',
    'Entertainment', 'Pets', 'Transfers to people', 'PayLater', 'Savings', 'Uncategorized'
);
DELETE FROM accounts WHERE provider IN (
    'blu', 'jago', 'seabank', 'gopay', 'saqu', 'bca'
);
