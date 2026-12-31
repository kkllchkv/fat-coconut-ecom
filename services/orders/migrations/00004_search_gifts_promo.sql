-- +goose Up
CREATE EXTENSION IF NOT EXISTS unaccent; -- поиск без учёта диакритики

ALTER TABLE products ADD COLUMN kind text NOT NULL DEFAULT 'pure'
    CHECK (kind IN ('pure', 'fruit', 'sparkling', 'dessert'));
UPDATE products SET kind = 'fruit' WHERE name IN ('FatCoconut Mango', 'FatCoconut Pineapple');
UPDATE products SET kind = 'sparkling' WHERE name = 'FatCoconut Sparkling';
UPDATE products SET kind = 'dessert' WHERE name IN ('FatCoconut Cacao', 'FatCoconut Pulp');
INSERT INTO products (name, description, volume_ml, price, available, image_url, kind) VALUES
    ('FatCoconut Lime',   'С лаймом, кисло и свежо',              330, 20900, 100, '/images/lime.svg',   'fruit'),
    ('FatCoconut Lychee', 'С соком личи',                         330, 24900,  60, '/images/lychee.svg', 'fruit'),
    ('FatCoconut Ginger', 'Газированная, с острым имбирём',       330, 22900,  80, '/images/ginger.svg', 'sparkling'),
    ('FatCoconut Coffee', 'С холодным кофе, бодрит как эспрессо', 250, 26900,  40, '/images/coffee.svg', 'dessert');

CREATE TABLE promo_codes (
    code              text PRIMARY KEY CHECK (code = upper(code)),
    percent           integer CHECK (percent BETWEEN 1 AND 100),
    fixed_amount      bigint  CHECK (fixed_amount > 0), -- в копейках
    min_amount        bigint  NOT NULL DEFAULT 0 CHECK (min_amount >= 0),
    max_uses          integer CHECK (max_uses > 0), -- NULL: без ограничения
    used              integer NOT NULL DEFAULT 0 CHECK (used >= 0),
    once_per_customer boolean NOT NULL DEFAULT false,
    starts_at         timestamptz NOT NULL DEFAULT now(),
    ends_at           timestamptz,
    created_at        timestamptz NOT NULL DEFAULT now(),
    CHECK ((percent IS NULL) <> (fixed_amount IS NULL)),
    CHECK (used <= max_uses) -- даже ошибка в коде не даст применить лишний раз
);
INSERT INTO promo_codes (code, percent, fixed_amount, min_amount, max_uses, once_per_customer) VALUES
    ('COCO10',   10,   NULL,  0,      NULL, false),
    ('FIRST300', NULL, 30000, 150000, NULL, true),
    ('LAST50',   50,   NULL,  0,      1,    false);

ALTER TABLE orders
    ADD COLUMN subtotal        bigint,
    ADD COLUMN discount_amount bigint NOT NULL DEFAULT 0 CHECK (discount_amount >= 0),
    ADD COLUMN promo_code      text REFERENCES promo_codes (code),
    ADD COLUMN promo_released  boolean NOT NULL DEFAULT false; -- применение промокода освобождено
UPDATE orders SET subtotal = amount;
ALTER TABLE orders ALTER COLUMN subtotal SET NOT NULL;
ALTER TABLE orders ADD CONSTRAINT orders_amount_sum CHECK (amount = subtotal - discount_amount);
CREATE INDEX orders_promo_user_idx ON orders (promo_code, user_id) WHERE promo_code IS NOT NULL;

CREATE TABLE gift_boxes (
    id       bigint PRIMARY KEY GENERATED ALWAYS AS IDENTITY,
    order_id uuid    NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    size     integer NOT NULL CHECK (size > 0),
    price    bigint  NOT NULL CHECK (price >= 0),
    message  text    NOT NULL DEFAULT ''
);
CREATE INDEX gift_boxes_order_idx ON gift_boxes (order_id);

CREATE TABLE gift_box_items (
    box_id     bigint  NOT NULL REFERENCES gift_boxes (id) ON DELETE CASCADE,
    slot       integer NOT NULL,
    product_id integer NOT NULL REFERENCES products (id),
    name       text    NOT NULL,
    price      bigint  NOT NULL,
    PRIMARY KEY (box_id, slot)
);

-- +goose Down
DROP TABLE gift_box_items, gift_boxes;
ALTER TABLE orders DROP CONSTRAINT orders_amount_sum, DROP COLUMN promo_released, DROP COLUMN promo_code,
    DROP COLUMN discount_amount, DROP COLUMN subtotal;
DROP TABLE promo_codes;
ALTER TABLE products DROP COLUMN kind;
DROP EXTENSION unaccent;
