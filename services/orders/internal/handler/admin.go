package handler

import (
	"encoding/csv"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/events"
	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/service"
)

// Раздел администратора: заказы всех покупателей, товары и промокоды.

func (h *Handler) adminRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/admin/orders", h.withAdmin(h.adminListOrders))
	mux.HandleFunc("GET /api/admin/orders/export.csv", h.withAdmin(h.adminExportOrders))
	mux.HandleFunc("GET /api/admin/orders/{id}", h.withAdmin(h.adminGetOrder))
	mux.HandleFunc("GET /api/admin/products", h.withAdmin(h.adminListProducts))
	mux.HandleFunc("PATCH /api/admin/products/{id}", h.withAdmin(h.adminUpdateProduct))
	mux.HandleFunc("GET /api/admin/promo-codes", h.withAdmin(h.adminListPromoCodes))
	mux.HandleFunc("POST /api/admin/promo-codes", h.withAdmin(h.adminCreatePromoCode))
	mux.HandleFunc("POST /api/admin/promo-codes/{code}/stop", h.withAdmin(h.adminStopPromoCode))
}

type adminOrderResponse struct {
	orderResponse
	UserID string `json:"user_id"`
}

type adminProductResponse struct {
	productResponse
	Version int `json:"version"`
}

type promoResponse struct {
	Code            string     `json:"code"`
	Percent         *int       `json:"percent"`
	FixedAmount     *int64     `json:"fixed_amount"`
	MinAmount       int64      `json:"min_amount"`
	MaxUses         *int       `json:"max_uses"`
	Used            int        `json:"used"`
	OncePerCustomer bool       `json:"once_per_customer"`
	StartsAt        time.Time  `json:"starts_at"`
	EndsAt          *time.Time `json:"ends_at"`
	CreatedAt       time.Time  `json:"created_at"`
}

type list[T any] struct {
	Items []T `json:"items"`
}

func toAdminOrder(o service.Order) adminOrderResponse {
	return adminOrderResponse{orderResponse: toOrderResponse(o), UserID: o.UserID}
}

func toAdminProduct(p service.AdminProduct) adminProductResponse {
	return adminProductResponse{productResponse: toProductResponse(p.Product), Version: p.Version}
}

func toPromoResponse(p service.PromoCode) promoResponse {
	out := promoResponse{
		Code: p.Code, Percent: p.Percent, FixedAmount: p.FixedAmount, MinAmount: p.MinAmount, MaxUses: p.MaxUses, Used: p.Used,
		OncePerCustomer: p.OncePerCustomer, StartsAt: p.StartsAt.UTC(), CreatedAt: p.CreatedAt.UTC(),
	}
	if p.EndsAt != nil {
		ends := p.EndsAt.UTC()
		out.EndsAt = &ends
	}
	return out
}

func (h *Handler) adminListOrders(w http.ResponseWriter, r *http.Request) {
	filter, err := orderFilter(r)
	if err == nil {
		filter.Limit, filter.Offset, err = pagination(r)
	}
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	orders, total, err := h.svc.AllOrders(r.Context(), filter)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page[adminOrderResponse]{Items: convert(orders, toAdminOrder), Total: total})
}

func (h *Handler) adminGetOrder(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !events.IsUUID(id) {
		writeServiceError(w, r, service.ErrOrderNotFound)
		return
	}
	order, err := h.svc.AnyOrder(r.Context(), id)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toAdminOrder(order))
}

var csvHeader = []string{
	"order_id", "user_id", "status", "created_at", "bottles", "subtotal", "discount_amount", "promo_code",
	"amount", "refunded_amount", "currency",
}

// adminExportOrders отправляет строки по мере чтения из базы: большой файл не копится в памяти.
func (h *Handler) adminExportOrders(w http.ResponseWriter, r *http.Request) {
	filter, err := orderFilter(r)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="orders-`+time.Now().UTC().Format("2006-01-02")+`.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	out := csv.NewWriter(w)
	out.UseCRLF = true
	if out.Write(csvHeader) != nil {
		return
	}
	money := func(n int64) string { return strconv.FormatInt(n, 10) }
	err = h.svc.ExportOrders(r.Context(), filter, func(row service.ExportRow) error {
		o := row.Order
		promo := ""
		if o.PromoCode != nil {
			promo = *o.PromoCode
		}
		return out.Write([]string{
			o.ID, o.UserID, string(o.Status), o.CreatedAt.UTC().Format(time.RFC3339), strconv.Itoa(row.Bottles),
			money(o.Subtotal), money(o.Discount), promo, money(o.Amount), money(o.Refunded), o.Currency,
		})
	})
	out.Flush()
	if err != nil {
		// Код 200 уже отправлен. Обрываем соединение, чтобы неполный файл не приняли за целый.
		slog.ErrorContext(r.Context(), "выгрузка заказов прервана", "error", err)
		panic(http.ErrAbortHandler)
	}
}

var idPrefix = regexp.MustCompile(`^[0-9a-f-]{0,36}$`)

func orderFilter(r *http.Request) (service.OrderFilter, error) {
	query := r.URL.Query()
	f := service.OrderFilter{Statuses: query["status"], Prefix: strings.ToLower(strings.TrimSpace(query.Get("q"))), Sort: query.Get("sort")}
	for _, status := range f.Statuses {
		if !slices.Contains(service.Statuses, service.Status(status)) {
			return f, service.ValidationError{Field: "status", Reason: "no such status"}
		}
	}
	if !idPrefix.MatchString(f.Prefix) {
		return f, service.ValidationError{Field: "q", Reason: "the start of an order or customer number"}
	}
	if f.Sort == "" {
		f.Sort = service.OrderSorts[0]
	}
	if !slices.Contains(service.OrderSorts, f.Sort) {
		return f, service.ValidationError{Field: "sort", Reason: strings.Join(service.OrderSorts, ", ")}
	}
	for name, target := range map[string]**time.Time{"from": &f.From, "to": &f.To} {
		raw := query.Get(name)
		if raw == "" {
			continue
		}
		value, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return f, service.ValidationError{Field: name, Reason: "a time in RFC 3339 format is required"}
		}
		*target = &value
	}
	return f, nil
}

func (h *Handler) adminListProducts(w http.ResponseWriter, r *http.Request) {
	products, err := h.svc.AdminProducts(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list[adminProductResponse]{Items: convert(products, toAdminProduct)})
}

func (h *Handler) adminUpdateProduct(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 32)
	if err != nil {
		writeServiceError(w, r, service.ErrProductNotFound)
		return
	}
	var in struct {
		Version     int    `json:"version"`
		Price       *int64 `json:"price"`
		StockChange int    `json:"stock_change"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	product, err := h.svc.UpdateProduct(r.Context(), service.ProductChange{
		ID: int(id), Version: in.Version, Price: in.Price, StockChange: in.StockChange,
	})
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toAdminProduct(product))
}

func (h *Handler) adminListPromoCodes(w http.ResponseWriter, r *http.Request) {
	promos, err := h.svc.PromoCodes(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list[promoResponse]{Items: convert(promos, toPromoResponse)})
}

func (h *Handler) adminCreatePromoCode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code            string     `json:"code"`
		Percent         *int       `json:"percent"`
		FixedAmount     *int64     `json:"fixed_amount"`
		MinAmount       int64      `json:"min_amount"`
		MaxUses         *int       `json:"max_uses"`
		OncePerCustomer bool       `json:"once_per_customer"`
		StartsAt        time.Time  `json:"starts_at"`
		EndsAt          *time.Time `json:"ends_at"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	promo, err := h.svc.CreatePromoCode(r.Context(), service.PromoCode{
		Code: in.Code, Percent: in.Percent, FixedAmount: in.FixedAmount, MinAmount: in.MinAmount, MaxUses: in.MaxUses,
		OncePerCustomer: in.OncePerCustomer, StartsAt: in.StartsAt, EndsAt: in.EndsAt,
	})
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toPromoResponse(promo))
}

func (h *Handler) adminStopPromoCode(w http.ResponseWriter, r *http.Request) {
	promo, err := h.svc.StopPromoCode(r.Context(), r.PathValue("code"))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toPromoResponse(promo))
}
