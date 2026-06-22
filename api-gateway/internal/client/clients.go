// Package client holds the gateway's gRPC clients to the backend services.
// Centralizing dial setup keeps the codec/credentials consistent.
package client

import (
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/example/fooddash/pkg/discovery"
	"github.com/example/fooddash/pkg/observability"
	"github.com/example/fooddash/proto/orderpb"
	"github.com/example/fooddash/proto/restaurantpb"
	"github.com/example/fooddash/proto/userpb"
)

type Clients struct {
	User       userpb.UserServiceClient
	Restaurant restaurantpb.RestaurantServiceClient
	Order      orderpb.OrderServiceClient

	conns []*grpc.ClientConn
}

// Dial connects to all three backend services.
func Dial(userAddr, restaurantAddr, orderAddr string) (*Clients, error) {
	dial := func(addr string) (*grpc.ClientConn, error) {
		return grpc.NewClient(addr,
			grpc.WithTransportCredentials(insecure.NewCredentials()),
			grpc.WithDefaultCallOptions(discovery.ClientCodec()),
			grpc.WithChainUnaryInterceptor(observability.UnaryClientInterceptor()),
			grpc.WithStatsHandler(otelgrpc.NewClientHandler()), // inject traceparent into gRPC metadata
		)
	}

	uc, err := dial(userAddr)
	if err != nil {
		return nil, err
	}
	rc, err := dial(restaurantAddr)
	if err != nil {
		return nil, err
	}
	oc, err := dial(orderAddr)
	if err != nil {
		return nil, err
	}

	return &Clients{
		User:       userpb.NewUserServiceClient(uc),
		Restaurant: restaurantpb.NewRestaurantServiceClient(rc),
		Order:      orderpb.NewOrderServiceClient(oc),
		conns:      []*grpc.ClientConn{uc, rc, oc},
	}, nil
}

func (c *Clients) Close() {
	for _, conn := range c.conns {
		_ = conn.Close()
	}
}
