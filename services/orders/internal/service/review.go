package service

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

const maxReviewLength = 1000

var (
	ErrNotPurchased   = errors.New("товар не куплен")
	ErrReviewExists   = errors.New("отзыв уже есть")
	ErrReviewNotFound = errors.New("отзыва нет")
	ErrPhotoNotFound  = errors.New("фотографии нет")
	ErrPhotoType      = errors.New("это не JPEG, PNG или WebP")
)

type Review struct {
	ID        string
	Rating    int
	Text      string
	HasPhoto  bool
	CreatedAt time.Time
}

type NewReview struct {
	ProductID int
	UserID    string
	Rating    int
	Text      string
	Photo     []byte // пусто, если покупатель её не приложил
}

type ReviewRepository interface {
	Reviews(ctx context.Context, productID, limit, offset int) ([]Review, int, error)
	// MyReview возвращает отзыв покупателя, если он есть, и оплачен ли товар.
	MyReview(ctx context.Context, userID string, productID int) (review *Review, purchased bool, err error)
	CreateReview(ctx context.Context, review NewReview) (Review, error)
	DeleteReview(ctx context.Context, id, userID string, anyOwner bool) error
	ReviewPhoto(ctx context.Context, id string) ([]byte, error)
}

func (s *Service) Reviews(ctx context.Context, productID, limit, offset int) ([]Review, int, error) {
	if _, err := s.repo.Product(ctx, productID, "en"); err != nil {
		return nil, 0, err
	}
	return s.repo.Reviews(ctx, productID, limit, offset)
}

func (s *Service) MyReview(ctx context.Context, userID string, productID int) (*Review, bool, error) {
	if _, err := s.repo.Product(ctx, productID, "en"); err != nil {
		return nil, false, err
	}
	return s.repo.MyReview(ctx, userID, productID)
}

// CreateReview обрабатывает фотографию последней: это самая дорогая часть.
func (s *Service) CreateReview(ctx context.Context, in NewReview) (Review, error) {
	in.Text = strings.TrimSpace(in.Text)
	if in.Rating < 1 || in.Rating > 5 {
		return Review{}, ValidationError{Field: "rating", Reason: "a number from 1 to 5"}
	}
	// PostgreSQL не хранит нулевой символ и испорченный UTF-8.
	if utf8.RuneCountInString(in.Text) > maxReviewLength || !utf8.ValidString(in.Text) || strings.ContainsRune(in.Text, 0) {
		return Review{}, ValidationError{Field: "text", Reason: "up to 1000 characters"}
	}
	existing, purchased, err := s.MyReview(ctx, in.UserID, in.ProductID)
	switch {
	case err != nil:
		return Review{}, err
	case existing != nil:
		return Review{}, ErrReviewExists
	case !purchased:
		return Review{}, ErrNotPurchased
	}
	if len(in.Photo) > 0 {
		if in.Photo, err = s.preparePhoto(in.Photo); err != nil {
			return Review{}, err
		}
	}
	return s.repo.CreateReview(ctx, in)
}

func (s *Service) DeleteReview(ctx context.Context, id, userID string, admin bool) error {
	return s.repo.DeleteReview(ctx, id, userID, admin)
}

func (s *Service) ReviewPhoto(ctx context.Context, id string) ([]byte, error) {
	return s.repo.ReviewPhoto(ctx, id)
}
