package showtime

import (
	"movie-booking-backend/pkg/config"
	"movie-booking-backend/pkg/middleware"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

func RegisterRoutes(v1 *gin.RouterGroup, db *pgxpool.Pool, rdb *redis.Client, cfg *config.Config) {
	h := NewShowtimeHandler(db, rdb)

	// Public showtime and seat map
	v1.GET("/movies/:id/showtimes", h.GetShowtimesbyMovie)
	v1.GET("/showtimes/:id/seats", h.GetShowtimeSeats)
	v1.GET("/showtimes/:id/stream", h.StreamSeats)

	// Admin only showtime routes
	admin := v1.Group("")
	admin.Use(middleware.AuthRequired(cfg.JWTSecret), middleware.AdminRequired())
	{
		admin.POST("/showtimes", h.CreateShowtime)
		admin.PUT("/showtimes/:id", h.UpdateShowtime)
		admin.DELETE("/showtimes/:id", h.DeleteShowtime)
	}
}
