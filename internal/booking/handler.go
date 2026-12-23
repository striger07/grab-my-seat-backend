package booking

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

type BookingHandler struct {
	Service *BookingService
}

// NewBookingHandler keeps the existing constructor signature for routes wiring while delegating logic to BookingService.
func NewBookingHandler(db *pgxpool.Pool, rdb *redis.Client) *BookingHandler {
	return &BookingHandler{Service: NewBookingService(db, rdb)}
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

func writeServiceError(c *gin.Context, err error, fallbackMessage string) {
	var svcErr *ServiceError
	if errors.As(err, &svcErr) {
		c.JSON(svcErr.Status, gin.H{"error": svcErr.Error()})
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{"error": fallbackMessage})
}

func (bc *BookingHandler) LockSeats(c *gin.Context) {
	userID, ok := getAuthenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	var req struct {
		ShowtimeID      string   `json:"showtime_id" binding:"required"`
		ShowtimeSeatIDs []string `json:"showtime_seat_ids" binding:"required,min=1"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	booking, err := bc.Service.LockSeats(c.Request.Context(), userID, req.ShowtimeID, req.ShowtimeSeatIDs)
	if err != nil {
		writeServiceError(c, err, "Failed to lock seats")
		return
	}

	c.JSON(http.StatusCreated, gin.H{"booking": booking})
}

func (bc *BookingHandler) ConfirmBooking(c *gin.Context) {
	userID, ok := getAuthenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	bookingID := c.Param("id")
	var req struct {
		PaymentMethod string `json:"payment_method" binding:"required"`
		PaymentRef    string `json:"payment_ref" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	booking, err := bc.Service.ConfirmBooking(c.Request.Context(), userID, bookingID, req.PaymentMethod, req.PaymentRef)
	if err != nil {
		writeServiceError(c, err, "Failed to confirm booking")
		return
	}

	c.JSON(http.StatusOK, gin.H{"booking": booking})
}

func (bc *BookingHandler) GetMyBookings(c *gin.Context) {
	userID, ok := getAuthenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	bookings, err := bc.Service.GetMyBookings(c.Request.Context(), userID)
	if err != nil {
		writeServiceError(c, err, "Failed to fetch bookings")
		return
	}

	c.JSON(http.StatusOK, gin.H{"bookings": bookings})
}

func (bc *BookingHandler) CancelBooking(c *gin.Context) {
	userID, ok := getAuthenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	bookingID := c.Param("id")
	if err := bc.Service.CancelBooking(c.Request.Context(), bookingID, userID); err != nil {
		writeServiceError(c, err, "Failed to cancel booking")
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Booking cancelled and seats released"})
}

func (bc *BookingHandler) ReleaseBooking(c *gin.Context) {
	userID, ok := getAuthenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	bookingID := c.Param("id")
	var req struct {
		ShowtimeSeatIDs []string `json:"showtime_seat_ids"`
	}
	_ = c.ShouldBindJSON(&req)

	message, err := bc.Service.ReleaseBooking(c.Request.Context(), bookingID, userID)
	if err != nil {
		writeServiceError(c, err, "Failed to release seats")
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": message})
}

func (bc *BookingHandler) VerifyTicket(c *gin.Context) {
	ticket, err := bc.Service.VerifyTicket(c.Request.Context(), c.Param("ref"))
	if err != nil {
		writeServiceError(c, err, "Failed to verify ticket")
		return
	}

	c.JSON(http.StatusOK, gin.H{"ticket": ticket})
}
