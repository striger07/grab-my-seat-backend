package controllers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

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

// Defines the JSON message schema sent to SeatSelection.jsx over SSE.
type seatUpdateEvent struct {
	ShowtimeID      string     `json:"showtime_id"`
	ShowtimeSeatIDs []string   `json:"showtime_seat_ids"`
	SeatIDs         []string   `json:"seat_ids"`
	Status          string     `json:"status"`
	LockedUntil     *time.Time `json:"locked_until,omitempty"`
}

func NewBookingController(db *pgxpool.Pool, rdb *redis.Client) *BookingController {
	return &BookingController{DB: db, RDB: rdb}
}

func (bc *BookingController) publishSeatUpdate(ctx context.Context, showtimeID string,
	seatIDs []string, status string, lockedUntil *time.Time) {
	//if Redis is nil, showtimeID is blank, or seatIDs is empty.
	if bc.RDB == nil || showtimeID == "" || len(seatIDs) == 0 {
		return
	}
	//Marshals seatUpdateEvent into JSON and publishes
	//  it to the per-showtime Redis channel "showtime:" + showtimeID,
	//  which ShowtimeController.StreamSeats forwards immediately to all connected browsers.
	//In your database, there is a distinction between
	// seats.id (the physical chair) and
	// showtime_seats.id (that chair for a specific showtime).
	//  Passing both keys in the JSON payload guarantees
	// that regardless of whether the
	// React frontend (SeatSelection.jsx) looks for
	// data.showtime_seat_ids or data.seat_ids,
	// it gets the list of IDs it needs to turn
	// those seats grey (LOCKED), booked (BOOKED), or available (AVAILABLE).
	payload, err := json.Marshal(seatUpdateEvent{
		ShowtimeID:      showtimeID,
		ShowtimeSeatIDs: seatIDs,
		SeatIDs:         seatIDs,
		Status:          status,
		LockedUntil:     lockedUntil,
	})
	if err != nil {
		return
	}
	//Pushes the payload JSON bytes onto a Redis channel
	// named after the showtim.
	// Any browser currently connected to StreamSeats is subscribed to that exact channel.
	_ = bc.RDB.Publish(ctx, "showtime:"+showtimeID, payload).Err()
}

// getAuthenticatedUserID Extracts "userID"
// injected into gin.Context by AuthRequired middleware
//
//	and verifies it is a non-empty string.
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
	// Verifies userID
	userID, ok := getAuthenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "Unauthorized",
		})
		return
	}
	// Binds showtime_id (required) and showtime_seat_ids (required,min=1) from JSON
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
	//Duplicate & Blank Seat ID Deduplication
	// Uses a seen map (map[string]bool) to catch duplicate seat IDs
	// in the same payload (e.g., sending the same seat twice
	//  to inflate or confuse lock counts) and rejects them immediately with 400 Bad Request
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
		//pgErr.Code == "22P02" (invalid_text_representation)
		// occurs if the showtime_id or seat IDs are not valid UUIDs.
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
	//ensures that if a seat is locked by one user,
	// other users (or the same user in another browser tab)
	// see it as "LOCKED" immediately.
	//Calls bc.publishSeatUpdate(..., "LOCKED", &booking.LockedUntil)
	//  so other open browsers turn those seats grey immediately,
	// then returns 201 Created with the pending booking object
	// (including locked_until for the checkout countdown timer).
	bc.publishSeatUpdate(c.Request.Context(), booking.ShowtimeID, cleanSeatIDs, "LOCKED", &booking.LockedUntil)

	c.JSON(http.StatusCreated, gin.H{
		"booking": booking,
	})
}

func (bc *BookingController) ConfirmBooking(c *gin.Context) {
	//identifying if the user is authenticated or not, if not then return 401 Unauthorized
	userID, ok := getAuthenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "Unauthorized",
		})
		return
	}
	//reads :id (bookingID) from the path,
	//  and requires non-empty
	// payment_method and payment_ref fields (400 Bad Request if omitted).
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
	// Live Broadcast & Response
	//ensures that if a seat is booked by one user,
	// other users (or the same user in another browser tab)
	// see it as "BOOKED" immediately.
	bc.publishSeatUpdate(c.Request.Context(), booking.ShowtimeID, booking.ShowtimeSeatIDs, "BOOKED", nil)

	c.JSON(http.StatusOK, gin.H{
		"booking": booking,
	})
}

func (bc *BookingController) GetMyBookings(c *gin.Context) {
	// Authenticates userID
	userID, ok := getAuthenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "Unauthorized",
		})
		return
	}
	// calls models.GetUserBookings (the 7-table join query)
	//  to return the user's upcoming and past ticket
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
	// Reads bookingID from :id and userID from c.GetString("userID")
	bookingID := c.Param("id")
	userID := c.GetString("userID")

	if bookingID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Booking ID is required"})
		return
	}
	//if everything is valid, calls models.CancelBooking to cancel the booking and release the seats.
	showtimeID, releasedSeatIDs, err := models.CancelBooking(c.Request.Context(), bc.DB, bookingID, userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Booking not found or already cancelled"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to cancel booking"})
		return
	}
	//live broadcast to all connected clients that the seats are now available again.
	bc.publishSeatUpdate(c.Request.Context(), showtimeID, releasedSeatIDs, "AVAILABLE", nil)

	c.JSON(http.StatusOK, gin.H{"message": "Booking cancelled and seats released"})
}

// release booking
func (bc *BookingController) ReleaseBooking(c *gin.Context) {
	bookingID := c.Param("id")
	userID := c.GetString("userID")

	var req struct {
		ShowtimeSeatIDs []string `json:"showtime_seat_ids"`
	}
	//Parses optional showtime_seat_ids
	// (ignoring JSON bind errors via _ = c.ShouldBindJSON(&req)
	// so an empty POST body still succeeds).
	_ = c.ShouldBindJSON(&req)

	showtimeID, releasedSeatIDs, err := models.ReleasePendingBooking(
		c.Request.Context(),
		bc.DB,
		bc.RDB,
		bookingID,
		userID,
		req.ShowtimeSeatIDs,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusOK, gin.H{"message": "Seats already released"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to release seats"})
		return
	}
	//live broadcast to all connected clients that the seats are now available again.
	bc.publishSeatUpdate(c.Request.Context(), showtimeID, releasedSeatIDs, "AVAILABLE", nil)

	c.JSON(http.StatusOK, gin.H{"message": "Seats unblocked successfully"})
}
func (bc *BookingController) VerifyTicket(c *gin.Context) {
	ref := strings.TrimSpace(c.Param("ref"))
	if ref == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Ticket reference is required"})
		return
	}

	ticket, err := models.VerifyTicket(c.Request.Context(), bc.DB, ref)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Ticket not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify ticket"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"ticket": ticket})
}
