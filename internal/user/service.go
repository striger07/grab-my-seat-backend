package user

import (
	"context"
	"errors"
	"movie-booking-backend/pkg/config"
	"movie-booking-backend/pkg/security"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/api/idtoken"
)

// ServiceError maps domain/service failures to HTTP status codes for the handler.
type ServiceError struct {
	Status  int
	Message string
	Err     error
}

func (e *ServiceError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return "internal server error"
}

func (e *ServiceError) Unwrap() error {
	return e.Err
}

type AuthService struct {
	DB  *pgxpool.Pool
	Cfg *config.Config
}

func NewAuthService(db *pgxpool.Pool, cfg *config.Config) *AuthService {
	return &AuthService{DB: db, Cfg: cfg}
}

type AuthResult struct {
	Token string
	User  *User
}

// creating a new email account
func (s *AuthService) Register(ctx context.Context, rawFullName, rawEmail, password string) (*AuthResult, error) {
	email := strings.ToLower(strings.TrimSpace(rawEmail))
	//hashing the password
	//bcrypt.GenerateFromPassword takes a byte slice ([]byte) for two main reasons:
	// Cryptographic algorithms work on raw bytes, not text
	//Memory mutability (security best practice)
	//strings are immutable in Go.
	// This is a security feature to prevent
	// accidental exposure of sensitive data
	// like passwords. By converting the password
	// to a byte slice, we can overwrite the memory
	// after use, reducing the risk of leaving sensitive data in memory.
	hashedPassword, err := security.HashPassword(password)
	if err != nil {
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to process password", Err: err}
	}
	//inserting and catching duplicate emails
	user, err := CreateEmailUser(ctx, s.DB, strings.TrimSpace(rawFullName), email, hashedPassword)
	if err != nil {
		var pgErr *pgconn.PgError
		//as email is unique in postgres when someone enters same email it throws an error 23505
		//here out errors.as checks if that error is 23505
		//and if it matches with our existing emails then it will throw a statusconflict status code(409)
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, &ServiceError{Status: http.StatusConflict, Message: "Email is already registered", Err: err}
		}

		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to create account", Err: err}
	}
	//creating jwt for the user
	token, err := security.GenerateJWT(user.ID, user.Role, s.Cfg.JWTSecret)
	if err != nil {
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to generate token", Err: err}
	}
	return &AuthResult{
		Token: token,
		User:  user,
	}, nil
}

// login page where we verify user and password
func (s *AuthService) Login(ctx context.Context, rawEmail, password string) (*AuthResult, error) {
	email := strings.ToLower(strings.TrimSpace(rawEmail))
	user, err := FindUserByEmail(ctx, s.DB, email) //passing mail
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) { // if no rows matches with that email then we will return that error
			//here we have write invalid email or password instead of mail not found
			return nil, &ServiceError{Status: http.StatusUnauthorized, Message: "Invalid email or password", Err: err}
		}
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Database error", Err: err}
	}
	// if that user password is nill that means he/she should have signed with google
	// so we send a message please continue with google
	if user.Passwordhash == nil {
		return nil, &ServiceError{Status: http.StatusBadRequest, Message: "This account uses Google Sign-In. Please continue with Google."}
	}
	//if password is not nill that means he have signed with email and password
	//so here we are checking if he/she has entered a valid password or not
	//Remember in models/user.go, Passwordhash was defined as *string (a pointer).
	//Putting * in front (*user.Passwordhash) dereferences the pointer to grab the
	// actual string stored at that memory address.
	if err := security.CheckPassword(*user.Passwordhash, password); err != nil {
		return nil, &ServiceError{Status: http.StatusUnauthorized, Message: "Invalid email or password", Err: err}
	}
	//then if all the things are fine
	//we will generate jwt for that particular user
	token, err := security.GenerateJWT(user.ID, user.Role, s.Cfg.JWTSecret)
	if err != nil {
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to generate token", Err: err}
	}
	return &AuthResult{
		Token: token,
		User:  user,
	}, nil
}

// verifying google sign in
func (s *AuthService) GoogleLogin(ctx context.Context, idToken string) (*AuthResult, error) {
	//we can direcly send email but we are sending googleid
	payload, err := idtoken.Validate(ctx, idToken, s.Cfg.GoogleClient)
	if err != nil {
		return nil, &ServiceError{Status: http.StatusUnauthorized, Message: "Invalid Google token", Err: err}
	}

	googleID := payload.Subject
	email, _ := payload.Claims["email"].(string)
	fullName, _ := payload.Claims["name"].(string)
	avatarURL, _ := payload.Claims["picture"].(string)

	if email == "" {
		return nil, &ServiceError{Status: http.StatusBadRequest, Message: "Google account email not available"}
	}

	user, err := UpsertGoogleUser(
		ctx,
		s.DB,
		fullName,
		strings.ToLower(strings.TrimSpace(email)),
		googleID,
		avatarURL,
	)
	if err != nil {
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to authenticate with Google", Err: err}
	}
	//if all things are fine generate jwt for that specific user
	token, err := security.GenerateJWT(user.ID, user.Role, s.Cfg.JWTSecret)
	if err != nil {
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to generate token", Err: err}
	}

	return &AuthResult{
		Token: token,
		User:  user,
	}, nil
}

// getting users profile
func (s *AuthService) GetMe(ctx context.Context, userID string) (*User, error) {
	user, err := FindUserByID(ctx, s.DB, userID)
	if err != nil {
		return nil, &ServiceError{Status: http.StatusNotFound, Message: "User not found", Err: err}
	}
	return user, nil
}

// updating user profile
func (s *AuthService) UpdateMe(ctx context.Context, userID, rawFullName, rawAvatarURL string) (*User, error) {
	user, err := UpdateUserProfile(ctx, s.DB, userID, strings.TrimSpace(rawFullName), strings.TrimSpace(rawAvatarURL))
	if err != nil {
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to update profile", Err: err}
	}
	return user, nil
}
