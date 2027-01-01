package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/events"
	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/service"
)

const (
	authTimeout = 5 * time.Second
	heartbeat   = 20 * time.Second
	writeLimit  = 5 * time.Second
	watchLimit  = 10 * time.Minute // дольше токен может уже не действовать: клиент подключится заново
)

// Свои коды закрытия. Последние три цифры те же, что у похожих кодов HTTP.
const (
	closeBadMessage   websocket.StatusCode = 4400
	closeUnauthorized websocket.StatusCode = 4401
	closeNotFound     websocket.StatusCode = 4404
)

// watch показывает доставку вживую. Браузер не умеет добавлять к WebSocket заголовок Authorization,
// а токен в адресе попал бы в логи, поэтому он приходит первым сообщением.
func (h *Handler) watch(w http.ResponseWriter, r *http.Request) {
	// Accept сам отклоняет запрос со страницы чужого сайта.
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		slog.WarnContext(r.Context(), "websocket: соединение не открыто", "error", err)
		return
	}
	defer conn.CloseNow()
	code, reason := h.serveWatch(r.Context(), conn, r.PathValue("id"))
	conn.Close(code, reason)
}

func (h *Handler) serveWatch(ctx context.Context, conn *websocket.Conn, id string) (websocket.StatusCode, string) {
	// Срок задаёт таймер, а не контекст: истёкший контекст оборвал бы соединение без кода закрытия.
	noAuth := time.AfterFunc(authTimeout, func() { conn.Close(closeUnauthorized, "no auth message in 5 seconds") })
	var hello struct {
		Type  string `json:"type"`
		Token string `json:"token"`
	}
	// wsjson.Read на плохом JSON сам закрыл бы соединение с кодом 1007.
	_, message, err := conn.Read(ctx)
	if err == nil {
		err = json.Unmarshal(message, &hello)
	}
	noAuth.Stop()
	if err != nil {
		return closeBadMessage, "a JSON object is required"
	}
	if hello.Type != "auth" {
		return closeBadMessage, "the first message must be auth"
	}
	user, err := h.tokens.Verify(hello.Token)
	if err != nil {
		return closeUnauthorized, "the token is wrong or expired"
	}
	if !events.IsUUID(id) {
		return closeNotFound, "delivery not found"
	}
	// Дальше клиент только слушает: CloseRead закроет соединение, если он что-то пришлёт.
	ctx = conn.CloseRead(ctx)
	limit := time.After(watchLimit)

	send := func(message map[string]any) error {
		ctx, cancel := context.WithTimeout(ctx, writeLimit)
		defer cancel()
		return wsjson.Write(ctx, conn, message)
	}
	sendDelivery := func() error {
		d, err := h.svc.ByID(ctx, user.ID, id)
		if err != nil {
			return err
		}
		return send(map[string]any{"type": "delivery", "delivery": toResponse(d)})
	}

	if _, err := h.svc.ByID(ctx, user.ID, id); errors.Is(err, service.ErrNotFound) {
		return closeNotFound, "delivery not found"
	}
	changes, err := h.live.Subscribe(ctx, id)
	if err != nil {
		slog.WarnContext(ctx, "redis: живые обновления недоступны", "error", err)
		return websocket.StatusTryAgainLater, "live updates are unavailable"
	}
	// Читаем после подписки: так изменение между ними не потеряется.
	if err := sendDelivery(); err != nil {
		return websocket.StatusInternalError, "internal error"
	}
	ticker := time.NewTicker(heartbeat)
	defer ticker.Stop()
	for {
		var err error
		select {
		case <-ctx.Done():
			return websocket.StatusNormalClosure, ""
		case <-limit:
			return websocket.StatusNormalClosure, "reconnect to continue"
		case <-h.stopping:
			return websocket.StatusGoingAway, "the service is restarting"
		case <-ticker.C:
			pingCtx, cancelPing := context.WithTimeout(ctx, writeLimit)
			err = conn.Ping(pingCtx)
			cancelPing()
		case m, open := <-changes:
			switch {
			case !open && ctx.Err() == nil:
				return websocket.StatusTryAgainLater, "live updates are unavailable"
			case !open:
				return websocket.StatusNormalClosure, ""
			case m.Location != nil:
				err = send(map[string]any{"type": "location", "courier": toCourier(*m.Location)})
			default:
				err = sendDelivery()
			}
		}
		if err != nil {
			return websocket.StatusInternalError, "internal error"
		}
	}
}
