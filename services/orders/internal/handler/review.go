package handler

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/events"
	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/service"
	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/token"
)

const (
	maxPhotoBytes  = 5 << 20
	maxReviewBytes = maxPhotoBytes + 64<<10 // фотография, текст и разделители формы
)

type reviewResponse struct {
	ID        string    `json:"id"`
	Rating    int       `json:"rating"`
	Text      string    `json:"text"`
	PhotoURL  *string   `json:"photo_url"`
	CreatedAt time.Time `json:"created_at"`
}

func toReviewResponse(v service.Review) reviewResponse {
	out := reviewResponse{ID: v.ID, Rating: v.Rating, Text: v.Text, CreatedAt: v.CreatedAt.UTC()}
	if v.HasPhoto {
		url := "/api/reviews/" + v.ID + "/photo"
		out.PhotoURL = &url
	}
	return out
}

func (h *Handler) listReviews(w http.ResponseWriter, r *http.Request) {
	limit, offset, err := pagination(r)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	reviews, total, err := h.svc.Reviews(r.Context(), productID(r), limit, offset)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page[reviewResponse]{Items: convert(reviews, toReviewResponse), Total: total})
}

func (h *Handler) myReview(w http.ResponseWriter, r *http.Request, userID string) {
	review, purchased, err := h.svc.MyReview(r.Context(), userID, productID(r))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	var out struct {
		CanReview bool            `json:"can_review"`
		Review    *reviewResponse `json:"review"`
	}
	out.CanReview = purchased && review == nil
	if review != nil {
		found := toReviewResponse(*review)
		out.Review = &found
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) createReview(w http.ResponseWriter, r *http.Request, userID string) {
	r.Body = http.MaxBytesReader(w, r.Body, maxReviewBytes)
	if err := r.ParseMultipartForm(maxReviewBytes); err != nil {
		if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
			writePhotoTooLarge(w)
			return
		}
		writeServiceError(w, r, service.ValidationError{Field: "body", Reason: "a multipart/form-data body is required"})
		return
	}
	defer r.MultipartForm.RemoveAll()

	in := service.NewReview{ProductID: productID(r), UserID: userID, Text: r.FormValue("text")}
	in.Rating, _ = strconv.Atoi(r.FormValue("rating")) // не число станет нулём, а его отклонит service
	if files := r.MultipartForm.File["photo"]; len(files) > 0 {
		if files[0].Size > maxPhotoBytes {
			writePhotoTooLarge(w)
			return
		}
		file, err := files[0].Open()
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		defer file.Close()
		if in.Photo, err = io.ReadAll(file); err != nil {
			writeServiceError(w, r, err)
			return
		}
		if len(in.Photo) == 0 {
			writeServiceError(w, r, service.ErrPhotoType)
			return
		}
	}
	review, err := h.svc.CreateReview(r.Context(), in)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toReviewResponse(review))
}

func writePhotoTooLarge(w http.ResponseWriter) {
	writeError(w, http.StatusRequestEntityTooLarge, "photo_too_large", "The photo is larger than 5 MB", nil)
}

func (h *Handler) deleteReview(w http.ResponseWriter, r *http.Request, user token.User) {
	id := r.PathValue("id")
	err := service.ErrReviewNotFound
	if events.IsUUID(id) {
		err = h.svc.DeleteReview(r.Context(), id, user.ID, user.Admin)
	}
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) reviewPhoto(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !events.IsUUID(id) {
		writeServiceError(w, r, service.ErrPhotoNotFound)
		return
	}
	jpeg, err := h.svc.ReviewPhoto(r.Context(), id)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Length", strconv.Itoa(len(jpeg)))
	// Фотография не меняется, но отзыв могут удалить, поэтому храним её в браузере не вечно.
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write(jpeg)
}

// productID возвращает 0, если в адресе не номер: такого товара нет, и ответ будет 404.
func productID(r *http.Request) int {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 32)
	if err != nil {
		return 0
	}
	return int(id)
}
