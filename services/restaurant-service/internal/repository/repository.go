package repository

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Restaurant struct {
	ID      string
	Name    string
	City    string
	OwnerID string
}

type MenuItem struct {
	ID           string
	RestaurantID string
	Name         string
	PriceCents   int64
	Available    bool
}

var ErrNotFound = errors.New("not found")

type RestaurantRepository interface {
	ListByCity(ctx context.Context, city string) ([]Restaurant, error)
	GetMenu(ctx context.Context, restaurantID string) ([]MenuItem, error)
	GetItemsByIDs(ctx context.Context, ids []string) ([]MenuItem, error)
	AddItem(ctx context.Context, item *MenuItem) error
}

type PostgresRepo struct{ db *pgxpool.Pool }

func NewPostgresRepo(db *pgxpool.Pool) *PostgresRepo { return &PostgresRepo{db: db} }

func (r *PostgresRepo) ListByCity(ctx context.Context, city string) ([]Restaurant, error) {
	q := `SELECT id,name,city,owner_id FROM restaurants WHERE ($1='' OR city=$1) ORDER BY name`
	rows, err := r.db.Query(ctx, q, city)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Restaurant
	for rows.Next() {
		var x Restaurant
		if err := rows.Scan(&x.ID, &x.Name, &x.City, &x.OwnerID); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (r *PostgresRepo) GetMenu(ctx context.Context, restaurantID string) ([]MenuItem, error) {
	rows, err := r.db.Query(ctx,
		`SELECT id,restaurant_id,name,price_cents,available FROM menu_items WHERE restaurant_id=$1`, restaurantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanItems(rows)
}

func (r *PostgresRepo) GetItemsByIDs(ctx context.Context, ids []string) ([]MenuItem, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	// pgx supports passing a slice for an ANY($1) clause.
	rows, err := r.db.Query(ctx,
		`SELECT id,restaurant_id,name,price_cents,available FROM menu_items WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanItems(rows)
}

func (r *PostgresRepo) AddItem(ctx context.Context, item *MenuItem) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO menu_items (id,restaurant_id,name,price_cents,available) VALUES ($1,$2,$3,$4,$5)`,
		item.ID, item.RestaurantID, item.Name, item.PriceCents, item.Available)
	return err
}

func scanItems(rows pgx.Rows) ([]MenuItem, error) {
	var out []MenuItem
	for rows.Next() {
		var m MenuItem
		if err := rows.Scan(&m.ID, &m.RestaurantID, &m.Name, &m.PriceCents, &m.Available); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
