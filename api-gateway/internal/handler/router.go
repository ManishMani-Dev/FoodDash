package handler

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/example/fooddash/api-gateway/internal/middleware"
	"github.com/example/fooddash/pkg/auth"
)

// Router builds the full HTTP surface of the gateway. Read this file top to
// bottom to see exactly which role can hit which endpoint — it's the single
// source of truth for the API + RBAC policy.
func Router(
	h *Handler,
	ws *WSHub,
	sse *SSEProxy,
	authMW *middleware.Authenticator,
	log *slog.Logger,
) http.Handler {
	r := chi.NewRouter()

	// Global middleware: log everything, rate-limit per IP.
	rl := middleware.NewRateLimiter(100, time.Second) // 100 req/s burst per IP
	r.Use(middleware.Logger(log))
	r.Use(rl.Limit)

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	r.Route("/api/v1", func(r chi.Router) {
		// ---- Public (no auth) ----
		r.Post("/auth/signup", h.Signup)
		r.Post("/auth/login", h.Login)

		// ---- Authenticated (any logged-in role) ----
		r.Group(func(r chi.Router) {
			r.Use(authMW.RequireAuth)

			// Browse restaurants & menus
			r.Get("/restaurants", h.ListRestaurants)
			r.Get("/restaurants/{id}/menu", h.GetMenu)

			// ---- Customer-only ----
			r.Group(func(r chi.Router) {
				r.Use(authMW.RequireRole(auth.RoleCustomer))
				r.Post("/orders", h.PlaceOrder)
				r.Get("/orders", h.ListMyOrders)
				r.Get("/orders/{id}", h.GetOrder)
				r.Get("/orders/{id}/stream", sse.StreamOrder) // SSE live status
				r.Get("/orders/{id}/track", ws.TrackOrder)    // WebSocket live location
			})

			// ---- Restaurant-only ----
			r.Group(func(r chi.Router) {
				r.Use(authMW.RequireRole(auth.RoleRestaurant))
				r.Post("/restaurants/{id}/menu", h.AddMenuItem)
				// A restaurant accepts/advances its orders:
				r.Patch("/orders/{id}/status", h.UpdateOrderStatus)
			})

			// ---- Driver-only ----
			r.Group(func(r chi.Router) {
				r.Use(authMW.RequireRole(auth.RoleDriver))
				r.Get("/driver/orders/{id}/location", ws.DriverPush) // WebSocket: push location
				r.Patch("/driver/orders/{id}/status", h.UpdateOrderStatus)
			})

			// ---- Admin (full status control) ----
			r.Group(func(r chi.Router) {
				r.Use(authMW.RequireRole(auth.RoleAdmin))
				r.Patch("/admin/orders/{id}/status", h.UpdateOrderStatus)
			})
		})
	})

	return r
}
