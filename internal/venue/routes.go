package venue

import (
	"movie-booking-backend/pkg/config"
	"movie-booking-backend/pkg/middleware"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

func RegisterRoutes(v1 *gin.RouterGroup, db *pgxpool.Pool, rdb *redis.Client, cfg *config.Config) {
	h := NewVenueHandler(db, rdb)

	v1.GET("/cities", h.GetCities)
	v1.GET("/theaters", h.GetTheaters)
	v1.GET("/theaters/:id/screens", h.GetScreens)

	admin := v1.Group("")
	admin.Use(middleware.AuthRequired(cfg.JWTSecret), middleware.AdminRequired())
	{
		admin.POST("/cities", h.CreateCity)
		admin.PATCH("/cities/:id/popular", h.UpdateCityPopular)
		admin.POST("/theaters", h.CreateTheater)
		admin.PUT("/theaters/:id", h.UpdateTheater)
		admin.DELETE("/theaters/:id", h.DeleteTheater)
		admin.POST("/theaters/:id/screens", h.CreateScreen)
		admin.POST("/theaters/bulk-upload", h.BulkUploadTheaters)
	}
}
