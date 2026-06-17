// Package discovery provides two cross-cutting helpers shared by every service:
//
//  1. A gRPC "json" codec (see the long explanation below).
//  2. Dial/Serve option helpers so clients and servers agree on the codec.
//
// WHY THE JSON CODEC EXISTS (read this — it's a deliberate learning tradeoff):
// The production path is `protoc --go_out --go-grpc_out`, which generates
// strongly-typed structs and the protobuf BINARY codec. The .proto files in
// /proto are the real contracts you would regenerate from.
//
// To keep THIS repo runnable without first installing the protoc toolchain, we
// hand-write small message structs and tell gRPC to serialize them as JSON via
// this codec. Service definitions, routing, streaming, interceptors, deadlines,
// and status codes are all 100% real gRPC — only the wire encoding differs.
//
// To go full protobuf later: run protoc, import the generated *pb packages,
// drop the hand structs, and remove ServerCodec/ClientCodec below.
package discovery

import (
	"encoding/json"

	"google.golang.org/grpc"
	"google.golang.org/grpc/encoding"
)

const codecName = "json"

// Codec implements grpc/encoding.Codec using JSON.
type Codec struct{}

func (Codec) Marshal(v any) ([]byte, error)      { return json.Marshal(v) }
func (Codec) Unmarshal(data []byte, v any) error { return json.Unmarshal(data, v) }
func (Codec) Name() string                       { return codecName }

func init() {
	encoding.RegisterCodec(Codec{})
}

// ServerCodec forces the gRPC server to use JSON encoding.
func ServerCodec() grpc.ServerOption {
	return grpc.ForceServerCodec(Codec{})
}

// ClientCodec makes a gRPC client send/receive JSON.
func ClientCodec() grpc.CallOption {
	return grpc.CallContentSubtype(codecName)
}
