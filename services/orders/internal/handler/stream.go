package handler

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/events"
	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/live"
	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/service"
)

const (
	heartbeat   = 15 * time.Second
	streamLimit = 10 * time.Minute // дольше токен может уже не действовать: клиент подключится заново
)

// orderEvents держит соединение открытым и присылает заказ при каждом изменении.
func (h *Handler) orderEvents(w http.ResponseWriter, r *http.Request, userID string) {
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
	changes, err := h.live.Subscribe(r.Context(), order.ID)
	if err != nil {
		slog.WarnContext(r.Context(), "redis: живые обновления недоступны", "error", err)
		writeError(w, http.StatusServiceUnavailable, "live_updates_unavailable", "Live updates are unavailable, poll the order instead", nil)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no") // nginx не должен копить ответ
	flush := http.NewResponseController(w).Flush

	sendOrder := func() error {
		// Читаем заново: между первым чтением и подпиской заказ мог измениться.
		order, err := h.svc.Order(r.Context(), userID, id)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(toOrderResponse(order))
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "event: order\ndata: %s\n\n", raw)
		return err
	}
	if sendOrder() != nil || flush() != nil {
		return
	}
	ticker := time.NewTicker(heartbeat)
	defer ticker.Stop()
	limit := time.After(streamLimit)
	for {
		var err error
		select {
		case <-r.Context().Done():
			return
		case <-h.stopping:
			return
		case <-limit:
			return
		case <-ticker.C:
			_, err = fmt.Fprint(w, ": ping\n\n")
		case what, open := <-changes:
			switch {
			case !open:
				return // Redis пропал: клиент перейдёт на опрос
			case what == live.PaymentChanged:
				_, err = fmt.Fprint(w, "event: payment\ndata: {}\n\n")
			default:
				err = sendOrder()
			}
		}
		if err != nil || flush() != nil {
			return
		}
	}
}
