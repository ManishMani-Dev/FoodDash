package repository

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// User is the domain model (separate from the gRPC message type on purpose:
// the transport type and the storage type evolve independently).
type User struct {
	ID           string
	Email        string
	PasswordHash string
	Name         string
	Role         string
}

var ErrNotFound = errors.New("user not found")
var ErrEmailTaken = errors.New("email already registered")

// UserRepository is the interface the service layer depends on. Because it's an
// interface, tests can inject a fake instead of a real database.
type UserRepository interface {
	Create(ctx context.Context, u *User) error
	GetByEmail(ctx context.Context, email string) (*User, error)
	GetByID(ctx context.Context, id string) (*User, error)
}

// PostgresUserRepository is the real implementation backed by pgxpool.
type PostgresUserRepository struct {
	db *pgxpool.Pool
}

func NewPostgresUserRepository(db *pgxpool.Pool) *PostgresUserRepository {
	return &PostgresUserRepository{db: db}
}

func (r *PostgresUserRepository) Create(ctx context.Context, u *User) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO users (id, email, password_hash, name, role) VALUES ($1,$2,$3,$4,$5)`,
		u.ID, u.Email, u.PasswordHash, u.Name, u.Role)
	if err != nil {
		// 23505 = unique_violation (duplicate email)
		if isUniqueViolation(err) {
			return ErrEmailTaken
		}
		return err
	}
	return nil
}

func (r *PostgresUserRepository) GetByEmail(ctx context.Context, email string) (*User, error) {
	return r.scanOne(ctx, `SELECT id,email,password_hash,name,role FROM users WHERE email=$1`, email)
}

func (r *PostgresUserRepository) GetByID(ctx context.Context, id string) (*User, error) {
	return r.scanOne(ctx, `SELECT id,email,password_hash,name,role FROM users WHERE id=$1`, id)
}

func (r *PostgresUserRepository) scanOne(ctx context.Context, q string, arg string) (*User, error) {
	var u User
	err := r.db.QueryRow(ctx, q, arg).Scan(&u.ID, &u.Email, &u.PasswordHash, &u.Name, &u.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func isUniqueViolation(err error) bool {
	// pgx surfaces a typed *pgconn.PgError; 23505 = unique_violation.
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505"
	}
	return false
}
