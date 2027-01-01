// Package courier это тестовый курьер. Он работает с магазином только через его API, как настоящее
// приложение курьера, и умеет ломаться по заказу теста.
package courier

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	pb "github.com/kkllchkv/fat-coconut-ecom/services/delivery/gen/courierv1"
	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/tracing"
)

// Сценарии для одного покупателя.
const (
	Auto       = "auto"        // привозит заказ
	Off        = "off"         // не берёт: доставку ведёт сам тест
	NobodyHome = "nobody_home" // доезжает, но отдать некому
	LostSignal = "lost_signal" // пропадает на полпути
)

var Scenarios = []string{Auto, Off, NobodyHome, LostSignal}

const (
	maxPointInterval = time.Second
	minPoints        = 10
)

var shop = &pb.Point{X: 500, Y: 500}

type Courier struct {
	api   pb.CourierServiceClient
	token func(ctx context.Context) (string, error)
	pack  time.Duration // сколько курьер забирает заказ
	trip  time.Duration // сколько едет до покупателя

	mu        sync.Mutex
	scenarios map[string]string
	busy      map[string]bool // доставки, которыми он занят
	changed   chan struct{}   // надо заново посмотреть на свободные доставки
}

func New(conn grpc.ClientConnInterface, token func(ctx context.Context) (string, error), pack, trip time.Duration) *Courier {
	return &Courier{
		api: pb.NewCourierServiceClient(conn), token: token, pack: pack, trip: trip,
		scenarios: map[string]string{}, busy: map[string]bool{}, changed: make(chan struct{}, 1),
	}
}

func (c *Courier) Scenario(userID string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s := c.scenarios[userID]; s != "" {
		return s
	}
	return Auto
}

func (c *Courier) SetScenario(userID, scenario string) {
	c.mu.Lock()
	c.scenarios[userID] = scenario
	c.mu.Unlock()
	c.lookAgain()
}

func (c *Courier) lookAgain() {
	select {
	case c.changed <- struct{}{}:
	default:
	}
}

// Run работает, пока программу не остановят. Если связь пропала, курьер подключается заново.
func (c *Courier) Run(ctx context.Context) {
	for ctx.Err() == nil {
		err := c.work(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			slog.WarnContext(ctx, "связь с магазином потеряна, подключаемся снова", "error", err)
			sleep(ctx, 2*time.Second)
		}
	}
}

// work продолжает начатые доставки и берёт новые из потока.
func (c *Courier) work(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	auth, err := c.authorize(ctx)
	if err != nil {
		return err
	}
	mine, err := c.api.ListDeliveries(auth, &pb.ListDeliveriesRequest{Scope: pb.ListDeliveriesRequest_SCOPE_MINE})
	if err != nil {
		return err
	}
	for _, d := range mine.Deliveries {
		if c.Scenario(d.CustomerId) != LostSignal { // пропавший сам не находится
			c.handle(ctx, d)
		}
	}
	stream, err := c.api.WatchDeliveries(auth, &pb.WatchDeliveriesRequest{})
	if err != nil {
		return err
	}
	type received struct {
		delivery *pb.Delivery
		err      error
	}
	incoming := make(chan received)
	go func() {
		for {
			d, err := stream.Recv()
			select {
			case incoming <- received{d, err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-c.changed:
			return nil // новый поток снова пришлёт всё, что свободно
		case r := <-incoming:
			if r.err != nil {
				return r.err
			}
			c.handle(ctx, r.delivery)
		}
	}
}

// handle везёт доставку в отдельной горутине. Обрыв потока начатые поездки не останавливает.
func (c *Courier) handle(ctx context.Context, d *pb.Delivery) {
	scenario := c.Scenario(d.CustomerId)
	if scenario == Off {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.busy[d.Id] {
		return
	}
	c.busy[d.Id] = true
	go func() {
		ctx := context.WithoutCancel(ctx)
		err := c.deliver(ctx, d, scenario)
		if err != nil {
			slog.WarnContext(ctx, "доставка не закончена", "delivery_id", d.Id, "error", err)
		}
		c.mu.Lock()
		delete(c.busy, d.Id)
		c.mu.Unlock()
		c.lookAgain() // эту доставку могли назначить снова, пока он был занят
	}()
}

var errLost = errors.New("курьер пропал по сценарию lost_signal")

// deliver это один путь трассировки: вся поездка от назначения до двери.
func (c *Courier) deliver(ctx context.Context, d *pb.Delivery, scenario string) (err error) {
	ctx, span := tracing.Start(ctx, "courier trip", trace.SpanKindInternal,
		attribute.String("delivery.id", d.Id), attribute.String("order.id", d.OrderId), attribute.String("scenario", scenario))
	defer func() { tracing.End(span, err) }()
	ctx, cancel := context.WithTimeout(ctx, c.pack+2*c.trip+time.Minute)
	defer cancel()
	ctx, err = c.authorize(ctx)
	if err != nil {
		return err
	}
	// Оба шага можно повторять, поэтому после перезапуска курьер просто проходит их заново.
	if d.Status == pb.DeliveryStatus_DELIVERY_STATUS_SCHEDULED {
		taken, err := c.api.TakeDelivery(ctx, &pb.TakeDeliveryRequest{DeliveryId: d.Id})
		if status.Code(err) == codes.FailedPrecondition {
			return nil // успел другой курьер или покупатель передумал
		}
		if err != nil {
			return err
		}
		d = taken // покупатель мог поменять адрес перед самой передачей
	}
	if d.Status == pb.DeliveryStatus_DELIVERY_STATUS_ASSIGNED {
		sleep(ctx, c.pack)
	}
	if _, err := c.api.StartDelivery(ctx, &pb.StartDeliveryRequest{DeliveryId: d.Id}); err != nil {
		return err
	}
	if err := c.drive(ctx, d, scenario); err != nil {
		return err
	}
	if scenario == NobodyHome {
		_, err = c.api.FailDelivery(ctx, &pb.FailDeliveryRequest{DeliveryId: d.Id, Reason: pb.FailureReason_FAILURE_REASON_NOBODY_HOME})
	} else {
		_, err = c.api.CompleteDelivery(ctx, &pb.CompleteDeliveryRequest{DeliveryId: d.Id})
	}
	return err
}

// drive едет от магазина к покупателю по прямой и сообщает координаты.
func (c *Courier) drive(ctx context.Context, d *pb.Delivery, scenario string) error {
	stream, err := c.api.ReportLocation(ctx)
	if err != nil {
		return err
	}
	points := max(int(c.trip/maxPointInterval), minPoints)
	for i := range points + 1 {
		if scenario == LostSignal && i > points/2 {
			stream.CloseAndRecv()
			return errLost
		}
		part := float64(i) / float64(points)
		err := stream.Send(&pb.LocationPoint{
			DeliveryId: d.Id, RecordedAt: timestamppb.Now(),
			Point: &pb.Point{X: between(shop.X, d.Destination.X, part), Y: between(shop.Y, d.Destination.Y, part)},
		})
		if err != nil {
			break // причину вернёт CloseAndRecv
		}
		if i < points {
			sleep(ctx, c.trip/time.Duration(points))
		}
	}
	_, err = stream.CloseAndRecv()
	return err
}

func between(from, to int32, part float64) int32 {
	return from + int32(math.Round(float64(to-from)*part))
}

func (c *Courier) authorize(ctx context.Context) (context.Context, error) {
	token, err := c.token(ctx)
	if err != nil {
		return ctx, err
	}
	return metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token), nil
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
