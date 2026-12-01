package controllers

import (
	"errors"
	"net/http"
	"strings"

	"movie-booking-backend/models"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

type BookingController struct {
	DB  *pgxpool.Pool
	RDB *redis.Client
}

func NewBookingController(db *pgxpool.Pool, rdb *redis.Client) *BookingController {
	return &BookingController{DB: db, RDB: rdb}
}

func getAuthenticatedUserID(c *gin.Context) (string, bool) {
	val, exists := c.Get("userID")
	if !exists {
		return "", false
	}
	userID, ok := val.(string)
	if !ok || strings.TrimSpace(userID) == "" {
		return "", false
	}
	return userID, true
}

func (bc *BookingController) LockSeats(c *gin.Context) {
	userID, ok := getAuthenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "Unauthorized",
		})
		return
	}

	var req struct {
		ShowtimeID      string   `json:"showtime_id" binding:"required"`
		ShowtimeSeatIDs []string `json:"showtime_seat_ids" binding:"required,min=1"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	seen := make(map[string]bool, len(req.ShowtimeSeatIDs))
	cleanSeatIDs := make([]string, 0, len(req.ShowtimeSeatIDs))
	for _, rawID := range req.ShowtimeSeatIDs {
		id := strings.TrimSpace(rawID)
		if id == "" || seen[id] {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Invalid or duplicate seat ID provided",
			})
			return
		}
		seen[id] = true
		cleanSeatIDs = append(cleanSeatIDs, id)
	}

	booking, err := models.LockSeatsAndCreateBooking(
		c.Request.Context(),
		bc.DB,
		bc.RDB,
		userID,
		strings.TrimSpace(req.ShowtimeID),
		cleanSeatIDs,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "Showtime not found or inactive",
			})
			return
		}
		if errors.Is(err, models.ErrSeatsUnavailable) {
			c.JSON(http.StatusConflict, gin.H{
				"error": err.Error(),
			})
			return
		}
		if err.Error() == "one or more seat IDs do not belong to this showtime" {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": err.Error(),
			})
			return
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "22P02" {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Invalid showtime_id or seat ID format",
			})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to lock seats",
		})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"booking": booking,
	})
}

func (bc *BookingController) ConfirmBooking(c *gin.Context) {
	userID, ok := getAuthenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "Unauthorized",
		})
		return
	}

	bookingID := c.Param("id")
	var req struct {
		PaymentMethod string `json:"payment_method" binding:"required"`
		PaymentRef    string `json:"payment_ref" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	booking, err := models.ConfirmBooking(
		c.Request.Context(),
		bc.DB,
		bc.RDB,
		bookingID,
		userID,
		strings.TrimSpace(req.PaymentMethod),
		strings.TrimSpace(req.PaymentRef),
	)
	if err != nil {
		if errors.Is(err, models.ErrBookingInvalid) {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": err.Error(),
			})
			return
		}
		if errors.Is(err, models.ErrLockExpired) {
			c.JSON(http.StatusConflict, gin.H{
				"error": err.Error(),
			})
			return
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "22P02" {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Invalid booking ID format",
			})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to confirm booking",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"booking": booking,
	})
}

func (bc *BookingController) GetMyBookings(c *gin.Context) {
	userID, ok := getAuthenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "Unauthorized",
		})
		return
	}

	bookings, err := models.GetUserBookings(c.Request.Context(), bc.DB, userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to fetch bookings",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"bookings": bookings,
	})
}

// handling cancel booking
func (bc *BookingController) CancelBooking(c *gin.Context) {
	bookingID := c.Param("id")
	userID := c.GetString("userID")

	if bookingID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Booking ID is required"})
		return
	}

	if err := models.CancelBooking(c.Request.Context(), bc.DB, bookingID, userID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Booking not found or already cancelled"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to cancel booking"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Booking cancelled and seats released"})
}

// release booking
func (bc *BookingController) ReleaseBooking(c *gin.Context) {
	bookingID := c.Param("id")
	userID := c.GetString("userID")

	var req struct {
		ShowtimeSeatIDs []string `json:"showtime_seat_ids"`
	}
	_ = c.ShouldBindJSON(&req)

	if err := models.ReleasePendingBooking(
		c.Request.Context(),
		bc.DB,
		bc.RDB,
		bookingID,
		userID,
		req.ShowtimeSeatIDs,
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusOK, gin.H{"message": "Seats already released"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to release seats"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Seats unblocked successfully"})
}
