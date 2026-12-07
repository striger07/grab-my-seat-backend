package controllers

import (
	"errors"
	"io"
	"movie-booking-backend/models"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

type ShowtimeController struct {
	DB  *pgxpool.Pool
	RDB *redis.Client
}

func NewShowtimeController(db *pgxpool.Pool, rdb *redis.Client) *ShowtimeController {
	return &ShowtimeController{DB: db, RDB: rdb}
}
func (sc *ShowtimeController) CreateShowtime(c *gin.Context) {
	var req struct {
		MovieID   string  `json:"movie_id" binding:"required"`
		ScreenID  string  `json:"screen_id" binding:"required"`
		StartTime string  `json:"start_time" binding:"required"`
		Language  string  `json:"language" binding:"required"`
		Format    string  `json:"format" binding:"required"`
		Price     float64 `json:"price" binding:"required,gt=0"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}
	parsedTime, err := time.Parse(time.RFC3339, strings.TrimSpace(req.StartTime))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid start_time format. Use ISO-8601 / RFC3339 (e.g. 2026-11-22T18:30:00+05:30)",
		})
		return
	}
	now := time.Now()
	startOfToday := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	if parsedTime.Before(startOfToday) {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Showtime and seats cannot be created before today's date",
		})
		return
	}
	showtime := models.ShowTime{
		MovieID:   strings.TrimSpace(req.MovieID),
		ScreenID:  strings.TrimSpace(req.ScreenID),
		StartTime: parsedTime,
		Language:  strings.TrimSpace(req.Language),
		Format:    strings.TrimSpace(req.Format),
		Price:     req.Price,
	}
	if err := models.CreateShowtime(c.Request.Context(), sc.DB, &showtime); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Invalid movie_id or screen_id: record does not exist",
			})
			return
		}
		if err.Error() == "screen has no seats configured" {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": err.Error(),
			})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to create showtime",
		})
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"showtime": showtime,
	})
}
func (sc *ShowtimeController) GetShowtimesbyMovie(c *gin.Context) {
	movieID := c.Param("id")
	CityID := 0
	if cityIDStr := strings.TrimSpace(c.Query("city_id")); cityIDStr != "" {
		parsed, err := strconv.Atoi(cityIDStr)
		if err != nil || parsed < 1 {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Invalid city_id query parameter",
			})
			return
		}
		CityID = parsed
	}
	date := strings.TrimSpace(c.Query("date"))
	if date != "" {
		if _, err := time.Parse("2006-01-02", date); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Invalid date format, use YYYY-MM-DD",
			})
			return
		}
	}
	showtimes, err := models.GetShowtimesbyMovie(c.Request.Context(), sc.DB, movieID, CityID, date)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to fetch showtimes",
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"showtimes": showtimes,
	})
}
func (sc *ShowtimeController) GetShowtimeSeats(c *gin.Context) {
	showtimeID := c.Param("id")
	seats, err := models.GetShowtimeSeats(c.Request.Context(), sc.DB, sc.RDB, showtimeID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to fetch showtime seats",
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"seats": seats,
	})
}
func (sc *ShowtimeController) StreamSeats(c *gin.Context) {
	showtimeID := c.Param("id")
	ctx := c.Request.Context()

	pubsub := sc.RDB.Subscribe(ctx, "showtime:"+showtimeID)
	defer pubsub.Close()

	ch := pubsub.Channel()
	heartbeat := time.NewTicker(25 * time.Second)
	defer heartbeat.Stop()

	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no")

	c.Stream(func(w io.Writer) bool {
		select {
		case <-ctx.Done():
			return false
		case <-heartbeat.C:
			_, _ = w.Write([]byte(": ping\n\n"))
			return true
		case msg, ok := <-ch:
			if !ok {
				return false
			}
			c.SSEvent("seat-update", msg.Payload)
			return true
		}
	})
}
func (sc *ShowtimeController) DeleteShowtime(c *gin.Context) {
	showtimeID := c.Param("id")
	if showtimeID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Showtime ID is required"})
		return
	}

	if err := models.DeleteShowtime(c.Request.Context(), sc.DB, showtimeID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Showtime not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete showtime"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Showtime deleted successfully"})
}
