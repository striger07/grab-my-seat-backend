package models

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type User struct {
	ID           string    `json:"id"`
	Fullname     string    `json:"full_name"`
	Email        string    `json:"email"`
	Passwordhash *string   `json:"-"`
	GoogleID     *string   `json:"-"`
	AvatarURL    *string   `json:"avatar_url"`
	AuthProvider string    `json:"auth_provider"`
	Role         string    `json:"role"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func CreateEmailUser(ctx context.Context, db *pgxpool.Pool, full_name, email, password_hash string) (*User, error) {
	query := `
	INSERT INTO users(full_name,email,password_hash,auth_provider)
	VALUES($1,$2,$3,'email')
	RETURNING id,full_name,email,avatar_url,auth_provider,role,created_at,updated_at
	`
	var u User
	err := db.QueryRow(ctx, query, full_name, email, password_hash).Scan(
		&u.ID, &u.Fullname, &u.Email, &u.AvatarURL, &u.AuthProvider, &u.Role, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &u, nil
}
func FindUserByEmail(ctx context.Context, db *pgxpool.Pool, email string) (*User, error) {
	query := `     
	SELECT id, full_name, email, password_hash, google_id, avatar_url, auth_provider, role, created_at, updated_at
	FROM users
	WHERE email = $1`
	var u User
	err := db.QueryRow(ctx, query, email).Scan(
		&u.ID, &u.Fullname, &u.Email, &u.Passwordhash, &u.GoogleID,
		&u.AvatarURL, &u.AuthProvider, &u.Role, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &u, nil
}
func FindUserByID(ctx context.Context, db *pgxpool.Pool, id string) (*User, error) {
	query := `
	SELECT id, full_name, email, avatar_url, auth_provider, role, created_at, updated_at
	FROM users
	WHERE id = $1`
	var u User
	err := db.QueryRow(ctx, query, id).Scan(
		&u.ID, &u.Fullname, &u.Email,
		&u.AvatarURL, &u.AuthProvider, &u.Role, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &u, nil
}
func UpsertGoogleUser(ctx context.Context, db *pgxpool.Pool, full_name, email, google_id, avatar_url string) (*User, error) {
	query := `
	INSERT INTO users (full_name,email,google_id,avatar_url,auth_provider)
	VALUES ($1,$2,$3,NULLIF($4,''),'google')
	ON CONFLICT (email) DO UPDATE SET
	google_id=COALESCE(users.google_id,EXCLUDED.google_id),
	avatar_url=COALESCE(EXCLUDED.avatar_url,users.avatar_url),
	updated_at=NOW()
	RETURNING id,full_name,email,avatar_url,auth_provider,role,created_at,updated_at
	`
	var u User
	err := db.QueryRow(ctx, query, full_name, email, google_id, avatar_url).Scan(
		&u.ID, &u.Fullname, &u.Email, &u.AvatarURL, &u.AuthProvider, &u.Role, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &u, nil
}
func UpdateUserProfile(ctx context.Context, db *pgxpool.Pool, id, fullname, avatar_url string) (*User, error) {
	query := `
	UPDATE users
	SET full_name=COALESCE(NULLIF($1,''),full_name),
	    avatar_url=COALESCE(NULLIF($2,''),avatar_url),
		updated_at=NOW()
	WHERE id=$3
	RETURNING id,full_name,email,avatar_url,auth_provider,role,created_at,updated_at
	`
	var u User
	err := db.QueryRow(ctx, query, fullname, avatar_url, id).Scan(
		&u.ID, &u.Fullname, &u.Email, &u.AvatarURL, &u.AuthProvider, &u.Role, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &u, nil
}
func UpdateUserPassword(ctx context.Context, db *pgxpool.Pool, id, passwordHash string) error {
	query := `
	UPDATE users
	SET password_hash = $1,
	    updated_at = NOW()
	WHERE id = $2
	`
	tag, err := db.Exec(ctx, query, passwordHash, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}
