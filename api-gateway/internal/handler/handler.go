package handler

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/ManishMani-Dev/FoodDash/api-gateway/internal/client"
	"github.com/ManishMani-Dev/FoodDash/pkg/httpx"
	"github.com/ManishMani-Dev/FoodDash/proto/restaurantpb"
	"github.com/ManishMani-Dev/FoodDash/proto/userpb"
)

// Handler turns REST requests into gRPC calls against the backend services.
type Handler struct {
	clients *client.Clients
}

func New(clients *client.Clients) *Handler { return &Handler{clients: clients} }

// ---- Auth (public) ----

type signupReq struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Name     string `json:"name"`
	Role     string `json:"role"`
}

func (h *Handler) Signup(w http.ResponseWriter, r *http.Request) {
	var req signupReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid body")
		return
	}
	res, err := h.clients.User.Signup(r.Context(), &userpb.SignupRequest{
		Email: req.Email, Password: req.Password, Name: req.Name, Role: req.Role,
	})
	if err != nil {
		httpx.Error(w, grpcToHTTP(err), grpcMessage(err))
		return
	}
	httpx.JSON(w, http.StatusCreated, res)
}

type loginReq struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid body")
		return
	}
	res, err := h.clients.User.Login(r.Context(), &userpb.LoginRequest{Email: req.Email, Password: req.Password})
	if err != nil {
		httpx.Error(w, grpcToHTTP(err), grpcMessage(err))
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}

// ---- Restaurants (authenticated, any role) ----

func (h *Handler) ListRestaurants(w http.ResponseWriter, r *http.Request) {
	city := r.URL.Query().Get("city")
	res, err := h.clients.Restaurant.ListRestaurants(r.Context(), &restaurantpb.ListRestaurantsRequest{City: city})
	if err != nil {
		httpx.Error(w, grpcToHTTP(err), grpcMessage(err))
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}

func (h *Handler) GetMenu(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	res, err := h.clients.Restaurant.GetMenu(r.Context(), &restaurantpb.GetMenuRequest{RestaurantId: id})
	if err != nil {
		httpx.Error(w, grpcToHTTP(err), grpcMessage(err))
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}

// AddMenuItem requires the 'restaurant' role (enforced by RBAC middleware on the route).
type addItemReq struct {
	Name       string `json:"name"`
	PriceCents int64  `json:"price_cents"`
}

func (h *Handler) AddMenuItem(w http.ResponseWriter, r *http.Request) {
	restaurantID := chi.URLParam(r, "id")
	var req addItemReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid body")
		return
	}
	res, err := h.clients.Restaurant.AddMenuItem(r.Context(), &restaurantpb.AddMenuItemRequest{
		RestaurantId: restaurantID, Name: req.Name, PriceCents: req.PriceCents,
	})
	if err != nil {
		httpx.Error(w, grpcToHTTP(err), grpcMessage(err))
		return
	}
	httpx.JSON(w, http.StatusCreated, res)
}
