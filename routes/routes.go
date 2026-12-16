package routes

import (
	"movie-booking-backend/config"
	"movie-booking-backend/controllers"
	"movie-booking-backend/middleware"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

func SetupRouter(db *pgxpool.Pool, rdb *redis.Client, cfg *config.Config) *gin.Engine {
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
	authController := controllers.NewAuthController(db, cfg)
	movieController := controllers.NewMovieController(db)
	venueController := controllers.NewVenueController(db)
	showtimeController := controllers.NewShowtimeController(db, rdb)
	bookingController := controllers.NewBookingController(db, rdb)
	v1 := router.Group("/api/v1")
	{
		v1.GET("/health", func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{
				"status":  "ok",
				"message": "Movie booking API is running",
			})
		})
		auth := v1.Group("/auth")
		{
			auth.POST("/register", authController.Register)
			auth.POST("/login", authController.Login)
			auth.POST("/google", authController.GoogleLogin)
		}
		users := v1.Group("/users")
		users.Use(middleware.AuthRequired(cfg.JWTSecret))
		{
			users.GET("/me", authController.GetMe)
			users.PUT("/me", authController.UpdateMe)
		}
		//Public movies and venues
		v1.GET("/movies", movieController.GetMovies)
		v1.GET("/movies/:id", movieController.GetMoviesbyID)

		v1.GET("/cities", venueController.GetCities)
		v1.GET("/theaters", venueController.GetTheaters)
		v1.GET("/theaters/:id/screens", venueController.GetScreens)

		//Public Showtime and seat map
		v1.GET("/movies/:id/showtimes", showtimeController.GetShowtimesbyMovie)
		v1.GET("/showtimes/:id/seats", showtimeController.GetShowtimeSeats)
		v1.GET("/showtimes/:id/stream", showtimeController.StreamSeats)

		// Public E-Ticket verification (used when scanning QR codes)
		v1.GET("/tickets/:ref", bookingController.VerifyTicket)

		bookings := v1.Group("/bookings")
		bookings.Use(middleware.AuthRequired(cfg.JWTSecret))
		{
			bookings.POST("/lock", bookingController.LockSeats)
			bookings.POST("/:id/confirm", bookingController.ConfirmBooking)
			bookings.GET("/me", bookingController.GetMyBookings)
			bookings.POST("/:id/cancel", bookingController.CancelBooking)
			bookings.POST("/:id/release", bookingController.ReleaseBooking)
		}
		//admin only movies and venues
		admin := v1.Group("")
		admin.Use(middleware.AuthRequired(cfg.JWTSecret), middleware.AdminRequired())
		{
			admin.POST("/movies", movieController.CreateMovie)
			admin.PUT("/movies/:id", movieController.UpdateMovie)
			admin.DELETE("/movies/:id", movieController.DeleteMovie)
			admin.PATCH("/movies/:id/featured", movieController.SetFeaturedMovie)

			admin.POST("/cities", venueController.CreateCity)
			admin.PATCH("/cities/:id/popular", venueController.UpdateCityPopular)
			admin.POST("/theaters", venueController.CreateTheater)
			admin.PUT("/theaters/:id", venueController.UpdateTheater)
			admin.DELETE("/theaters/:id", venueController.DeleteTheater)
			admin.POST("/theaters/:id/screens", venueController.CreateScreen)
			admin.POST("/showtimes", showtimeController.CreateShowtime)
			admin.PUT("/showtimes/:id", showtimeController.UpdateShowtime)
			admin.DELETE("/showtimes/:id", showtimeController.DeleteShowtime)

		}

		// user can review the movie
		v1.GET("/movies/:id/reviews", movieController.GetMovieReviews)
		authMovies := v1.Group("/movies")
		authMovies.Use(middleware.AuthRequired(cfg.JWTSecret))
		{
			authMovies.POST("/:id/reviews", movieController.SubmitMovieReview)
		}

	}
	return router
}
