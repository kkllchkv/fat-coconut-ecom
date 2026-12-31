-- +goose Up
-- Сумма и число оценок лежат рядом с товаром, чтобы каталог не считал их при каждом запросе.
ALTER TABLE products
    ADD COLUMN rating_sum    integer NOT NULL DEFAULT 0 CHECK (rating_sum >= 0),
    ADD COLUMN reviews_count integer NOT NULL DEFAULT 0 CHECK (reviews_count >= 0);

CREATE TABLE reviews (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id integer     NOT NULL REFERENCES products (id),
    user_id    uuid        NOT NULL,
    rating     smallint    NOT NULL CHECK (rating BETWEEN 1 AND 5),
    text       text        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (product_id, user_id)
);
CREATE INDEX reviews_product_idx ON reviews (product_id, created_at DESC);

-- Фотографии отдельно: список отзывов не должен читать их с диска.
CREATE TABLE review_photos (
    review_id uuid PRIMARY KEY REFERENCES reviews (id) ON DELETE CASCADE,
    jpeg      bytea NOT NULL
);

-- +goose Down
DROP TABLE review_photos, reviews;
ALTER TABLE products DROP COLUMN reviews_count, DROP COLUMN rating_sum;
