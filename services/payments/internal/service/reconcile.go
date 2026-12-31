package service

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"
)

// Operation это оплата или возврат. В таком виде их сравнивает сверка.
type Operation struct {
	Kind       string // payment или refund
	ID         string // номер попытки или возврата в магазине
	PaymentID  string
	Status     string
	Amount     int64
	FinishedAt time.Time
}

type Discrepancy struct {
	Type          string  `json:"type"`
	Operation     string  `json:"operation"`
	OperationID   string  `json:"operation_id"`
	PaymentID     *string `json:"payment_id"`
	ShopStatus    *string `json:"shop_status"`
	GatewayStatus *string `json:"gateway_status"`
	ShopAmount    *int64  `json:"shop_amount"`
	GatewayAmount *int64  `json:"gateway_amount"`
}

type Reconciliation struct {
	ID            string
	From          time.Time
	To            time.Time
	Checked       int
	Discrepancies []Discrepancy
	CreatedAt     time.Time
}

// Reconcile сверяет операции за период с реестром шлюза.
func (s *Service) Reconcile(ctx context.Context, from, to time.Time) (Reconciliation, error) {
	// В шлюзе операция завершается раньше, чем в магазине: вебхук мог задержаться.
	// Поэтому для наших операций реестр читаем с запасом назад.
	startedAt, registry, err := s.gw.Registry(ctx, from.Add(-24*time.Hour), to)
	if err != nil {
		return Reconciliation{}, fmt.Errorf("%w: %w", ErrGatewayDown, err)
	}
	ours, err := s.repo.FinishedOperations(ctx, from, to)
	if err != nil {
		return Reconciliation{}, err
	}
	var ids []string
	for _, op := range registry {
		if !op.FinishedAt.Before(from) {
			ids = append(ids, op.ID)
		}
	}
	known, err := s.repo.Operations(ctx, ids)
	if err != nil {
		return Reconciliation{}, err
	}
	checked, found := compare(from, startedAt, registry, ours, known)
	return s.repo.SaveReconciliation(ctx, Reconciliation{From: from, To: to, Checked: checked, Discrepancies: found})
}

func (s *Service) Reconciliations(ctx context.Context) ([]Reconciliation, error) {
	return s.repo.Reconciliations(ctx, 20)
}

// compare ищет расхождения. registry это реестр с запасом назад, ours наши операции за период,
// known наши операции с номерами из реестра за любое время.
func compare(from, startedAt time.Time, registry, ours, known []Operation) (checked int, found []Discrepancy) {
	theirs, mine := map[string]Operation{}, map[string]Operation{}
	for _, op := range registry {
		theirs[op.Kind+op.ID] = op
	}
	for _, op := range append(slices.Clone(known), ours...) {
		mine[op.Kind+op.ID] = op
	}
	found = []Discrepancy{}
	keys := map[string]bool{}
	for _, op := range registry {
		if !op.FinishedAt.Before(from) {
			keys[op.Kind+op.ID] = true
		}
	}
	for _, op := range ours {
		// Шлюз хранит всё в памяти и не помнит того, что было до его запуска.
		if !op.FinishedAt.Before(startedAt) {
			keys[op.Kind+op.ID] = true
		}
	}
	for key := range keys {
		their, atGateway := theirs[key]
		our, inShop := mine[key]
		d := Discrepancy{Operation: cmp.Or(our.Kind, their.Kind), OperationID: cmp.Or(our.ID, their.ID)}
		if inShop {
			d.PaymentID, d.ShopStatus, d.ShopAmount = &our.PaymentID, &our.Status, &our.Amount
		}
		if atGateway {
			d.GatewayStatus, d.GatewayAmount = &their.Status, &their.Amount
		}
		switch {
		case !inShop:
			d.Type = "missing_in_shop"
		case !atGateway:
			d.Type = "missing_in_gateway"
		case our.Status != their.Status:
			d.Type = "status_mismatch"
		case our.Amount != their.Amount:
			d.Type = "amount_mismatch"
		default:
			continue
		}
		found = append(found, d)
	}
	slices.SortFunc(found, func(a, b Discrepancy) int {
		return cmp.Or(cmp.Compare(a.Type, b.Type), cmp.Compare(a.OperationID, b.OperationID))
	})
	return len(keys), found
}
