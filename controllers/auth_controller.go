package controllers

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"movie-booking-backend/config"
	"movie-booking-backend/models"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/api/idtoken"
)

type AuthController struct {
	DB  *pgxpool.Pool
	Cfg *config.Config
}

// not creating db(pool) and cfg(config) globally
// instead we are assigning values
func NewAuthController(db *pgxpool.Pool, cfg *config.Config) *AuthController {
	return &AuthController{DB: db, Cfg: cfg}
}

// this is where jwt is created
func generateJWT(user *models.User, secret string) (string, error) {
	//here we are passing 3 things to payload
	claims := jwt.MapClaims{
		"user_id": user.ID,
		"role":    user.Role,
		"exp":     time.Now().Add(1 * 24 * time.Hour).Unix(),
	}
	//prepares the token header(HS256 ALGORITHM) and payload
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	//stamps your jwt signature onto the end and returns the final xxxxxx.yyyyyy.zzzzzz string
	return token.SignedString([]byte(secret))
}

// creating a new email account
func (ac *AuthController) Register(c *gin.Context) {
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

	email := strings.ToLower(strings.TrimSpace(req.Email))
	//hashing the password
	//bcrypt.GenerateFromPassword takes a byte slice ([]byte) for two main reasons:
	// Cryptographic algorithms work on raw bytes, not text
	//Memory mutability (security best practice)
	hashedBytes, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to process password"})
		return
	}
	//inserting and catching duplicate emails
	user, err := models.CreateEmailUser(c.Request.Context(), ac.DB, strings.TrimSpace(req.FullName), email, string(hashedBytes))
	if err != nil {

		var pgErr *pgconn.PgError
		//as email is unique in postgres when someone enters same email it throws an error 23505
		//here out errors.as checks if that error is 23505
		//and if it matches with our existing emails then it will throw a statusconflict status code(409)
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			c.JSON(http.StatusConflict, gin.H{"error": "Email is already registered"})
			return
		}

		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create account"})
		return
	}
	//creating jwt for the user
	token, err := generateJWT(user, ac.Cfg.JWTSecret)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate token"})
		return
	}
	// after jwt is generated successfully it will send jwt and user
	c.JSON(http.StatusCreated, gin.H{
		"token": token,
		"user":  user,
	})
}

// login page where we verify user and password
func (ac *AuthController) Login(c *gin.Context) {
	//again creating struct so that we can pass values into our user.go methods
	var req struct {
		Email    string `json:"email" binding:"required,email"`
		Password string `json:"password" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	email := strings.ToLower(strings.TrimSpace(req.Email))
	user, err := models.FindUserByEmail(c.Request.Context(), ac.DB, email) //passing mail
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) { // if no rows matches with that email then we will return that error
			//here we have write invalid email or password instead of mail not found
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid email or password"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database error"})
		return
	}
	// if that user password is nill that means he/she should have signed with google
	// so we send a message please continue with google
	if user.Passwordhash == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "This account uses Google Sign-In. Please continue with Google."})
		return
	}
	//if password is not nill that means he have signed with email and password
	//so here we are checking if he/she has entered a valid password or not
	//Remember in models/user.go, Passwordhash was defined as *string (a pointer).
	//Putting * in front (*user.Passwordhash) dereferences the pointer to grab the
	// actual string stored at that memory address.
	if err := bcrypt.CompareHashAndPassword([]byte(*user.Passwordhash), []byte(req.Password)); err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid email or password"})
		return
	}
	//then if all the things are fine
	//we will generate jwt for that particular user
	token, err := generateJWT(user, ac.Cfg.JWTSecret)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate token"})
		return
	}
	//if jwt is created successfully we will send the token and user
	c.JSON(http.StatusOK, gin.H{
		"token": token,
		"user":  user,
	})
}

// verifying google sign in
func (ac *AuthController) GoogleLogin(c *gin.Context) {
	//again creating struct so that we can pass values into our user.go methods
	var req struct {
		IDToken string `json:"id_token" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Google ID token is required"})
		return
	}
	//we can direcly send email but we are sending googleid
	//so that any attacker cant enter using postman and sending email field

	payload, err := idtoken.Validate(c.Request.Context(), req.IDToken, ac.Cfg.GoogleClient)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid Google token"})
		return
	}

	googleID := payload.Subject
	email, _ := payload.Claims["email"].(string)
	fullName, _ := payload.Claims["name"].(string)
	avatarURL, _ := payload.Claims["picture"].(string)

	if email == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Google account email not available"})
		return
	}

	user, err := models.UpsertGoogleUser(
		c.Request.Context(),
		ac.DB,
		fullName,
		strings.ToLower(strings.TrimSpace(email)),
		googleID,
		avatarURL,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to authenticate with Google"})
		return
	}
	//if all things are fine generate jwt for that specific user
	token, err := generateJWT(user, ac.Cfg.JWTSecret)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate token"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"token": token,
		"user":  user,
	})
}

// getting users profile
func (ac *AuthController) GetMe(c *gin.Context) {
	userID := c.GetString("userID")
	user, err := models.FindUserByID(c.Request.Context(), ac.DB, userID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "User not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"user": user})
}

// updating user profile
func (ac *AuthController) UpdateMe(c *gin.Context) {
	userID := c.GetString("userID")
	var req struct {
		FullName  string `json:"full_name"`
		AvatarURL string `json:"avatar_url"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	user, err := models.UpdateUserProfile(c.Request.Context(), ac.DB, userID, strings.TrimSpace(req.FullName), strings.TrimSpace(req.AvatarURL))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update profile"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"user": user})
}
