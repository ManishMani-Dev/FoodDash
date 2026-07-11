package handler

import (
	"context"
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/ManishMani-Dev/FoodDash/proto/userpb"
	"github.com/ManishMani-Dev/FoodDash/services/user-service/internal/repository"
	"github.com/ManishMani-Dev/FoodDash/services/user-service/internal/service"
)

// GRPCHandler adapts the gRPC contract to the service layer. It translates
// domain errors into proper gRPC status codes — the transport's only job.
type GRPCHandler struct {
	svc *service.UserService
}

func NewGRPCHandler(svc *service.UserService) *GRPCHandler {
	return &GRPCHandler{svc: svc}
}

func (h *GRPCHandler) Signup(ctx context.Context, req *userpb.SignupRequest) (*userpb.AuthResponse, error) {
	if req.Email == "" || len(req.Password) < 8 {
		return nil, status.Error(codes.InvalidArgument, "email required and password must be >= 8 chars")
	}
	res, err := h.svc.Signup(ctx, req.Email, req.Password, req.Name, req.Role)
	if err != nil {
		switch {
		case errors.Is(err, repository.ErrEmailTaken):
			return nil, status.Error(codes.AlreadyExists, "email already registered")
		case errors.Is(err, service.ErrInvalidRole):
			return nil, status.Error(codes.InvalidArgument, "invalid role")
		default:
			return nil, status.Error(codes.Internal, "signup failed")
		}
	}
	return toAuthResponse(res), nil
}

func (h *GRPCHandler) Login(ctx context.Context, req *userpb.LoginRequest) (*userpb.AuthResponse, error) {
	res, err := h.svc.Login(ctx, req.Email, req.Password)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "invalid email or password")
	}
	return toAuthResponse(res), nil
}

func (h *GRPCHandler) GetUser(ctx context.Context, req *userpb.GetUserRequest) (*userpb.User, error) {
	u, err := h.svc.GetByID(ctx, req.Id)
	if err != nil {
		return nil, status.Error(codes.NotFound, "user not found")
	}
	return &userpb.User{Id: u.ID, Email: u.Email, Name: u.Name, Role: u.Role}, nil
}

func toAuthResponse(res *service.AuthResult) *userpb.AuthResponse {
	return &userpb.AuthResponse{
		Token: res.Token,
		User: &userpb.User{
			Id: res.User.ID, Email: res.User.Email, Name: res.User.Name, Role: res.User.Role,
		},
	}
}
