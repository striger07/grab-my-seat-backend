package repository

import (
	"context"

	"movie-booking-backend/internal/models"

	"github.com/jackc/pgx/v5/pgxpool"
)

func CreateEmailUser(ctx context.Context, db *pgxpool.Pool, fullName, email, passwordHash string) (*models.User, error) {
	query := `
		INSERT INTO users (full_name, email, password_hash, auth_provider)
		VALUES ($1, $2, $3, 'email')
		RETURNING id, full_name, email, avatar_url, auth_provider, role, created_at, updated_at
	`
	var u models.User
	err := db.QueryRow(ctx, query, fullName, email, passwordHash).Scan(
		&u.ID, &u.Fullname, &u.Email, &u.AvatarURL, &u.AuthProvider, &u.Role, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func FindUserByEmail(ctx context.Context, db *pgxpool.Pool, email string) (*models.User, error) {
	query := `
		SELECT id, full_name, email, password_hash, google_id, avatar_url, auth_provider, role, created_at, updated_at
		FROM users
		WHERE email = $1
	`
	var u models.User
	err := db.QueryRow(ctx, query, email).Scan(
		&u.ID, &u.Fullname, &u.Email, &u.Passwordhash, &u.GoogleID,
		&u.AvatarURL, &u.AuthProvider, &u.Role, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func FindUserByID(ctx context.Context, db *pgxpool.Pool, id string) (*models.User, error) {
	query := `
		SELECT id, full_name, email, avatar_url, auth_provider, role, created_at, updated_at
		FROM users
		WHERE id = $1
	`
	var u models.User
	err := db.QueryRow(ctx, query, id).Scan(
		&u.ID, &u.Fullname, &u.Email,
		&u.AvatarURL, &u.AuthProvider, &u.Role, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func UpsertGoogleUser(ctx context.Context, db *pgxpool.Pool, fullName, email, googleID, avatarURL string) (*models.User, error) {
	query := `
		INSERT INTO users (full_name, email, google_id, avatar_url, auth_provider)
		VALUES ($1, $2, $3, NULLIF($4, ''), 'google')
		ON CONFLICT (email) DO UPDATE SET
			google_id = COALESCE(users.google_id, EXCLUDED.google_id),
			avatar_url = COALESCE(EXCLUDED.avatar_url, users.avatar_url),
			updated_at = NOW()
		RETURNING id, full_name, email, avatar_url, auth_provider, role, created_at, updated_at
	`
	var u models.User
	err := db.QueryRow(ctx, query, fullName, email, googleID, avatarURL).Scan(
		&u.ID, &u.Fullname, &u.Email, &u.AvatarURL, &u.AuthProvider, &u.Role, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func UpdateUserProfile(ctx context.Context, db *pgxpool.Pool, id, fullName, avatarURL string) (*models.User, error) {
	query := `
		UPDATE users
		SET full_name = COALESCE(NULLIF($1, ''), full_name),
		    avatar_url = COALESCE(NULLIF($2, ''), avatar_url),
		    updated_at = NOW()
		WHERE id = $3
		RETURNING id, full_name, email, avatar_url, auth_provider, role, created_at, updated_at
	`
	var u models.User
	err := db.QueryRow(ctx, query, fullName, avatarURL, id).Scan(
		&u.ID, &u.Fullname, &u.Email, &u.AvatarURL, &u.AuthProvider, &u.Role, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &u, nil
}
