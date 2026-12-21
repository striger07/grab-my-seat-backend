package user

import (
	"errors"
	"movie-booking-backend/pkg/config"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

type AuthHandler struct {
	Service *AuthService
}

// not creating db(pool) and cfg(config) globally
// instead we are assigning values
func NewAuthHandler(db *pgxpool.Pool, cfg *config.Config) *AuthHandler {
	return &AuthHandler{Service: NewAuthService(db, cfg)}
}

func writeServiceError(c *gin.Context, err error, fallbackMessage string) {
	var svcErr *ServiceError
	if errors.As(err, &svcErr) {
		c.JSON(svcErr.Status, gin.H{"error": svcErr.Error()})
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{"error": fallbackMessage})
}

// creating a new email account
func (ac *AuthHandler) Register(c *gin.Context) {
	//parsing and validating json
	var req struct {
		FullName string `json:"full_name" binding:"required"`
		Email    string `json:"email" binding:"required,email"`
		Password string `json:"password" binding:"required,min=6"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	res, err := ac.Service.Register(c.Request.Context(), req.FullName, req.Email, req.Password)
	if err != nil {
		writeServiceError(c, err, "Failed to create account")
		return
	}
	// after jwt is generated successfully it will send jwt and user
	c.JSON(http.StatusCreated, gin.H{
		"token": res.Token,
		"user":  res.User,
	})
}

// login page where we verify user and password
func (ac *AuthHandler) Login(c *gin.Context) {
	//again creating struct so that we can pass values into our user.go methods
	var req struct {
		Email    string `json:"email" binding:"required,email"`
		Password string `json:"password" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	res, err := ac.Service.Login(c.Request.Context(), req.Email, req.Password)
	if err != nil {
		writeServiceError(c, err, "Database error")
		return
	}
	//if jwt is created successfully we will send the token and user
	c.JSON(http.StatusOK, gin.H{
		"token": res.Token,
		"user":  res.User,
	})
}

// verifying google sign in
func (ac *AuthHandler) GoogleLogin(c *gin.Context) {
	//again creating struct so that we can pass values into our user.go methods
	var req struct {
		IDToken string `json:"id_token" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Google ID token is required"})
		return
	}

	res, err := ac.Service.GoogleLogin(c.Request.Context(), req.IDToken)
	if err != nil {
		writeServiceError(c, err, "Failed to authenticate with Google")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"token": res.Token,
		"user":  res.User,
	})
}

// getting users profile
func (ac *AuthHandler) GetMe(c *gin.Context) {
	userID := c.GetString("userID")
	user, err := ac.Service.GetMe(c.Request.Context(), userID)
	if err != nil {
		writeServiceError(c, err, "User not found")
		return
	}
	c.JSON(http.StatusOK, gin.H{"user": user})
}

// updating user profile
func (ac *AuthHandler) UpdateMe(c *gin.Context) {
	userID := c.GetString("userID")
	var req struct {
		FullName  string `json:"full_name"`
		AvatarURL string `json:"avatar_url"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	user, err := ac.Service.UpdateMe(c.Request.Context(), userID, req.FullName, req.AvatarURL)
	if err != nil {
		writeServiceError(c, err, "Failed to update profile")
		return
	}

	c.JSON(http.StatusOK, gin.H{"user": user})
}
