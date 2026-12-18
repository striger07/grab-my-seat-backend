package user

import (
	"movie-booking-backend/pkg/config"
	"movie-booking-backend/pkg/middleware"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

func RegisterRoutes(v1 *gin.RouterGroup, db *pgxpool.Pool, cfg *config.Config) {
	h := NewAuthHandler(db, cfg)

	auth := v1.Group("/auth")
	{
		auth.POST("/register", h.Register)
		auth.POST("/login", h.Login)
		auth.POST("/google", h.GoogleLogin)
	}

	users := v1.Group("/users")
	users.Use(middleware.AuthRequired(cfg.JWTSecret))
	{
		users.GET("/me", h.GetMe)
		users.PUT("/me", h.UpdateMe)
	}
}
