// Тестовый курьер: берёт доставки через gRPC и отвозит их. В магазин не входит, как и платёжный шлюз.
package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"sync"
	"syscall"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/config"
	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/courier"
	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/events"
	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/tracing"
)

func main() {
	flush := tracing.Setup("courier")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := serve(ctx)
	if err != nil {
		slog.Error("курьер остановлен с ошибкой", "error", err)
	}
	flush()
	if err != nil {
		os.Exit(1)
	}
}

func serve(ctx context.Context) error {
	settings := map[string]string{}
	for _, name := range []string{"AUTH_URL", "DELIVERY_ADDR", "COURIER_EMAIL", "COURIER_PASSWORD", "COURIER_CONTROL_TOKEN"} {
		value, err := config.Required(name)
		if err != nil {
			return err
		}
		settings[name] = value
	}
	pack, err := config.Duration("COURIER_PACK", "3s")
	if err != nil {
		return err
	}
	trip, err := config.Duration("COURIER_TRIP", "60s")
	if err != nil {
		return err
	}
	conn, err := grpc.NewClient(settings["DELIVERY_ADDR"],
		grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithStatsHandler(otelgrpc.NewClientHandler()))
	if err != nil {
		return err
	}
	defer conn.Close()

	account := &account{url: settings["AUTH_URL"] + "/api/auth/login", email: settings["COURIER_EMAIL"], password: settings["COURIER_PASSWORD"]}
	c := courier.New(conn, account.token, pack, trip)
	go c.Run(ctx)

	server := &http.Server{Addr: config.Optional("HTTP_ADDR", ":8086"), Handler: routes(c, settings["COURIER_CONTROL_TOKEN"]), ReadHeaderTimeout: 5 * time.Second}
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	slog.Info("курьер вышел на работу", "addr", server.Addr, "trip", trip.String())
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
		return server.Close()
	}
}

// account хранит токен и входит заново до того, как он истечёт.
type account struct {
	url, email, password string

	mu      sync.Mutex
	current string
	until   time.Time
}

var client = &http.Client{Transport: tracing.Transport{}}

func (a *account) token(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if time.Now().Before(a.until) {
		return a.current, nil
	}
	body, err := json.Marshal(map[string]string{"email": a.email, "password": a.password})
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.url, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("вход курьера: код %d", resp.StatusCode)
	}
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	if out.AccessToken == "" {
		return "", errors.New("вход курьера: в ответе нет токена")
	}
	a.current, a.until = out.AccessToken, time.Now().Add(time.Duration(out.ExpiresIn)*time.Second/2)
	return a.current, nil
}

func routes(c *courier.Courier, controlToken string) http.Handler {
	answer := func(w http.ResponseWriter, status int, body any) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		if err := json.NewEncoder(w).Encode(body); err != nil {
			slog.Warn("ответ не отправлен", "error", err)
		}
	}
	refuse := func(w http.ResponseWriter, status int, code, message string) {
		answer(w, status, map[string]any{"error": map[string]any{"code": code, "message": message, "details": map[string]any{}}})
	}
	// scenario пускает только с токеном и с правильным id покупателя.
	scenario := func(next func(w http.ResponseWriter, r *http.Request, userID string)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Control-Token")), []byte(controlToken)) != 1 {
				refuse(w, http.StatusUnauthorized, "unauthorized", "A correct X-Control-Token is required")
				return
			}
			id := r.PathValue("user_id")
			if !events.IsUUID(id) {
				refuse(w, http.StatusUnprocessableEntity, "validation_error", "user_id must be a UUID")
				return
			}
			next(w, r, id)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /control/scenarios/{user_id}", scenario(func(w http.ResponseWriter, _ *http.Request, id string) {
		answer(w, http.StatusOK, map[string]string{"courier": c.Scenario(id)})
	}))
	mux.HandleFunc("PUT /control/scenarios/{user_id}", scenario(func(w http.ResponseWriter, r *http.Request, id string) {
		var in struct {
			Courier string `json:"courier"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil || !slices.Contains(courier.Scenarios, in.Courier) {
			refuse(w, http.StatusUnprocessableEntity, "validation_error", "courier: one of auto, off, nobody_home, lost_signal")
			return
		}
		c.SetScenario(id, in.Courier)
		answer(w, http.StatusOK, in)
	}))
	return mux
}
