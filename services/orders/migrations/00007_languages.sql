-- +goose Up
-- В products теперь английские тексты, остальные языки лежат в переводах.
UPDATE products p SET description = t.description
FROM (VALUES
    ('FatCoconut Classic',   'Pure coconut water, nothing added'),
    ('FatCoconut Mini',      'The same classic in a small bottle'),
    ('FatCoconut Mango',     'With mango juice'),
    ('FatCoconut Pineapple', 'With pineapple juice'),
    ('FatCoconut Sparkling', 'Sparkling coconut water'),
    ('FatCoconut Cacao',     'With cacao, tastes like dessert'),
    ('FatCoconut Pulp',      'With bits of coconut flesh'),
    ('FatCoconut Family',    'A big bottle for the whole family'),
    ('FatCoconut Lime',      'With lime, tart and fresh'),
    ('FatCoconut Lychee',    'With lychee juice'),
    ('FatCoconut Ginger',    'Sparkling, with spicy ginger'),
    ('FatCoconut Coffee',    'With cold brew, wakes you up like an espresso')
) AS t (name, description) WHERE p.name = t.name;

CREATE TABLE product_translations (
    product_id  integer NOT NULL REFERENCES products (id) ON DELETE CASCADE,
    language    text    NOT NULL CHECK (language IN ('vi')),
    name        text    NOT NULL,
    description text    NOT NULL,
    PRIMARY KEY (product_id, language)
);
INSERT INTO product_translations (product_id, language, name, description)
SELECT p.id, 'vi', t.name, t.description
FROM (VALUES
    ('FatCoconut Classic',   'FatCoconut Truyền Thống', 'Nước dừa nguyên chất, không thêm gì khác'),
    ('FatCoconut Mini',      'FatCoconut Mini',         'Vị truyền thống trong chai nhỏ'),
    ('FatCoconut Mango',     'FatCoconut Xoài',         'Nước dừa với nước ép xoài'),
    ('FatCoconut Pineapple', 'FatCoconut Dứa',          'Nước dừa với nước ép dứa'),
    ('FatCoconut Sparkling', 'FatCoconut Có Ga',        'Nước dừa có ga'),
    ('FatCoconut Cacao',     'FatCoconut Ca Cao',       'Nước dừa với ca cao, ngon như món tráng miệng'),
    ('FatCoconut Pulp',      'FatCoconut Cơm Dừa',      'Nước dừa có cơm dừa'),
    ('FatCoconut Family',    'FatCoconut Gia Đình',     'Chai lớn cho cả nhà'),
    ('FatCoconut Lime',      'FatCoconut Chanh',        'Nước dừa với chanh, chua nhẹ và tươi mát'),
    ('FatCoconut Lychee',    'FatCoconut Vải',          'Nước dừa với nước ép vải'),
    ('FatCoconut Ginger',    'FatCoconut Gừng',         'Nước dừa có ga với gừng cay nồng'),
    ('FatCoconut Coffee',    'FatCoconut Cà Phê',       'Nước dừa với cà phê ủ lạnh, tỉnh táo như espresso')
) AS t (original, name, description) JOIN products p ON p.name = t.original;

ALTER TABLE orders ADD COLUMN language text NOT NULL DEFAULT 'en' CHECK (language IN ('en', 'vi'));

-- +goose Down
ALTER TABLE orders DROP COLUMN language;
DROP TABLE product_translations;
