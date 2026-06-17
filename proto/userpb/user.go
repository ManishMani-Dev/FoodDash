// Package userpb contains hand-written equivalents of protoc-generated code for
// the user service. Messages are plain structs (serialized via the json codec);
// the client and server stubs are real gRPC.
package userpb

import (
	"context"

	"google.golang.org/grpc"
)

// ---- Messages (mirror proto/user.proto) ----

type SignupRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Name     string `json:"name"`
	Role     string `json:"role"`
}

type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type AuthResponse struct {
	Token string `json:"token"`
	User  *User  `json:"user"`
}

type GetUserRequest struct {
	Id string `json:"id"`
}

type User struct {
	Id    string `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
	Role  string `json:"role"`
}

// ---- Server interface ----

type UserServiceServer interface {
	Signup(context.Context, *SignupRequest) (*AuthResponse, error)
	Login(context.Context, *LoginRequest) (*AuthResponse, error)
	GetUser(context.Context, *GetUserRequest) (*User, error)
}

const (
	serviceName   = "user.UserService"
	methodSignup  = "/user.UserService/Signup"
	methodLogin   = "/user.UserService/Login"
	methodGetUser = "/user.UserService/GetUser"
)

// ServiceDesc wires method names to handlers. This is exactly what
// protoc-gen-go-grpc emits, written by hand.
var serviceDesc = grpc.ServiceDesc{
	ServiceName: serviceName,
	HandlerType: (*UserServiceServer)(nil),
	Methods: []grpc.MethodDesc{
		{
			MethodName: "Signup",
			Handler: func(srv any, ctx context.Context, dec func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
				in := new(SignupRequest)
				if err := dec(in); err != nil {
					return nil, err
				}
				return srv.(UserServiceServer).Signup(ctx, in)
			},
		},
		{
			MethodName: "Login",
			Handler: func(srv any, ctx context.Context, dec func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
				in := new(LoginRequest)
				if err := dec(in); err != nil {
					return nil, err
				}
				return srv.(UserServiceServer).Login(ctx, in)
			},
		},
		{
			MethodName: "GetUser",
			Handler: func(srv any, ctx context.Context, dec func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
				in := new(GetUserRequest)
				if err := dec(in); err != nil {
					return nil, err
				}
				return srv.(UserServiceServer).GetUser(ctx, in)
			},
		},
	},
	Streams: []grpc.StreamDesc{},
}

func RegisterUserServiceServer(s *grpc.Server, srv UserServiceServer) {
	s.RegisterService(&serviceDesc, srv)
}

// ---- Client ----

type UserServiceClient interface {
	Signup(context.Context, *SignupRequest, ...grpc.CallOption) (*AuthResponse, error)
	Login(context.Context, *LoginRequest, ...grpc.CallOption) (*AuthResponse, error)
	GetUser(context.Context, *GetUserRequest, ...grpc.CallOption) (*User, error)
}

type userServiceClient struct{ cc grpc.ClientConnInterface }

func NewUserServiceClient(cc grpc.ClientConnInterface) UserServiceClient {
	return &userServiceClient{cc}
}

func (c *userServiceClient) Signup(ctx context.Context, in *SignupRequest, opts ...grpc.CallOption) (*AuthResponse, error) {
	out := new(AuthResponse)
	if err := c.cc.Invoke(ctx, methodSignup, in, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *userServiceClient) Login(ctx context.Context, in *LoginRequest, opts ...grpc.CallOption) (*AuthResponse, error) {
	out := new(AuthResponse)
	if err := c.cc.Invoke(ctx, methodLogin, in, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *userServiceClient) GetUser(ctx context.Context, in *GetUserRequest, opts ...grpc.CallOption) (*User, error) {
	out := new(User)
	if err := c.cc.Invoke(ctx, methodGetUser, in, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}
