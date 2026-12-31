package handler

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/service"
)

const (
	maxQueryRunes = 100
	maxPrice      = 1_000_000_000
)

// productFilter разбирает параметры каталога.
func productFilter(r *http.Request) (service.ProductFilter, error) {
	var f service.ProductFilter
	var err error
	query := r.URL.Query()

	if f.Limit, f.Offset, err = pagination(r); err != nil {
		return f, err
	}
	search := query.Get("q")
	if !utf8.ValidString(search) || strings.ContainsRune(search, 0) || utf8.RuneCountInString(search) > maxQueryRunes {
		return f, service.ValidationError{Field: "q", Reason: "at most " + strconv.Itoa(maxQueryRunes) + " characters"}
	}
	f.Words = strings.Fields(search)
	f.Kinds = slices.Compact(slices.Sorted(slices.Values(query["kind"])))
	for _, kind := range f.Kinds {
		if !slices.Contains(service.Kinds, kind) {
			return f, service.ValidationError{Field: "kind", Reason: "one of: " + strings.Join(service.Kinds, ", ")}
		}
	}
	if f.MinPrice, err = priceParam(r, "min_price"); err != nil {
		return f, err
	}
	if f.MaxPrice, err = priceParam(r, "max_price"); err != nil {
		return f, err
	}
	if f.MinPrice != nil && f.MaxPrice != nil && *f.MinPrice > *f.MaxPrice {
		return f, service.ValidationError{Field: "max_price", Reason: "not less than min_price"}
	}
	switch query.Get("in_stock") {
	case "true":
		f.InStock = true
	case "", "false":
	default:
		return f, service.ValidationError{Field: "in_stock", Reason: "true or false"}
	}
	f.Sort = query.Get("sort")
	if !slices.Contains(service.Sorts, f.Sort) {
		return f, service.ValidationError{Field: "sort", Reason: "price_asc, price_desc or name"}
	}
	f.Language = readLanguage(r)
	return f, nil
}

func priceParam(r *http.Request, name string) (*int64, error) {
	if r.URL.Query().Get(name) == "" {
		return nil, nil
	}
	value, err := intParam(r, name, 0, 0, maxPrice)
	price := int64(value)
	return &price, err
}

// validIDs: id товара в базе это int32, большее число искать незачем.
func validIDs(cart service.Cart) bool {
	for _, bottle := range cart.Bottles() {
		if bottle.ProductID != int(int32(bottle.ProductID)) {
			return false
		}
	}
	return true
}

func (h *Handler) listGiftBoxes(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"items": service.BoxSizes})
}

type quoteResponse struct {
	Items     []quoteLine     `json:"items"`
	GiftBoxes []quoteBox      `json:"gift_boxes"`
	Shortages []quoteShortage `json:"shortages"`
	Promo     *quotePromo     `json:"promo"`
	Subtotal  int64           `json:"subtotal"`
	Discount  int64           `json:"discount_amount"`
	Amount    int64           `json:"amount"`
	Currency  string          `json:"currency"`
}

type quoteLine struct {
	Product  productResponse `json:"product"`
	Quantity int             `json:"quantity"`
}

type quoteBox struct {
	Size     int               `json:"size"`
	Price    int64             `json:"price"`
	Message  string            `json:"message"`
	Products []productResponse `json:"products"`
}

type quoteShortage struct {
	ProductID int `json:"product_id"`
	Available int `json:"available"`
}

type quotePromo struct {
	Code      string               `json:"code"`
	Applied   bool                 `json:"applied"`
	Reason    *service.PromoReason `json:"reason"`
	MinAmount *int64               `json:"min_amount"`
}

func (h *Handler) quoteCart(w http.ResponseWriter, r *http.Request) {
	var cart service.Cart
	if !readJSON(w, r, &cart) {
		return
	}
	if !validIDs(cart) {
		writeServiceError(w, r, service.ValidationError{Field: "product_id", Reason: "the number is too big"})
		return
	}
	language := readLanguage(r)
	quote, err := h.svc.Quote(r.Context(), cart, language)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	out := quoteResponse{
		Items: convert(quote.Items, func(l service.QuoteLine) quoteLine {
			return quoteLine{Product: toProductResponse(l.Product), Quantity: l.Quantity}
		}),
		GiftBoxes: convert(quote.GiftBoxes, func(b service.QuoteBox) quoteBox {
			return quoteBox{Size: b.Size, Price: b.Price, Message: b.Message, Products: convert(b.Products, toProductResponse)}
		}),
		Shortages: convert(quote.Shortages, func(s service.Shortage) quoteShortage { return quoteShortage(s) }),
		Subtotal:  quote.Subtotal, Discount: quote.Discount, Amount: quote.Subtotal - quote.Discount, Currency: "RUB",
	}
	if quote.Promo != nil {
		out.Promo = &quotePromo{Code: quote.Promo.Code, Applied: quote.Promo.Error == nil}
		if rejected := quote.Promo.Error; rejected != nil {
			out.Promo.Reason = &rejected.Reason
			if rejected.Reason == service.PromoMinAmount {
				out.Promo.MinAmount = &rejected.MinAmount
			}
		}
	}
	localized(w, language)
	writeJSON(w, http.StatusOK, out)
}
