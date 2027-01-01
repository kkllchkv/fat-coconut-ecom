// Package rpc отвечает курьерам по контракту contracts/proto/fatcoconut/courier/v1/courier.proto.
package rpc

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/gen/courierv1"
	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/events"
	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/service"
	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/token"
	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/tracing"
)

const watchInterval = time.Second

type TokenVerifier interface {
	Verify(raw string) (token.User, error)
}

type Server struct {
	courierv1.UnimplementedCourierServiceServer
	svc      *service.Service
	stopping <-chan struct{}
}

func New(svc *service.Service, stopping <-chan struct{}) *Server {
	return &Server{svc: svc, stopping: stopping}
}

type courierKey struct{}

// courier возвращает id курьера. Его положила в контекст проверка токена.
func courier(ctx context.Context) string { return ctx.Value(courierKey{}).(string) }

// Auth проверяет токен и роль до вызова метода и возвращает номер пути в x-trace-id. Служебные методы reflection и health открыты.
func Auth(tokens TokenVerifier) []grpc.ServerOption {
	authorize := func(ctx context.Context, method string) (context.Context, error) {
		grpc.SetHeader(ctx, metadata.Pairs("x-trace-id", tracing.ID(ctx)))
		if !strings.HasPrefix(method, "/"+courierv1.CourierService_ServiceDesc.ServiceName+"/") {
			return ctx, nil
		}
		var header string
		if values := metadata.ValueFromIncomingContext(ctx, "authorization"); len(values) > 0 {
			header = values[0]
		}
		scheme, raw, _ := strings.Cut(header, " ")
		user, err := tokens.Verify(raw)
		if !strings.EqualFold(scheme, "Bearer") || err != nil {
			return ctx, status.Error(codes.Unauthenticated, "the token is missing, wrong or expired")
		}
		if !user.Courier {
			return ctx, status.Error(codes.PermissionDenied, "the courier role is required")
		}
		return context.WithValue(ctx, courierKey{}, user.ID), nil
	}
	return []grpc.ServerOption{
		grpc.StatsHandler(otelgrpc.NewServerHandler()), // начинает шаг пути на каждый вызов
		grpc.ChainUnaryInterceptor(func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
			started := time.Now()
			ctx, err := authorize(ctx, info.FullMethod)
			var out any
			if err == nil {
				out, err = next(ctx, req)
			}
			logCall(ctx, info.FullMethod, started, err)
			return out, err
		}),
		grpc.ChainStreamInterceptor(func(srv any, stream grpc.ServerStream, info *grpc.StreamServerInfo, next grpc.StreamHandler) error {
			started := time.Now()
			ctx, err := authorize(stream.Context(), info.FullMethod)
			if err == nil {
				err = next(srv, &streamWithContext{stream, ctx})
			}
			logCall(ctx, info.FullMethod, started, err)
			return err
		}),
	}
}

type streamWithContext struct {
	grpc.ServerStream
	ctx context.Context
}

func (s *streamWithContext) Context() context.Context { return s.ctx }

func logCall(ctx context.Context, method string, started time.Time, err error) {
	slog.InfoContext(ctx, "вызов gRPC", "method", method, "code", status.Code(err).String(), "duration_ms", time.Since(started).Milliseconds())
}

func (s *Server) ListDeliveries(ctx context.Context, req *courierv1.ListDeliveriesRequest) (*courierv1.ListDeliveriesResponse, error) {
	var found []service.Delivery
	var err error
	switch req.GetScope() {
	case courierv1.ListDeliveriesRequest_SCOPE_UNSPECIFIED, courierv1.ListDeliveriesRequest_SCOPE_AVAILABLE:
		found, err = s.svc.Available(ctx)
	case courierv1.ListDeliveriesRequest_SCOPE_MINE:
		found, err = s.svc.Active(ctx, courier(ctx))
	default:
		return nil, status.Error(codes.InvalidArgument, "scope: unknown value")
	}
	if err != nil {
		return nil, toStatus(ctx, err)
	}
	out := &courierv1.ListDeliveriesResponse{}
	for _, d := range found {
		out.Deliveries = append(out.Deliveries, toProto(d))
	}
	return out, nil
}

// WatchDeliveries раз в секунду смотрит в базу и присылает то, чего ещё не присылал.
func (s *Server) WatchDeliveries(_ *courierv1.WatchDeliveriesRequest, stream grpc.ServerStreamingServer[courierv1.Delivery]) error {
	ticker := time.NewTicker(watchInterval)
	defer ticker.Stop()
	sent := map[string]time.Time{} // id доставки и версия, которую курьер уже видел
	for {
		found, err := s.svc.Available(stream.Context())
		if err != nil {
			return toStatus(stream.Context(), err)
		}
		seen := make(map[string]time.Time, len(found))
		for _, d := range found {
			seen[d.ID] = d.UpdatedAt
			if was, ok := sent[d.ID]; ok && was.Equal(d.UpdatedAt) {
				continue
			}
			if err := stream.Send(toProto(d)); err != nil {
				return err
			}
		}
		sent = seen
		select {
		case <-stream.Context().Done():
			return status.FromContextError(stream.Context().Err()).Err()
		case <-s.stopping:
			return status.Error(codes.Unavailable, "the service is restarting")
		case <-ticker.C:
		}
	}
}

func (s *Server) TakeDelivery(ctx context.Context, req *courierv1.TakeDeliveryRequest) (*courierv1.Delivery, error) {
	return act(ctx, req.GetDeliveryId(), s.svc.Take)
}

func (s *Server) StartDelivery(ctx context.Context, req *courierv1.StartDeliveryRequest) (*courierv1.Delivery, error) {
	return act(ctx, req.GetDeliveryId(), s.svc.Start)
}

func (s *Server) CompleteDelivery(ctx context.Context, req *courierv1.CompleteDeliveryRequest) (*courierv1.Delivery, error) {
	return act(ctx, req.GetDeliveryId(), s.svc.Complete)
}

func (s *Server) FailDelivery(ctx context.Context, req *courierv1.FailDeliveryRequest) (*courierv1.Delivery, error) {
	reason, ok := map[courierv1.FailureReason]string{
		courierv1.FailureReason_FAILURE_REASON_NOBODY_HOME:   service.NobodyHome,
		courierv1.FailureReason_FAILURE_REASON_WRONG_ADDRESS: service.WrongAddress,
	}[req.GetReason()]
	if !ok {
		return nil, status.Error(codes.InvalidArgument, "reason is required")
	}
	return act(ctx, req.GetDeliveryId(), func(ctx context.Context, courierID, id string) (service.Delivery, error) {
		return s.svc.Fail(ctx, courierID, id, reason)
	})
}

func act(ctx context.Context, id string, do func(ctx context.Context, courierID, id string) (service.Delivery, error)) (*courierv1.Delivery, error) {
	if !events.IsUUID(id) {
		return nil, status.Error(codes.InvalidArgument, "delivery_id: a UUID is required")
	}
	d, err := do(ctx, courier(ctx), id)
	if err != nil {
		return nil, toStatus(ctx, err)
	}
	return toProto(d), nil
}

func (s *Server) ReportLocation(stream grpc.ClientStreamingServer[courierv1.LocationPoint, courierv1.ReportLocationResponse]) error {
	out := &courierv1.ReportLocationResponse{}
	id := ""
	for {
		point, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return stream.SendAndClose(out)
		}
		if err != nil {
			return err
		}
		if id == "" {
			id = point.GetDeliveryId()
		}
		p := point.GetPoint()
		switch {
		case !events.IsUUID(id) || point.GetDeliveryId() != id:
			return status.Error(codes.InvalidArgument, "delivery_id: one UUID for the whole stream is required")
		case p == nil || p.X < 0 || p.X > 1000 || p.Y < 0 || p.Y > 1000:
			return status.Error(codes.InvalidArgument, "point: x and y from 0 to 1000")
		case point.RecordedAt.CheckValid() != nil:
			return status.Error(codes.InvalidArgument, "recorded_at is required")
		}
		accepted, err := s.svc.Move(stream.Context(), courier(stream.Context()), id, service.Location{
			Point: service.Point{X: int(p.X), Y: int(p.Y)}, At: point.RecordedAt.AsTime(),
		})
		if err != nil {
			return toStatus(stream.Context(), err)
		}
		if accepted {
			out.Accepted++
		} else {
			out.Ignored++
		}
	}
}

var statuses = map[service.Status]courierv1.DeliveryStatus{
	service.AwaitingSlot: courierv1.DeliveryStatus_DELIVERY_STATUS_AWAITING_SLOT,
	service.Scheduled:    courierv1.DeliveryStatus_DELIVERY_STATUS_SCHEDULED,
	service.Assigned:     courierv1.DeliveryStatus_DELIVERY_STATUS_ASSIGNED,
	service.OnTheWay:     courierv1.DeliveryStatus_DELIVERY_STATUS_ON_THE_WAY,
	service.Delivered:    courierv1.DeliveryStatus_DELIVERY_STATUS_DELIVERED,
	service.Cancelled:    courierv1.DeliveryStatus_DELIVERY_STATUS_CANCELLED,
}

func toProto(d service.Delivery) *courierv1.Delivery {
	out := &courierv1.Delivery{
		Id: d.ID, OrderId: d.OrderID, CustomerId: d.UserID, Status: statuses[d.Status], Address: d.Address, Comment: d.Comment,
	}
	if d.To != nil {
		out.Destination = &courierv1.Point{X: int32(d.To.X), Y: int32(d.To.Y)}
	}
	if d.Slot != nil {
		out.SlotStartsAt = timestamppb.New(*d.Slot)
		out.SlotEndsAt = timestamppb.New(d.Slot.Add(service.SlotLength))
	}
	return out
}

func toStatus(ctx context.Context, err error) error {
	refuse := func(reason, text string) error {
		out, detailErr := status.New(codes.FailedPrecondition, text).WithDetails(&errdetails.ErrorInfo{Reason: reason, Domain: "fatcoconut"})
		if detailErr != nil {
			return status.Error(codes.FailedPrecondition, text)
		}
		return out.Err()
	}
	switch {
	case errors.Is(err, service.ErrNotFound):
		return status.Error(codes.NotFound, "delivery not found")
	case errors.Is(err, service.ErrAlreadyTaken):
		return refuse("ALREADY_TAKEN", "another courier has this delivery")
	case errors.Is(err, service.ErrCancelled):
		return refuse("DELIVERY_CANCELLED", "the delivery was cancelled")
	case errors.Is(err, service.ErrWrongStatus):
		return refuse("WRONG_STATUS", "not possible in the current status")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return status.FromContextError(err).Err()
	}
	slog.ErrorContext(ctx, "внутренняя ошибка", "error", err)
	return status.Error(codes.Internal, "internal error")
}
