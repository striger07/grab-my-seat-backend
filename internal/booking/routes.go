package booking

import (
	"movie-booking-backend/pkg/config"
	"movie-booking-backend/pkg/middleware"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

func RegisterRoutes(v1 *gin.RouterGroup, db *pgxpool.Pool, rdb *redis.Client, cfg *config.Config) {
	h := NewBookingHandler(db, rdb)

	// Public E-Ticket verification (used when scanning QR codes)
	v1.GET("/tickets/:ref", h.VerifyTicket)

	// Authenticated booking routes
	bookings := v1.Group("/bookings")
	bookings.Use(middleware.AuthRequired(cfg.JWTSecret))
	{
		bookings.POST("/lock", h.LockSeats)
		bookings.POST("/:id/confirm", h.ConfirmBooking)
		bookings.GET("/me", h.GetMyBookings)
		bookings.POST("/:id/cancel", h.CancelBooking)
		bookings.POST("/:id/release", h.ReleaseBooking)
	}
}
