package api

import (
	"net/http"
	"os"
	"strings"
	"time"

	"movie-booking-backend/internal/booking"
	"movie-booking-backend/internal/movie"
	"movie-booking-backend/internal/showtime"
	"movie-booking-backend/internal/user"
	"movie-booking-backend/internal/venue"
	"movie-booking-backend/pkg/config"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

func SetupRouter(db *pgxpool.Pool, rdb *redis.Client, cfg *config.Config) *gin.Engine {
	//gin.default gives us two middleware attached
	//1 logger records info about incoming http requests
	//2 recovery if someghing unexpected happens inside your route handler
	// causing a pamic without recovery so recovery middleware handles it
	router := gin.Default()
	allowedOrigins := []string{
		"https://localhost:5173",
		"http://localhost:5173",
		"http://192.168.0.196:5173",
	}
	if prodOrigin := strings.TrimSpace(os.Getenv("FRONTEND_URL")); prodOrigin != "" {
		allowedOrigins = append(allowedOrigins, strings.TrimRight(prodOrigin, "/"))
	}

	router.Use(cors.New(cors.Config{
		AllowOrigins:     allowedOrigins,
		AllowMethods:     []string{"GET", "POST", "PUT", "DELETE", "PATCH", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Authorization"},
		AllowCredentials: true,
		MaxAge:           12 * time.Hour,
	}))

	v1 := router.Group("/api/v1")
	{
		healthHandler := func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{
				"status":  "ok",
				"message": "Movie booking API is running",
			})
		}
		v1.GET("/health", healthHandler)
		v1.HEAD("/health", healthHandler)

		user.RegisterRoutes(v1, db, cfg)
		movie.RegisterRoutes(v1, db, cfg)
		venue.RegisterRoutes(v1, db, rdb, cfg)
		showtime.RegisterRoutes(v1, db, rdb, cfg)
		booking.RegisterRoutes(v1, db, rdb, cfg)
	}

	return router
}
