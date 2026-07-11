package repository

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ManishMani-Dev/FoodDash/services/order-service/internal/model"
)

var ErrNotFound = errors.New("order not found")

type OrderRepository interface {
	Create(ctx context.Context, o *model.Order) error
	GetByID(ctx context.Context, id string) (*model.Order, error)
	ListByUser(ctx context.Context, userID string) ([]*model.Order, error)
	UpdateStatus(ctx context.Context, id string, status model.Status) error
}

type PostgresRepo struct{ db *pgxpool.Pool }

func NewPostgresRepo(db *pgxpool.Pool) *PostgresRepo { return &PostgresRepo{db: db} }

// Create writes the order and all its items in a single transaction. If any
// insert fails the whole thing rolls back — you never get a half-written order.
func (r *PostgresRepo) Create(ctx context.Context, o *model.Order) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) // no-op after a successful Commit

	_, err = tx.Exec(ctx,
		`INSERT INTO orders (id,user_id,restaurant_id,total_cents,status) VALUES ($1,$2,$3,$4,$5)`,
		o.ID, o.UserID, o.RestaurantID, o.TotalCents, string(o.Status))
	if err != nil {
		return err
	}
	for _, it := range o.Items {
		_, err = tx.Exec(ctx,
			`INSERT INTO order_items (order_id,menu_item_id,name,quantity,price_cents) VALUES ($1,$2,$3,$4,$5)`,
			o.ID, it.MenuItemID, it.Name, it.Quantity, it.PriceCents)
		if err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (r *PostgresRepo) GetByID(ctx context.Context, id string) (*model.Order, error) {
	var o model.Order
	var status string
	err := r.db.QueryRow(ctx,
		`SELECT id,user_id,restaurant_id,total_cents,status,created_at FROM orders WHERE id=$1`, id).
		Scan(&o.ID, &o.UserID, &o.RestaurantID, &o.TotalCents, &status, &o.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	o.Status = model.Status(status)
	o.Items, err = r.loadItems(ctx, id)
	return &o, err
}

func (r *PostgresRepo) ListByUser(ctx context.Context, userID string) ([]*model.Order, error) {
	rows, err := r.db.Query(ctx,
		`SELECT id,user_id,restaurant_id,total_cents,status,created_at FROM orders WHERE user_id=$1 ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.Order
	for rows.Next() {
		var o model.Order
		var status string
		if err := rows.Scan(&o.ID, &o.UserID, &o.RestaurantID, &o.TotalCents, &status, &o.CreatedAt); err != nil {
			return nil, err
		}
		o.Status = model.Status(status)
		out = append(out, &o)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Load items per order (N+1 is fine for the demo; batch in production).
	for _, o := range out {
		if o.Items, err = r.loadItems(ctx, o.ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *PostgresRepo) UpdateStatus(ctx context.Context, id string, status model.Status) error {
	tag, err := r.db.Exec(ctx, `UPDATE orders SET status=$1 WHERE id=$2`, string(status), id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *PostgresRepo) loadItems(ctx context.Context, orderID string) ([]model.OrderItem, error) {
	rows, err := r.db.Query(ctx,
		`SELECT menu_item_id,name,quantity,price_cents FROM order_items WHERE order_id=$1`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []model.OrderItem
	for rows.Next() {
		var it model.OrderItem
		if err := rows.Scan(&it.MenuItemID, &it.Name, &it.Quantity, &it.PriceCents); err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, rows.Err()
}
