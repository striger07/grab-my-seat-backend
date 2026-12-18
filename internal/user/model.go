package user

import "time"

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
