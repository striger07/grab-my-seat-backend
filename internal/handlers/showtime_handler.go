package handlers

import (
	"errors"
	"io"
	"movie-booking-backend/internal/models"
	"movie-booking-backend/internal/repository"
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

type ShowtimeHandler struct {
	DB  *pgxpool.Pool
	RDB *redis.Client
}

func NewShowtimeHandler(db *pgxpool.Pool, rdb *redis.Client) *ShowtimeHandler {
	return &ShowtimeHandler{DB: db, RDB: rdb}
}
func (sc *ShowtimeHandler) CreateShowtime(c *gin.Context) {
	var req struct {
		MovieID    string             `json:"movie_id" binding:"required"`
		ScreenID   string             `json:"screen_id" binding:"required"`
		StartTime  string             `json:"start_time" binding:"required"`
		Language   string             `json:"language" binding:"required"`
		Format     string             `json:"format" binding:"required"`
		Price      float64            `json:"price"`
		TierPrices map[string]float64 `json:"tier_prices"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}
	if req.Price <= 0 && len(req.TierPrices) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Price or tier_prices is required",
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
	ist := time.FixedZone("IST", 5*60*60+30*60)
	parsedTime = parsedTime.In(ist)
	now := time.Now().In(ist)
	startOfToday := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, ist)
	if parsedTime.Before(startOfToday) {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Showtime and seats cannot be created before today's date",
		})
		return
	}
	showtime := models.ShowTime{
		MovieID:    strings.TrimSpace(req.MovieID),
		ScreenID:   strings.TrimSpace(req.ScreenID),
		StartTime:  parsedTime,
		Language:   strings.TrimSpace(req.Language),
		Format:     strings.TrimSpace(req.Format),
		Price:      req.Price,
		TierPrices: req.TierPrices,
	}
	if err := repository.CreateShowtime(c.Request.Context(), sc.DB, &showtime); err != nil {
		var pgErr *pgconn.PgError
		//pgErr.Code == "23503" (foreign_key_violation):
		// movie_id or screen_id does not exist → 400 Bad Request.
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Invalid movie_id or screen_id: record does not exist",
			})
			return
		}
		//pgErr.Code == "23P01" (exclusion_violation)
		//  or "screen time collision": Overlaps an existing
		// screening on the same screen → 409 Conflict.
		if (errors.As(err, &pgErr) && pgErr.Code == "23P01") || strings.HasPrefix(err.Error(), "screen time collision") {
			c.JSON(http.StatusConflict, gin.H{
				"error": err.Error(),
			})
			return
		}
		if err.Error() == "screen has no seats configured" || err.Error() == "movie not found" {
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
func (sc *ShowtimeHandler) UpdateShowtime(c *gin.Context) {
	showtimeID := c.Param("id")
	if showtimeID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Showtime ID is required"})
		return
	}

	var req struct {
		MovieID    string             `json:"movie_id"`
		ScreenID   string             `json:"screen_id" binding:"required"`
		StartTime  string             `json:"start_time" binding:"required"`
		Language   string             `json:"language" binding:"required"`
		Format     string             `json:"format" binding:"required"`
		Price      float64            `json:"price"`
		TierPrices map[string]float64 `json:"tier_prices"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}
	if req.Price <= 0 && len(req.TierPrices) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Price or tier_prices is required",
		})
		return
	}
	parsedTime, err := time.Parse(time.RFC3339, strings.TrimSpace(req.StartTime))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid start_time format. Use ISO-8601 / RFC3339",
		})
		return
	}
	ist := time.FixedZone("IST", 5*60*60+30*60)
	parsedTime = parsedTime.In(ist)

	showtime := models.ShowTime{
		ID:         showtimeID,
		MovieID:    strings.TrimSpace(req.MovieID),
		ScreenID:   strings.TrimSpace(req.ScreenID),
		StartTime:  parsedTime,
		Language:   strings.TrimSpace(req.Language),
		Format:     strings.TrimSpace(req.Format),
		Price:      req.Price,
		TierPrices: req.TierPrices,
	}

	if err := repository.UpdateShowtime(c.Request.Context(), sc.DB, &showtime); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Showtime not found"})
			return
		}
		var pgErr *pgconn.PgError
		//23503 → 400 Bad Request (invalid movie_id or screen_id).
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid movie_id or screen_id: record does not exist"})
			return
		}
		// 23P01 or "screen time collision" → 409 Conflict (time overlap with another screening).
		if (errors.As(err, &pgErr) && pgErr.Code == "23P01") || strings.HasPrefix(err.Error(), "screen time collision") {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
		if strings.HasPrefix(err.Error(), "cannot change screen") || err.Error() == "screen has no seats configured" || err.Error() == "movie not found" {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update showtime"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"showtime": showtime,
	})
}
func (sc *ShowtimeHandler) GetShowtimesbyMovie(c *gin.Context) {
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
	includePast := strings.EqualFold(strings.TrimSpace(c.Query("include_past")), "true")
	showtimes, err := repository.GetShowtimesbyMovie(c.Request.Context(), sc.DB, movieID, CityID, date, includePast)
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
func (sc *ShowtimeHandler) GetShowtimeSeats(c *gin.Context) {
	showtimeID := c.Param("id")
	seats, err := repository.GetShowtimeSeats(c.Request.Context(), sc.DB, sc.RDB, showtimeID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to fetch showtime seats",
		})
		return
	}
	showtime, _ := repository.GetShowtimeByID(c.Request.Context(), sc.DB, showtimeID)
	c.JSON(http.StatusOK, gin.H{
		"showtime": showtime,
		"seats":    seats,
	})
}

// StreamSeats is the real-time Server-Sent Events (SSE) handler
// in ShowtimeController that keeps an open HTTP stream
//
//	between your Go backend and each viewer's browser,
//	pushing live seat changes from Redis Pub/Sub the moment they occur.
func (sc *ShowtimeHandler) StreamSeats(c *gin.Context) {
	//extracts the showtime UUID from the URL
	showtimeID := c.Param("id")
	//ctx := c.Request.Context() grabs the HTTP request context,
	//  which automatically fires ctx.Done() if the user closes their tab,
	//  navigates away, or loses internet connectivity.
	ctx := c.Request.Context()

	//opens a dedicated Pub/Sub subscription on the topic channel
	// for that specific showtime
	pubsub := sc.RDB.Subscribe(ctx, "showtime:"+showtimeID)
	//guarantees the Redis connection is released when the stream ends.
	defer pubsub.Close()

	// exposes the buffered Go channel (<-chan *redis.Message)
	// where go-redis delivers incoming Redis messages in FIFO order.
	ch := pubsub.Channel()
	//heartbeat creates a 25-second timer to keep idle connections
	// alive through reverse proxies and load balancers.
	heartbeat := time.NewTicker(25 * time.Second)
	defer heartbeat.Stop()

	//configuring sse http headers
	//content type:text/event-stream tells the browser to keep reading
	// chunks continuously rather than expecting a fixed-length JSON response.
	//Cache-Control: no-cache and Connection:
	//  keep-alive prevent intermediate caching and keep the TCP socket open.
	//X-Accel-Buffering: no disables response buffering on reverse proxies
	//  (such as Nginx or Render's ingress) so seat updates flush
	//  to the browser immediately instead of sitting in a proxy buffer.
	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no")

	c.Stream(func(w io.Writer) bool {
		select {
		case <-ctx.Done():
			return false
		//Every 25 seconds, it writes : ping\n\n
		// (an SSE comment line ignored by the browser's EventSource,
		//  which resets proxy idle timers) and returns true
		case <-heartbeat.C:
			_, _ = w.Write([]byte(": ping\n\n"))
			return true
		//case msg, ok := <-ch: A seat update arrived from Redis.
		// If !ok (the Redis subscription closed),
		//  it returns false;
		//  otherwise c.SSEvent("seat-update", msg.Payload)
		// formats the JSON payload as
		// event:seat-update\ndata:<json>\n\n and flushes it to the browser.
		case msg, ok := <-ch:
			if !ok {
				return false
			}
			c.SSEvent("seat-update", msg.Payload)
			return true
		}
	})
}
func (sc *ShowtimeHandler) DeleteShowtime(c *gin.Context) {
	showtimeID := c.Param("id")
	if showtimeID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Showtime ID is required"})
		return
	}

	if err := repository.DeleteShowtime(c.Request.Context(), sc.DB, showtimeID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Showtime not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete showtime"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Showtime deleted successfully"})
}
