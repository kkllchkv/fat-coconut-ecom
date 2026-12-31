-- +goose Up
INSERT INTO products (name, description, volume_ml, price, available, image_url) VALUES
    ('FatCoconut Classic',   'Кокосовая вода без добавок',              500, 25900, 100, '/images/classic.svg'),
    ('FatCoconut Mini',      'Та же классика в маленькой бутылке',      250, 14900, 200, '/images/mini.svg'),
    ('FatCoconut Mango',     'С соком манго',                           330, 21900, 100, '/images/mango.svg'),
    ('FatCoconut Pineapple', 'С соком ананаса',                         330, 21900, 100, '/images/pineapple.svg'),
    ('FatCoconut Sparkling', 'Газированная кокосовая вода',             330, 19900, 100, '/images/sparkling.svg'),
    ('FatCoconut Cacao',     'С какао, на вкус как десерт',             330, 23900,  50, '/images/cacao.svg'),
    ('FatCoconut Pulp',      'С кусочками кокосовой мякоти',            500, 28900,  50, '/images/pulp.svg'),
    ('FatCoconut Family',    'Большая упаковка на всю семью',          1000, 44900,  30, '/images/family.svg');

-- +goose Down
DELETE FROM products WHERE name LIKE 'FatCoconut %';
