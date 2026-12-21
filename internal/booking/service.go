package booking

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// defining time for seat lock
const seatLockTTL = 10 * time.Minute

// ServiceError struct contains status message and error which will further be sent to handler
type ServiceError struct {
	Status  int
	Message string
	Err     error
}

// if some error comes this function will give theexact error
func (e *ServiceError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return "internal server error"
}

func (e *ServiceError) Unwrap() error {
	return e.Err
}

// our booking handler requires two things which are database and redis
// so we have created a bookingservice struct
type BookingService struct {
	DB  *pgxpool.Pool
	RDB *redis.Client
}

// seatupdateevent which will require thes fields
type seatUpdateEvent struct {
	ShowtimeID      string     `json:"showtime_id"`
	ShowtimeSeatIDs []string   `json:"showtime_seat_ids"`
	SeatIDs         []string   `json:"seat_ids"`
	Status          string     `json:"status"`
	LockedUntil     *time.Time `json:"locked_until,omitempty"`
}

func NewBookingService(db *pgxpool.Pool, rdb *redis.Client) *BookingService {
	return &BookingService{DB: db, RDB: rdb}
}

func (s *BookingService) publishSeatUpdate(ctx context.Context, showtimeID string,
	seatIDs []string, status string, lockedUntil *time.Time) {
	//if redis is null or showtime id is empty or length of seat ids is 0 then simple return
	if s.RDB == nil || showtimeID == "" || len(seatIDs) == 0 {
		return
	}
	//sending the updated data back to the server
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
	// the seats which is locked will be pushed to redis pub sub model
	//in redis pub sub we will store
	//showtime_id,showtime_seat_ids/seat_ids,status ("LOCKED", "BOOKED", or "AVAILABLE")
	//locked_until
	_ = s.RDB.Publish(ctx, "showtime:"+showtimeID, payload).Err()
}

// locking seats for user who selects it
// we will mark seat as locked inside redis pub sub
func (s *BookingService) LockSeats(ctx context.Context, userID,
	rawShowtimeID string, rawSeatIDs []string) (*Booking, error) {
	//Trims whitespace from each seat ID
	// and checks a seen map to reject empty
	// or duplicate seat IDs immediately with a 400 Bad Request
	seen := make(map[string]bool, len(rawSeatIDs))
	cleanSeatIDs := make([]string, 0, len(rawSeatIDs))
	for _, rawID := range rawSeatIDs {
		id := strings.TrimSpace(rawID)
		if id == "" || seen[id] {
			return nil, &ServiceError{Status: http.StatusBadRequest, Message: "Invalid or duplicate seat ID provided"}
		}
		seen[id] = true
		cleanSeatIDs = append(cleanSeatIDs, id)
	}
	showtimeID := strings.TrimSpace(rawShowtimeID)

	// 1. Fetch showtime pricing from DB
	// getshowtimepricing is a function of store.go
	// which have the query of sql
	ticketPrice, tierPrices, err := GetShowtimePricing(ctx, s.DB, showtimeID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, &ServiceError{Status: http.StatusNotFound, Message: "Showtime not found or inactive", Err: err}
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "22P02" {
			return nil, &ServiceError{Status: http.StatusBadRequest, Message: "Invalid showtime_id or seat ID format", Err: err}
		}
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to lock seats", Err: err}
	}

	// 2. Fetch requested seats and verify availability & calculate total amount
	seats, err := GetShowtimeSeatsForBooking(ctx, s.DB, showtimeID, cleanSeatIDs)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "22P02" {
			return nil, &ServiceError{Status: http.StatusBadRequest, Message: "Invalid showtime_id or seat ID format", Err: err}
		}
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to lock seats", Err: err}
	}

	if len(seats) != len(cleanSeatIDs) {
		return nil, &ServiceError{Status: http.StatusBadRequest, Message: "one or more seat IDs do not belong to this showtime"}
	}

	var totalAmount float64
	for _, seat := range seats {
		if seat.Status != "AVAILABLE" {
			return nil, &ServiceError{Status: http.StatusConflict, Message: ErrSeatsUnavailable.Error(), Err: ErrSeatsUnavailable}
		}
		totalAmount += resolveTierPrice(tierPrices, seat.SeatType, ticketPrice)
	}

	// 3. Atomically lock each seat in Redis for 10 minutes using SETNX (with rollback on conflict)
	//Creates an empty slice to keep track of every Redis lock key
	//that this request successfully acquires
	//Pre-allocating capacity with len(cleanSeatIDs)
	//avoids resizing the slice in memory as you append.
	acquiredKeys := make([]string, 0, len(cleanSeatIDs))
	//Loops through every seat the user selected
	for _, seatID := range cleanSeatIDs {
		//Builds a unique Redis key per seat for that showtime
		lockKey := fmt.Sprintf("seat_lock:%s:%s", showtimeID, seatID)
		//Calls Redis SETNX (Set if Not eXists)
		// with a 10-minute expiration (seatLockTTL) and stores userID as the value
		//acquired == true: Nobody else held this seat,
		// Redis just locked it for this user for 10 minutes
		//acquired == false: Someone else already locked this seat a split second earlier
		//if err then redis itselft has an error like timeout or connection lost
		acquired, err := SetSeatLock(ctx, s.RDB, lockKey, userID, seatLockTTL)

		if err != nil {
			_ = DeleteRedisKeys(ctx, s.RDB, acquiredKeys...)
			return nil, &ServiceError{Status: http.StatusInternalServerError,
				Message: "Failed to lock seats", Err: err}
		}
		if !acquired {
			_ = DeleteRedisKeys(ctx, s.RDB, acquiredKeys...)
			return nil, &ServiceError{Status: http.StatusConflict,
				Message: ErrSeatsUnavailable.Error(), Err: ErrSeatsUnavailable}
		}
		acquiredKeys = append(acquiredKeys, lockKey)
	}

	// 4. Create the PENDING booking session in Redis (zero DB writes until payment succeeds)
	now := time.Now()
	lockedUntil := now.Add(seatLockTTL)
	booking := &Booking{
		ID:              generateUUID(),
		UserID:          userID,
		ShowtimeID:      showtimeID,
		ShowtimeSeatIDs: cleanSeatIDs,
		TotalAmount:     totalAmount,
		Status:          "PENDING",
		LockedUntil:     lockedUntil,
		CreatedAt:       now,
	}

	cacheData := PendingBookingCache{
		ID:              booking.ID,
		UserID:          userID,
		ShowtimeID:      showtimeID,
		ShowtimeSeatIDs: cleanSeatIDs,
		TotalAmount:     totalAmount,
		LockedUntil:     lockedUntil,
		CreatedAt:       now,
	}

	pendingKey := fmt.Sprintf("pending_booking:%s", booking.ID)
	if err := SavePendingBooking(ctx, s.RDB, pendingKey, cacheData, seatLockTTL); err != nil {
		_ = DeleteRedisKeys(ctx, s.RDB, acquiredKeys...)
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to lock seats", Err: err}
	}

	// Broadcast LOCKED status over SSE
	s.publishSeatUpdate(ctx, booking.ShowtimeID, cleanSeatIDs, "LOCKED", &booking.LockedUntil)

	return booking, nil
}

func (s *BookingService) ConfirmBooking(ctx context.Context, userID, bookingID, rawPaymentMethod, rawPaymentRef string) (*Booking, error) {
	//for confirm booking we just need two parameters
	//paymentmethod and payment ref
	paymentMethod := strings.TrimSpace(rawPaymentMethod)
	paymentRef := strings.TrimSpace(rawPaymentRef)

	// 1. Fetch pending booking from Redis
	//Looks up pending_booking:<bookingID> in Redis (the session created during LockSeats).

	pendingKey := fmt.Sprintf("pending_booking:%s", bookingID)
	pending, err := GetPendingBooking(ctx, s.RDB, pendingKey)
	if err != nil {
		if errors.Is(err, ErrBookingInvalid) {
			return nil, &ServiceError{Status: http.StatusBadRequest, Message: err.Error(), Err: err}
		}
		if errors.Is(err, ErrLockExpired) {
			return nil, &ServiceError{Status: http.StatusConflict, Message: err.Error(), Err: err}
		}
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to confirm booking", Err: err}
	}
	//Checks pending.UserID != userID so one user
	// cannot confirm another user's pending booking
	if pending.UserID != userID {
		return nil, &ServiceError{Status: http.StatusBadRequest, Message: ErrBookingInvalid.Error(), Err: ErrBookingInvalid}
	}

	// 2. Verify all seat locks still belong to this user(inside redis)
	//Double-checks every seat_lock:<showtimeID>:<seatID>
	//  key in Redis before touching the database.
	// If any lock expired or belongs to a different user,
	//  it stops immediately and returns 409 Conflict
	//here lockkeys slice is build so if a user confirm its seat
	// that keys should be deleted from redis after db write succeds
	lockKeys := make([]string, len(pending.ShowtimeSeatIDs))
	for i, seatID := range pending.ShowtimeSeatIDs {
		lockKeys[i] = fmt.Sprintf("seat_lock:%s:%s", pending.ShowtimeID, seatID)
		ownerID, err := GetSeatLockOwner(ctx, s.RDB, lockKeys[i])
		if err != nil || ownerID != userID {
			return nil, &ServiceError{Status: http.StatusConflict, Message: ErrLockExpired.Error(), Err: ErrLockExpired}
		}
	}

	// 3. Persist booking and mark seats BOOKED in PostgreSQL transaction
	//now we will updte the query inside our database

	booking := &Booking{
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
	//now we write our query inside our database
	if err := InsertConfirmedBookingTx(ctx, s.DB, booking,
		pending.ShowtimeSeatIDs, paymentMethod, paymentRef); err != nil {
		if errors.Is(err, ErrSeatsUnavailable) {
			return nil, &ServiceError{Status: http.StatusConflict, Message: err.Error(), Err: err}
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "22P02" {
			return nil, &ServiceError{Status: http.StatusBadRequest, Message: "Invalid booking ID format", Err: err}
		}
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to confirm booking", Err: err}
	}

	// 4. Clean up Redis keys
	//deleting the keys from redis as we have updated the seat
	keysToDelete := append(lockKeys, pendingKey)
	_ = DeleteRedisKeys(ctx, s.RDB, keysToDelete...)

	// Broadcast BOOKED status over SSE
	s.publishSeatUpdate(ctx, booking.ShowtimeID, booking.ShowtimeSeatIDs, "BOOKED", nil)

	return booking, nil
}

func (s *BookingService) GetMyBookings(ctx context.Context, userID string) ([]UserBookingView, error) {
	bookings, err := GetUserBookings(ctx, s.DB, userID)
	if err != nil {
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to fetch bookings", Err: err}
	}
	return bookings, nil
}

// if a user wants to cancel the existing booking then this function runs
func (s *BookingService) CancelBooking(ctx context.Context, bookingID, userID string) error {
	if bookingID == "" {
		return &ServiceError{Status: http.StatusBadRequest, Message: "Booking ID is required"}
	}

	showtimeID, releasedSeatIDs, err := CancelBookingTx(ctx, s.DB, bookingID, userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return &ServiceError{Status: http.StatusNotFound, Message: "Booking not found or already cancelled", Err: err}
		}
		return &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to cancel booking", Err: err}
	}

	s.publishSeatUpdate(ctx, showtimeID, releasedSeatIDs, "AVAILABLE", nil)
	return nil
}

// for pending seats locked only in redis
// it verifies the user owns the lock
// deletes the seat_lock:...
//
//	and pending_booking:... keys immediately,
//
// and broadcasts AVAILABLE so others can grab the seats without waiting
func (s *BookingService) ReleaseBooking(ctx context.Context, bookingID, userID string) (string, error) {
	if s.RDB == nil {
		return "Seats unblocked successfully", nil
	}

	pendingKey := fmt.Sprintf("pending_booking:%s", bookingID)
	pending, err := GetPendingBooking(ctx, s.RDB, pendingKey)
	if err != nil {
		if errors.Is(err, ErrLockExpired) {
			return "Seats already released", nil
		}
		return "", &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to release seats", Err: err}
	}

	if pending.UserID != userID {
		return "", &ServiceError{Status: http.StatusForbidden, Message: ErrBookingInvalid.Error(), Err: ErrBookingInvalid}
	}

	keysToDelete := make([]string, 0, len(pending.ShowtimeSeatIDs)+1)
	releasedSeatIDs := make([]string, 0, len(pending.ShowtimeSeatIDs))
	for _, seatID := range pending.ShowtimeSeatIDs {
		lockKey := fmt.Sprintf("seat_lock:%s:%s", pending.ShowtimeID, seatID)
		ownerID, err := GetSeatLockOwner(ctx, s.RDB, lockKey)
		if err == nil && ownerID == userID {
			keysToDelete = append(keysToDelete, lockKey)
			releasedSeatIDs = append(releasedSeatIDs, seatID)
		}
	}
	keysToDelete = append(keysToDelete, pendingKey)

	if err := DeleteRedisKeys(ctx, s.RDB, keysToDelete...); err != nil {
		return "", &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to release seats", Err: err}
	}

	s.publishSeatUpdate(ctx, pending.ShowtimeID, releasedSeatIDs, "AVAILABLE", nil)

	return "Seats unblocked successfully", nil
}

func (s *BookingService) VerifyTicket(ctx context.Context, rawRef string) (*VerifiedTicket, error) {
	ref := strings.TrimSpace(rawRef)
	if ref == "" {
		return nil, &ServiceError{Status: http.StatusBadRequest, Message: "Ticket reference is required"}
	}

	ticket, err := VerifyTicket(ctx, s.DB, ref)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, &ServiceError{Status: http.StatusNotFound, Message: "Ticket not found", Err: err}
		}
		return nil, &ServiceError{Status: http.StatusInternalServerError, Message: "Failed to verify ticket", Err: err}
	}

	return ticket, nil
}

// generateUUID() uses crypto/rand to generate a
//
//	cryptographically random RFC 4122 UUIDv4 in Go memory
//
// while skipping PostgreSQL writes during the hold phase.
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
