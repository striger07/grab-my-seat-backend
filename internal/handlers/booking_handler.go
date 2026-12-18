package handlers

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"movie-booking-backend/internal/models"
	"movie-booking-backend/internal/repository"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

type BookingHandler struct {
	DB  *pgxpool.Pool
	RDB *redis.Client
}

type seatUpdateEvent struct {
	ShowtimeID      string     `json:"showtime_id"`
	ShowtimeSeatIDs []string   `json:"showtime_seat_ids"`
	SeatIDs         []string   `json:"seat_ids"`
	Status          string     `json:"status"`
	LockedUntil     *time.Time `json:"locked_until,omitempty"`
}

func NewBookingHandler(db *pgxpool.Pool, rdb *redis.Client) *BookingHandler {
	return &BookingHandler{DB: db, RDB: rdb}
}

func (bc *BookingHandler) publishSeatUpdate(ctx context.Context, showtimeID string,
	seatIDs []string, status string, lockedUntil *time.Time) {
	if bc.RDB == nil || showtimeID == "" || len(seatIDs) == 0 {
		return
	}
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
	_ = bc.RDB.Publish(ctx, "showtime:"+showtimeID, payload).Err()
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

	// Deduplicate and sanitize seat IDs
	seen := make(map[string]bool, len(req.ShowtimeSeatIDs))
	cleanSeatIDs := make([]string, 0, len(req.ShowtimeSeatIDs))
	for _, rawID := range req.ShowtimeSeatIDs {
		id := strings.TrimSpace(rawID)
		if id == "" || seen[id] {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid or duplicate seat ID provided"})
			return
		}
		seen[id] = true
		cleanSeatIDs = append(cleanSeatIDs, id)
	}

	ctx := c.Request.Context()
	showtimeID := strings.TrimSpace(req.ShowtimeID)

	// 1. Fetch showtime pricing from DB
	ticketPrice, tierPrices, err := repository.GetShowtimePricing(ctx, bc.DB, showtimeID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Showtime not found or inactive"})
			return
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "22P02" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid showtime_id or seat ID format"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to lock seats"})
		return
	}

	// 2. Fetch requested seats and verify availability & calculate total amount
	seats, err := repository.GetShowtimeSeatsForBooking(ctx, bc.DB, showtimeID, cleanSeatIDs)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "22P02" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid showtime_id or seat ID format"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to lock seats"})
		return
	}

	if len(seats) != len(cleanSeatIDs) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "one or more seat IDs do not belong to this showtime"})
		return
	}

	var totalAmount float64
	for _, s := range seats {
		if s.Status != "AVAILABLE" {
			c.JSON(http.StatusConflict, gin.H{"error": repository.ErrSeatsUnavailable.Error()})
			return
		}
		totalAmount += resolveTierPrice(tierPrices, s.SeatType, ticketPrice)
	}

	// 3. Atomically lock each seat in Redis for 10 minutes using SETNX (with rollback on conflict)
	lockTTL := 10 * time.Minute
	acquiredKeys := make([]string, 0, len(cleanSeatIDs))

	for _, seatID := range cleanSeatIDs {
		lockKey := fmt.Sprintf("seat_lock:%s:%s", showtimeID, seatID)
		acquired, err := repository.SetSeatLock(ctx, bc.RDB, lockKey, userID, lockTTL)
		if err != nil {
			_ = repository.DeleteRedisKeys(ctx, bc.RDB, acquiredKeys...)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to lock seats"})
			return
		}
		if !acquired {
			_ = repository.DeleteRedisKeys(ctx, bc.RDB, acquiredKeys...)
			c.JSON(http.StatusConflict, gin.H{"error": repository.ErrSeatsUnavailable.Error()})
			return
		}
		acquiredKeys = append(acquiredKeys, lockKey)
	}

	// 4. Create the PENDING booking session in Redis (zero DB writes until payment succeeds)
	now := time.Now()
	lockedUntil := now.Add(lockTTL)
	booking := &models.Booking{
		ID:              generateUUID(),
		UserID:          userID,
		ShowtimeID:      showtimeID,
		ShowtimeSeatIDs: cleanSeatIDs,
		TotalAmount:     totalAmount,
		Status:          "PENDING",
		LockedUntil:     lockedUntil,
		CreatedAt:       now,
	}

	cacheData := models.PendingBookingCache{
		ID:              booking.ID,
		UserID:          userID,
		ShowtimeID:      showtimeID,
		ShowtimeSeatIDs: cleanSeatIDs,
		TotalAmount:     totalAmount,
		LockedUntil:     lockedUntil,
		CreatedAt:       now,
	}

	pendingKey := fmt.Sprintf("pending_booking:%s", booking.ID)
	if err := repository.SavePendingBooking(ctx, bc.RDB, pendingKey, cacheData, lockTTL); err != nil {
		_ = repository.DeleteRedisKeys(ctx, bc.RDB, acquiredKeys...)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to lock seats"})
		return
	}

	// Broadcast LOCKED status over SSE
	bc.publishSeatUpdate(ctx, booking.ShowtimeID, cleanSeatIDs, "LOCKED", &booking.LockedUntil)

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

	ctx := c.Request.Context()
	paymentMethod := strings.TrimSpace(req.PaymentMethod)
	paymentRef := strings.TrimSpace(req.PaymentRef)

	// 1. Fetch pending booking from Redis
	pendingKey := fmt.Sprintf("pending_booking:%s", bookingID)
	pending, err := repository.GetPendingBooking(ctx, bc.RDB, pendingKey)
	if err != nil {
		if errors.Is(err, repository.ErrBookingInvalid) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if errors.Is(err, repository.ErrLockExpired) {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to confirm booking"})
		return
	}

	if pending.UserID != userID {
		c.JSON(http.StatusBadRequest, gin.H{"error": repository.ErrBookingInvalid.Error()})
		return
	}

	// 2. Verify all seat locks still belong to this user
	lockKeys := make([]string, len(pending.ShowtimeSeatIDs))
	for i, seatID := range pending.ShowtimeSeatIDs {
		lockKeys[i] = fmt.Sprintf("seat_lock:%s:%s", pending.ShowtimeID, seatID)
		ownerID, err := repository.GetSeatLockOwner(ctx, bc.RDB, lockKeys[i])
		if err != nil || ownerID != userID {
			c.JSON(http.StatusConflict, gin.H{"error": repository.ErrLockExpired.Error()})
			return
		}
	}

	// 3. Persist booking and mark seats BOOKED in PostgreSQL transaction
	booking := &models.Booking{
		ID:              pending.ID,
		UserID:          pending.UserID,
		ShowtimeID:      pending.ShowtimeID,
		ShowtimeSeatIDs: pending.ShowtimeSeatIDs,
		TotalAmount:     pending.TotalAmount,
		Status:          "CONFIRMED",
		PaymentMethod:   &paymentMethod,
		PaymentRef:      &paymentRef,
		CreatedAt:       pending.CreatedAt,
	}

	if err := repository.InsertConfirmedBookingTx(ctx, bc.DB, booking, pending.ShowtimeSeatIDs, paymentMethod, paymentRef); err != nil {
		if errors.Is(err, repository.ErrSeatsUnavailable) {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "22P02" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid booking ID format"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to confirm booking"})
		return
	}

	// 4. Clean up Redis keys
	keysToDelete := append(lockKeys, pendingKey)
	_ = repository.DeleteRedisKeys(ctx, bc.RDB, keysToDelete...)

	// Broadcast BOOKED status over SSE
	bc.publishSeatUpdate(ctx, booking.ShowtimeID, booking.ShowtimeSeatIDs, "BOOKED", nil)

	c.JSON(http.StatusOK, gin.H{"booking": booking})
}

func (bc *BookingHandler) GetMyBookings(c *gin.Context) {
	userID, ok := getAuthenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	bookings, err := repository.GetUserBookings(c.Request.Context(), bc.DB, userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch bookings"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"bookings": bookings})
}

func (bc *BookingHandler) CancelBooking(c *gin.Context) {
	bookingID := c.Param("id")
	userID := c.GetString("userID")

	if bookingID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Booking ID is required"})
		return
	}

	showtimeID, releasedSeatIDs, err := repository.CancelBookingTx(c.Request.Context(), bc.DB, bookingID, userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Booking not found or already cancelled"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to cancel booking"})
		return
	}

	bc.publishSeatUpdate(c.Request.Context(), showtimeID, releasedSeatIDs, "AVAILABLE", nil)

	c.JSON(http.StatusOK, gin.H{"message": "Booking cancelled and seats released"})
}

func (bc *BookingHandler) ReleaseBooking(c *gin.Context) {
	bookingID := c.Param("id")
	userID := c.GetString("userID")

	var req struct {
		ShowtimeSeatIDs []string `json:"showtime_seat_ids"`
	}
	_ = c.ShouldBindJSON(&req)

	if bc.RDB == nil {
		c.JSON(http.StatusOK, gin.H{"message": "Seats unblocked successfully"})
		return
	}

	ctx := c.Request.Context()
	pendingKey := fmt.Sprintf("pending_booking:%s", bookingID)
	pending, err := repository.GetPendingBooking(ctx, bc.RDB, pendingKey)
	if err != nil {
		if errors.Is(err, repository.ErrLockExpired) {
			c.JSON(http.StatusOK, gin.H{"message": "Seats already released"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to release seats"})
		return
	}

	if pending.UserID != userID {
		c.JSON(http.StatusForbidden, gin.H{"error": repository.ErrBookingInvalid.Error()})
		return
	}

	keysToDelete := make([]string, 0, len(pending.ShowtimeSeatIDs)+1)
	releasedSeatIDs := make([]string, 0, len(pending.ShowtimeSeatIDs))
	for _, seatID := range pending.ShowtimeSeatIDs {
		lockKey := fmt.Sprintf("seat_lock:%s:%s", pending.ShowtimeID, seatID)
		ownerID, err := repository.GetSeatLockOwner(ctx, bc.RDB, lockKey)
		if err == nil && ownerID == userID {
			keysToDelete = append(keysToDelete, lockKey)
			releasedSeatIDs = append(releasedSeatIDs, seatID)
		}
	}
	keysToDelete = append(keysToDelete, pendingKey)

	if err := repository.DeleteRedisKeys(ctx, bc.RDB, keysToDelete...); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to release seats"})
		return
	}

	bc.publishSeatUpdate(ctx, pending.ShowtimeID, releasedSeatIDs, "AVAILABLE", nil)

	c.JSON(http.StatusOK, gin.H{"message": "Seats unblocked successfully"})
}

func (bc *BookingHandler) VerifyTicket(c *gin.Context) {
	ref := strings.TrimSpace(c.Param("ref"))
	if ref == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Ticket reference is required"})
		return
	}

	ticket, err := repository.VerifyTicket(c.Request.Context(), bc.DB, ref)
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

func generateUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func resolveTierPrice(tierPrices map[string]float64, seatType string, basePrice float64) float64 {
	if tierPrices != nil {
		if price, ok := tierPrices[seatType]; ok && price > 0 {
			return price
		}
	}
	return basePrice
}
