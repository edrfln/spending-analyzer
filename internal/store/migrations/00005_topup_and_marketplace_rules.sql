-- +goose Up
-- Top-ups move your own money into an e-wallet or e-money card, so they are set aside
-- like GoPay top-ups instead of counted as spending. GoPay itself is matched earlier
-- by self-transfer detection, so these rules catch OVO, DANA, ShopeePay, Flazz, etc.
INSERT OR IGNORE INTO merchants (name, default_category_id, default_platform_id) VALUES
    ('Tokopedia', (SELECT id FROM categories WHERE name = 'Shopping'), NULL);

INSERT INTO category_rules (priority, match_field, pattern, category_id, platform_id, merchant_id, kind_override) VALUES
    (160, 'raw_description', 'Top Up E-Wallet', NULL, NULL, NULL, 'untracked_transfer'),
    (155, 'raw_description', 'Top Up Uang Elektronik', NULL, NULL, NULL, 'untracked_transfer'),
    (115, 'raw_description', 'Tokopedia', (SELECT id FROM categories WHERE name = 'Shopping'), NULL, (SELECT id FROM merchants WHERE name = 'Tokopedia'), NULL);

-- +goose Down
DELETE FROM category_rules WHERE pattern IN ('Top Up E-Wallet', 'Top Up Uang Elektronik', 'Tokopedia');
DELETE FROM merchants WHERE name = 'Tokopedia';
