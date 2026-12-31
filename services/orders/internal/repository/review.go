package repository

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/service"
)

const reviewColumns = `id::text, rating, text, EXISTS (SELECT 1 FROM review_photos WHERE review_id = reviews.id), created_at`

func scanReview(row pgx.Row) (service.Review, error) {
	var v service.Review
	err := row.Scan(&v.ID, &v.Rating, &v.Text, &v.HasPhoto, &v.CreatedAt)
	return v, err
}

func (r *Repository) Reviews(ctx context.Context, productID, limit, offset int) ([]service.Review, int, error) {
	var total int
	if err := r.db.QueryRow(ctx, `SELECT count(*) FROM reviews WHERE product_id = $1`, productID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.Query(ctx, `
		SELECT `+reviewColumns+` FROM reviews WHERE product_id = $1
		ORDER BY created_at DESC, id LIMIT $2 OFFSET $3`, productID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	reviews, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (service.Review, error) { return scanReview(row) })
	return reviews, total, err
}

func (r *Repository) MyReview(ctx context.Context, userID string, productID int) (*service.Review, bool, error) {
	review, err := scanReview(r.db.QueryRow(ctx, `
		SELECT `+reviewColumns+` FROM reviews WHERE product_id = $1 AND user_id = $2`, productID, userID))
	if err == nil {
		return &review, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, false, err
	}
	var purchased bool
	// Товар мог быть куплен отдельно или внутри подарочного набора.
	err = r.db.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM orders o
			WHERE o.user_id = $1 AND o.status IN ('PAID', 'PARTIALLY_REFUNDED') AND (
				EXISTS (SELECT 1 FROM order_items i WHERE i.order_id = o.id AND i.product_id = $2)
				OR EXISTS (SELECT 1 FROM gift_boxes b JOIN gift_box_items i ON i.box_id = b.id WHERE b.order_id = o.id AND i.product_id = $2)
			))`, userID, productID).Scan(&purchased)
	return nil, purchased, err
}

// CreateReview сохраняет отзыв, фотографию и новую среднюю оценку одной транзакцией.
func (r *Repository) CreateReview(ctx context.Context, in service.NewReview) (service.Review, error) {
	var review service.Review
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		var err error
		review, err = scanReview(tx.QueryRow(ctx, `
			INSERT INTO reviews (product_id, user_id, rating, text) VALUES ($1, $2, $3, $4)
			RETURNING `+reviewColumns, in.ProductID, in.UserID, in.Rating, in.Text))
		if err != nil {
			return err
		}
		if len(in.Photo) > 0 {
			if _, err := tx.Exec(ctx, `INSERT INTO review_photos (review_id, jpeg) VALUES ($1, $2)`, review.ID, in.Photo); err != nil {
				return err
			}
			review.HasPhoto = true
		}
		_, err = tx.Exec(ctx, `
			UPDATE products SET rating_sum = rating_sum + $2, reviews_count = reviews_count + 1 WHERE id = $1`, in.ProductID, in.Rating)
		return err
	})
	// Два запроса сразу: второй упрётся в уникальность пары товар и покупатель.
	if failure, ok := errors.AsType[*pgconn.PgError](err); ok && failure.Code == "23505" {
		return review, service.ErrReviewExists
	}
	return review, err
}

func (r *Repository) DeleteReview(ctx context.Context, id, userID string, anyOwner bool) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		var productID, rating int
		err := tx.QueryRow(ctx, `
			DELETE FROM reviews WHERE id = $1 AND (user_id = $2 OR $3) RETURNING product_id, rating`, id, userID, anyOwner).Scan(&productID, &rating)
		if errors.Is(err, pgx.ErrNoRows) {
			return service.ErrReviewNotFound
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			UPDATE products SET rating_sum = rating_sum - $2, reviews_count = reviews_count - 1 WHERE id = $1`, productID, rating)
		return err
	})
}

func (r *Repository) ReviewPhoto(ctx context.Context, id string) ([]byte, error) {
	var jpeg []byte
	err := r.db.QueryRow(ctx, `SELECT jpeg FROM review_photos WHERE review_id = $1`, id).Scan(&jpeg)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrPhotoNotFound
	}
	return jpeg, err
}
