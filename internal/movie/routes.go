package movie

import (
	"movie-booking-backend/pkg/config"
	"movie-booking-backend/pkg/middleware"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

func RegisterRoutes(v1 *gin.RouterGroup, db *pgxpool.Pool, cfg *config.Config) {
	h := NewMovieController(db)

	v1.GET("/movies", h.GetMovies)
	v1.GET("/movies/:id", h.GetMoviesbyID)
	v1.GET("/movies/:id/reviews", h.GetMovieReviews)

	authMovies := v1.Group("/movies")
	authMovies.Use(middleware.AuthRequired(cfg.JWTSecret))
	{
		authMovies.POST("/:id/reviews", h.SubmitMovieReview)
	}

	admin := v1.Group("")
	admin.Use(middleware.AuthRequired(cfg.JWTSecret), middleware.AdminRequired())
	{
		admin.POST("/movies", h.CreateMovie)
		admin.PUT("/movies/:id", h.UpdateMovie)
		admin.DELETE("/movies/:id", h.DeleteMovie)
		admin.PATCH("/movies/:id/featured", h.SetFeaturedMovie)
	}
}
