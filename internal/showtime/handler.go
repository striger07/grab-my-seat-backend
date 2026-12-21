package showtime

import (
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

type ShowtimeHandler struct {
	Service *ShowtimeService
}

func NewShowtimeHandler(db *pgxpool.Pool, rdb *redis.Client) *ShowtimeHandler {
	return &ShowtimeHandler{Service: NewShowtimeService(db, rdb)}
}

func writeServiceError(c *gin.Context, err error, fallbackMessage string) {
	var svcErr *ServiceError
	if errors.As(err, &svcErr) {
		c.JSON(svcErr.Status, gin.H{"error": svcErr.Error()})
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{"error": fallbackMessage})
}

func (sc *ShowtimeHandler) CreateShowtime(c *gin.Context) {
	var req ShowtimeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	showtime, err := sc.Service.CreateShowtime(c.Request.Context(), req)
	if err != nil {
		writeServiceError(c, err, "failed to create showtime")
		return
	}

	c.JSON(http.StatusCreated, gin.H{"showtime": showtime})
}

func (sc *ShowtimeHandler) UpdateShowtime(c *gin.Context) {
	showtimeID := c.Param("id")
	var req ShowtimeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	showtime, err := sc.Service.UpdateShowtime(c.Request.Context(), showtimeID, req)
	if err != nil {
		writeServiceError(c, err, "failed to update showtime")
		return
	}

	c.JSON(http.StatusOK, gin.H{"showtime": showtime})
}

func (sc *ShowtimeHandler) GetShowtimesbyMovie(c *gin.Context) {
	showtimes, err := sc.Service.GetShowtimesbyMovie(
		c.Request.Context(),
		c.Param("id"),
		c.Query("city_id"),
		c.Query("date"),
		c.Query("include_past"),
	)
	if err != nil {
		writeServiceError(c, err, "failed to fetch showtimes")
		return
	}
	c.JSON(http.StatusOK, gin.H{"showtimes": showtimes})
}

func (sc *ShowtimeHandler) GetShowtimeSeats(c *gin.Context) {
	showtime, seats, err := sc.Service.GetShowtimeSeats(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeServiceError(c, err, "Failed to fetch showtime seats")
		return
	}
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
	pubsub := sc.Service.SubscribeSeats(ctx, showtimeID)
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
	if err := sc.Service.DeleteShowtime(c.Request.Context(), c.Param("id")); err != nil {
		writeServiceError(c, err, "Failed to delete showtime")
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Showtime deleted successfully"})
}
