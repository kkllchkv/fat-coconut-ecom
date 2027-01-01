// Package handler принимает HTTP-запросы: проверяет токен, разбирает JSON, вызывает service
// и превращает результат в ответ по контракту contracts/openapi/orders.yaml.
package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/events"
	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/service"
	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/token"
)

const maxBodyBytes = 1 << 20 // 1 МБ

type TokenVerifier interface {
	Verify(raw string) (token.User, error)
}

type Handler struct {
	svc    *service.Service
	tokens TokenVerifier
	live   Subscriber
	ready  func(ctx context.Context) error

	stopping <-chan struct{} // закрывается при остановке: открытые потоки должны закончиться
}

// Subscriber присылает сообщения о том, что изменилось в заказе.
type Subscriber interface {
	Subscribe(ctx context.Context, orderID string) (<-chan string, error)
}

func New(svc *service.Service, tokens TokenVerifier, live Subscriber, ready func(ctx context.Context) error, stopping <-chan struct{}) *Handler {
	return &Handler{svc: svc, tokens: tokens, live: live, ready: ready, stopping: stopping}
}

// Routes связывает метод и путь с функцией. Каталог открыт всем, заказы требуют токен.
func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/products", h.listProducts)
	mux.HandleFunc("GET /api/products/{id}", h.getProduct)
	mux.HandleFunc("GET /api/products/{id}/reviews", h.listReviews)
	mux.HandleFunc("GET /api/products/{id}/reviews/mine", h.withUser(h.myReview))
	mux.HandleFunc("POST /api/products/{id}/reviews", h.withUser(h.createReview))
	mux.HandleFunc("DELETE /api/reviews/{id}", h.withToken(h.deleteReview))
	mux.HandleFunc("GET /api/reviews/{id}/photo", h.reviewPhoto)
	mux.HandleFunc("GET /api/gift-boxes", h.listGiftBoxes)
	mux.HandleFunc("POST /api/cart/quote", h.quoteCart)
	mux.HandleFunc("POST /api/orders", h.withUser(h.createOrder))
	mux.HandleFunc("GET /api/orders", h.withUser(h.listOrders))
	mux.HandleFunc("GET /api/orders/{id}", h.withUser(h.getOrder))
	mux.HandleFunc("POST /api/orders/{id}/cancel", h.withUser(h.cancelOrder))
	mux.HandleFunc("GET /api/orders/{id}/events", h.withUser(h.orderEvents))
	h.adminRoutes(mux)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /readyz", h.readyz)
	return logRequests(mux)
}

type productResponse struct {
	ID           int      `json:"id"`
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Kind         string   `json:"kind"`
	VolumeML     int      `json:"volume_ml"`
	Price        int64    `json:"price"`
	Currency     string   `json:"currency"`
	Available    int      `json:"available"`
	ImageURL     string   `json:"image_url"`
	Rating       *float64 `json:"rating"`
	ReviewsCount int      `json:"reviews_count"`
}

type orderResponse struct {
	ID        string              `json:"id"`
	Status    service.Status      `json:"status"`
	Items     []orderItemResponse `json:"items"`
	GiftBoxes []giftBoxResponse   `json:"gift_boxes"`
	Subtotal  int64               `json:"subtotal"`
	Discount  int64               `json:"discount_amount"`
	PromoCode *string             `json:"promo_code"`
	Amount    int64               `json:"amount"`
	Refunded  int64               `json:"refunded_amount"`
	Currency  string              `json:"currency"`
	CreatedAt time.Time           `json:"created_at"`
	UpdatedAt time.Time           `json:"updated_at"`
}

type orderItemResponse struct {
	ProductID int    `json:"product_id"`
	Name      string `json:"name"`
	Quantity  int    `json:"quantity"`
	Price     int64  `json:"price"`
}

type giftBoxResponse struct {
	Size    int               `json:"size"`
	Price   int64             `json:"price"`
	Message string            `json:"message"`
	Items   []giftBoxItemJSON `json:"items"`
}

type giftBoxItemJSON struct {
	ProductID int    `json:"product_id"`
	Name      string `json:"name"`
	Price     int64  `json:"price"`
}

// page это страница любого списка: товаров или заказов.
type page[T any] struct {
	Items []T `json:"items"`
	Total int `json:"total"`
}

type productPage struct {
	page[productResponse]
	PriceRange *priceRange `json:"price_range"`
}

type priceRange struct {
	Min int64 `json:"min"`
	Max int64 `json:"max"`
}

func (h *Handler) listProducts(w http.ResponseWriter, r *http.Request) {
	filter, err := productFilter(r)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	products, err := h.svc.Products(r.Context(), filter)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	w.Header().Set("X-Cache", string(products.Source))
	localized(w, filter.Language)
	out := productPage{page: page[productResponse]{Items: convert(products.Items, toProductResponse), Total: products.Total}}
	if products.Prices != nil {
		out.PriceRange = &priceRange{Min: products.Prices.Min, Max: products.Prices.Max}
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) getProduct(w http.ResponseWriter, r *http.Request) {
	language := readLanguage(r)
	product, err := h.svc.Product(r.Context(), productID(r), language)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	w.Header().Set("X-Cache", string(product.Source))
	localized(w, language)
	writeJSON(w, http.StatusOK, toProductResponse(product))
}

func (h *Handler) createOrder(w http.ResponseWriter, r *http.Request, userID string) {
	key := r.Header.Get("Idempotency-Key")
	if !events.IsUUID(key) {
		writeServiceError(w, r, service.ValidationError{Field: "Idempotency-Key", Reason: "a header with a UUID is required"})
		return
	}
	var cart service.Cart
	if !readJSON(w, r, &cart) {
		return
	}
	if !validIDs(cart) {
		writeServiceError(w, r, service.ErrProductNotFound)
		return
	}
	order, created, err := h.svc.CreateOrder(r.Context(), userID, key, readLanguage(r), cart)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, toOrderResponse(order))
}

func (h *Handler) listOrders(w http.ResponseWriter, r *http.Request, userID string) {
	limit, offset, err := pagination(r)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	orders, total, err := h.svc.Orders(r.Context(), userID, limit, offset)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page[orderResponse]{Items: convert(orders, toOrderResponse), Total: total})
}

func (h *Handler) getOrder(w http.ResponseWriter, r *http.Request, userID string) {
	id := r.PathValue("id")
	if !events.IsUUID(id) {
		writeServiceError(w, r, service.ErrOrderNotFound)
		return
	}
	order, err := h.svc.Order(r.Context(), userID, id)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toOrderResponse(order))
}

func (h *Handler) cancelOrder(w http.ResponseWriter, r *http.Request, userID string) {
	id := r.PathValue("id")
	if !events.IsUUID(id) {
		writeServiceError(w, r, service.ErrOrderNotFound)
		return
	}
	order, err := h.svc.CancelOrder(r.Context(), userID, id)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toOrderResponse(order))
}

func (h *Handler) readyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := h.ready(ctx); err != nil {
		slog.WarnContext(r.Context(), "сервис не готов", "error", err)
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// withUser пускает дальше только с действующим токеном и передаёт id пользователя.
func (h *Handler) withUser(next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return h.withToken(func(w http.ResponseWriter, r *http.Request, user token.User) { next(w, r, user.ID) })
}

// withAdmin пускает только администратора. Роль записана в токене.
func (h *Handler) withAdmin(next http.HandlerFunc) http.HandlerFunc {
	return h.withToken(func(w http.ResponseWriter, r *http.Request, user token.User) {
		if !user.Admin {
			writeError(w, http.StatusForbidden, "forbidden", "The admin role is required", nil)
			return
		}
		next(w, r)
	})
}

func (h *Handler) withToken(next func(http.ResponseWriter, *http.Request, token.User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		scheme, raw, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		user, err := h.tokens.Verify(raw)
		if !strings.EqualFold(scheme, "Bearer") || err != nil {
			writeError(w, http.StatusUnauthorized, "unauthorized", "The token is missing, wrong or expired", nil)
			return
		}
		next(w, r, user)
	}
}

func pagination(r *http.Request) (limit, offset int, err error) {
	if limit, err = intParam(r, "limit", 20, 1, 100); err != nil {
		return 0, 0, err
	}
	offset, err = intParam(r, "offset", 0, 0, 1_000_000)
	return limit, offset, err
}

func intParam(r *http.Request, name string, fallback, low, high int) (int, error) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < low || value > high {
		return 0, service.ValidationError{Field: name, Reason: "a number from " + strconv.Itoa(low) + " to " + strconv.Itoa(high)}
	}
	return value, nil
}

func toProductResponse(p service.Product) productResponse {
	return productResponse{
		ID: p.ID, Name: p.Name, Description: p.Description, Kind: p.Kind, VolumeML: p.VolumeML, Price: p.Price,
		Currency: p.Currency, Available: p.Available, ImageURL: p.ImageURL, Rating: p.Rating, ReviewsCount: p.ReviewsCount,
	}
}

func toOrderResponse(o service.Order) orderResponse {
	return orderResponse{
		ID: o.ID, Status: o.Status, Amount: o.Amount, Refunded: o.Refunded, Currency: o.Currency,
		CreatedAt: o.CreatedAt.UTC(), UpdatedAt: o.UpdatedAt.UTC(),
		Subtotal: o.Subtotal, Discount: o.Discount, PromoCode: o.PromoCode,
		GiftBoxes: convert(o.GiftBoxes, func(b service.GiftBox) giftBoxResponse {
			return giftBoxResponse{
				Size: b.Size, Price: b.Price, Message: b.Message,
				Items: convert(b.Items, func(i service.GiftBoxItem) giftBoxItemJSON { return giftBoxItemJSON(i) }),
			}
		}),
		Items: convert(o.Items, func(i service.OrderItem) orderItemResponse { return orderItemResponse(i) }),
	}
}

// convert применяет функцию к каждому элементу. Пустой список остаётся [], а не null.
func convert[A, B any](in []A, f func(A) B) []B {
	out := make([]B, len(in))
	for i, v := range in {
		out[i] = f(v)
	}
	return out
}

// writeServiceError сопоставляет ошибку из service с кодом ответа из контракта.
func writeServiceError(w http.ResponseWriter, r *http.Request, err error) {
	var invalid service.ValidationError
	var outOfStock service.OutOfStockError
	var promo service.PromoError
	var priceChanged service.PriceChangedError
	var productChanged service.ProductChangedError
	switch {
	case errors.As(err, &invalid):
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "The request is not valid",
			map[string]any{"field": invalid.Field, "reason": invalid.Reason})
	case errors.Is(err, service.ErrNotPurchased):
		writeError(w, http.StatusForbidden, "purchase_required", "Only a customer who bought the product can review it", nil)
	case errors.Is(err, service.ErrReviewExists):
		writeError(w, http.StatusConflict, "review_exists", "You have already reviewed this product", nil)
	case errors.Is(err, service.ErrReviewNotFound):
		writeError(w, http.StatusNotFound, "review_not_found", "Review not found", nil)
	case errors.Is(err, service.ErrPhotoNotFound):
		writeError(w, http.StatusNotFound, "photo_not_found", "Photo not found", nil)
	case errors.Is(err, service.ErrPhotoType):
		writeError(w, http.StatusUnsupportedMediaType, "photo_not_supported", "Only JPEG, PNG and WebP are supported", nil)
	case errors.As(err, &outOfStock):
		writeError(w, http.StatusConflict, "out_of_stock", "Not enough stock",
			map[string]any{"product_id": outOfStock.ProductID, "available": outOfStock.Available})
	case errors.As(err, &promo):
		details := map[string]any{"reason": promo.Reason}
		if promo.Reason == service.PromoMinAmount {
			details["min_amount"] = promo.MinAmount
		}
		writeError(w, http.StatusConflict, "promo_code_rejected", "The promo code does not apply", details)
	case errors.As(err, &priceChanged):
		writeError(w, http.StatusConflict, "price_changed", "The order total has changed", map[string]any{"amount": priceChanged.Amount})
	case errors.As(err, &productChanged):
		writeError(w, http.StatusConflict, "product_changed", "Someone else has changed the product",
			map[string]any{"product": toAdminProduct(productChanged.Current)})
	case errors.Is(err, service.ErrPromoExists):
		writeError(w, http.StatusConflict, "promo_code_exists", "The promo code already exists", nil)
	case errors.Is(err, service.ErrPromoNotFound):
		writeError(w, http.StatusNotFound, "promo_code_not_found", "Promo code not found", nil)
	case errors.Is(err, service.ErrKeyReused):
		writeError(w, http.StatusUnprocessableEntity, "idempotency_key_reused", "This Idempotency-Key was used with another order", nil)
	case errors.Is(err, service.ErrProductNotFound):
		writeError(w, http.StatusNotFound, "product_not_found", "Product not found", nil)
	case errors.Is(err, service.ErrNotCancellable):
		writeError(w, http.StatusConflict, "order_not_cancellable", "The order is already paid or closed", nil)
	case errors.Is(err, service.ErrOrderNotFound):
		writeError(w, http.StatusNotFound, "order_not_found", "Order not found", nil)
	default:
		slog.ErrorContext(r.Context(), "внутренняя ошибка", "method", r.Method, "path", r.URL.Path, "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Internal error", nil)
	}
}
