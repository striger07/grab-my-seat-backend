package models

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// defining standard errors so we can use it again and again in this file
var (
	ErrSeatsUnavailable = errors.New("one or more selected seats are no longer available")
	ErrLockExpired      = errors.New("seat lock has expired, please select seats again")
	ErrBookingInvalid   = errors.New("booking not found or cannot be confirmed")
)

type Booking struct {
	ID              string    `json:"id"`
	UserID          string    `json:"user_id"`
	ShowtimeID      string    `json:"showtime_id"`
	ShowtimeSeatIDs []string  `json:"showtime_seat_ids,omitempty"`
	TotalAmount     float64   `json:"total_amount"`
	Status          string    `json:"status"`
	PaymentMethod   *string   `json:"payment_method,omitempty"`
	PaymentRef      *string   `json:"payment_ref,omitempty"`
	LockedUntil     time.Time `json:"locked_until,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
}

// userbooking view is the struct for combining columns from 7 tables
// so the frontend receives everything to render a ticket to user
// it has values from different tables
type UserBookingView struct {
	BookingID     string    `json:"booking_id"`
	Status        string    `json:"status"`
	TotalAmount   float64   `json:"total_amount"`
	PaymentMethod *string   `json:"payment_method,omitempty"`
	PaymentRef    *string   `json:"payment_ref,omitempty"`
	BookedAt      time.Time `json:"booked_at"`
	MovieTitle    string    `json:"movie_title"`
	PosterURL     string    `json:"poster_url"`
	StartTime     time.Time `json:"start_time"`
	Language      string    `json:"language"`
	Format        string    `json:"format"`
	TheaterName   string    `json:"theater_name"`
	CityName      string    `json:"city_name"`
	ScreenName    string    `json:"screen_name"`
	Seats         string    `json:"seats"`
}

// pendingBookingCache holds temporary reservation details in Redis for 10 minutes
// so PostgreSQL is never touched unless payment actually succeeds
type pendingBookingCache struct {
	ID              string    `json:"id"`
	UserID          string    `json:"user_id"`
	ShowtimeID      string    `json:"showtime_id"`
	ShowtimeSeatIDs []string  `json:"showtime_seat_ids"`
	TotalAmount     float64   `json:"total_amount"`
	LockedUntil     time.Time `json:"locked_until"`
	CreatedAt       time.Time `json:"created_at"`
}
type VerifiedTicket struct {
	BookingID     string    `json:"booking_id"`
	PaymentRef    string    `json:"payment_ref"`
	PaymentMethod string    `json:"payment_method"`
	Status        string    `json:"status"`
	TotalAmount   float64   `json:"total_amount"`
	MovieTitle    string    `json:"movie_title"`
	PosterURL     string    `json:"poster_url"`
	Language      string    `json:"language"`
	Format        string    `json:"format"`
	TheaterName   string    `json:"theater_name"`
	CityName      string    `json:"city_name"`
	ScreenName    string    `json:"screen_name"`
	StartTime     time.Time `json:"start_time"`
	Seats         string    `json:"seats"`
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
func LockSeatsAndCreateBooking(c context.Context, db *pgxpool.Pool,
	rdb *redis.Client, userID string,
	showtimeID string, showtimeSeatIDs []string) (*Booking, error) {
	// 1. Verify showtime is active and grab the flat ticket price from backend
	//we verify the price from backend
	//so that if a user tries to manipulate the price from frontend,
	//  it will be rejected
	var ticketPrice float64
	var tierBytes []byte
	err := db.QueryRow(c, `SELECT price, COALESCE(tier_prices, '{}'::jsonb) FROM showtimes WHERE id = $1 
	AND status = 'ACTIVE' AND start_time > NOW()`, showtimeID).Scan(&ticketPrice, &tierBytes)
	if err != nil {
		return nil, err
	}
	//converting the tier prices from jsonb to map[string]float64
	tierPrices := map[string]float64{}
	if len(tierBytes) > 0 {
		_ = json.Unmarshal(tierBytes, &tierPrices)
	}

	// 2. Verify all requested seats belong to this showtime
	// and are not permanently BOOKED in PostgreSQL
	//id = ANY($2) converts Go's []string slice into a Postgres array
	checkQuery := `
		SELECT ss.id, ss.status, s.seat_type
		FROM showtime_seats ss
		JOIN seats s ON ss.seat_id = s.id
		WHERE ss.showtime_id = $1 AND ss.id = ANY($2)
	`
	rows, err := db.Query(c, checkQuery, showtimeID, showtimeSeatIDs)
	if err != nil {
		return nil, err
	}

	validCount := 0
	var totalAmount float64
	//inside our loop we are reading one row at a time
	for rows.Next() {
		var id, status, seatType string
		if err := rows.Scan(&id, &status, &seatType); err != nil {
			rows.Close()
			return nil, err
		}
		// 1. seat is permanently booked in PostgreSQL -> reject immediately
		if status != "AVAILABLE" {
			rows.Close()
			return nil, ErrSeatsUnavailable
		}
		//it means that seat is not booked in Postgres and we can add it to our validcount
		validCount++
		totalAmount += resolveTierPrice(tierPrices, seatType, ticketPrice)
	}

	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// if validcount is not equal to the counts of IDs user provided
	// its request will be rejected
	if validCount != len(showtimeSeatIDs) {
		return nil, fmt.Errorf("one or more seat IDs do not belong to this showtime")
	}

	// 3. Atomically lock each seat in Redis
	//  for 10 minutes using SetNX (Set if Not Exists)
	//Because Redis is single-threaded for command execution,
	// SETNX ("Set if Not Exists") guarantees only one concurrent request can claim a seat.
	// PostgreSQL is NOT updated here
	//  Redis handles temporary locks and auto-expires after 10 mins
	lockTTL := 10 * time.Minute
	acquiredKeys := make([]string, 0, len(showtimeSeatIDs))

	for _, seatID := range showtimeSeatIDs {
		lockKey := fmt.Sprintf("seat_lock:%s:%s", showtimeID, seatID)
		//setnx returns true if the key was set, false if it already exists
		acquired, err := rdb.SetNX(c, lockKey, userID, lockTTL).Result()
		if err != nil {
			if len(acquiredKeys) > 0 {
				rdb.Del(c, acquiredKeys...)
			}
			return nil, err
		}
		// If another user already holds this Redis lock,
		//  roll back any keys locked so far in this loop
		if !acquired {
			if len(acquiredKeys) > 0 {
				rdb.Del(c, acquiredKeys...)
			}
			return nil, ErrSeatsUnavailable
		}
		acquiredKeys = append(acquiredKeys, lockKey)
	}

	// 4. Create the PENDING booking session in Redis (not in PostgreSQL yet)
	// now := time.Now() and lockedUntil := now.Add(lockTTL) set the exact
	// 10-minute deadline that React uses for the checkout countdown timer.
	now := time.Now()
	lockedUntil := now.Add(lockTTL)

	booking := &Booking{
		// Normally PostgreSQL generates UUIDs automatically on INSERT
		// so because we are skipping PostgreSQL until payment succeeds,
		// Go generates a temporary booking.ID in memory.
		ID:              generateUUID(),
		UserID:          userID,
		ShowtimeID:      showtimeID,
		ShowtimeSeatIDs: showtimeSeatIDs,
		TotalAmount:     totalAmount,
		Status:          "PENDING",
		LockedUntil:     lockedUntil,
		CreatedAt:       now,
	}

	cacheData := pendingBookingCache{
		ID:              booking.ID,
		UserID:          userID,
		ShowtimeID:      showtimeID,
		ShowtimeSeatIDs: showtimeSeatIDs,
		TotalAmount:     totalAmount,
		LockedUntil:     lockedUntil,
		CreatedAt:       now,
	}
	//convert to json and save in redis
	//cause redis only understands key value things
	payloadBytes, err := json.Marshal(cacheData)
	if err != nil {
		rdb.Del(c, acquiredKeys...)
		return nil, err
	}
	// pending key Builds the lookup key name
	// so ConfirmBooking and ReleasePendingBooking can fetch this exact checkout
	//  session later using just the booking.ID from the URL
	pendingKey := fmt.Sprintf("pending_booking:%s", booking.ID)
	//rdb.Set-Saves the JSON bytes in Redis under pendingKey
	//with the exact same 10-minute expiration
	if err := rdb.Set(c, pendingKey, payloadBytes, lockTTL).Err(); err != nil {
		//if err is there delete that key from redis
		rdb.Del(c, acquiredKeys...)
		return nil, err
	}

	return booking, nil
}
func ConfirmBooking(c context.Context, db *pgxpool.Pool, rdb *redis.Client,
	bookingID string, userID string, paymentMethod string,
	paymentRef string) (*Booking, error) {
	// 1. Fetch the pending booking from Redis and verify it hasn't expired
	pendingKey := fmt.Sprintf("pending_booking:%s", bookingID)
	// rdb.get Looks up pending_booking
	rawPending, err := rdb.Get(c, pendingKey).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			//if redis key is not found, it means the lock has expired
			return nil, ErrLockExpired
		}
		return nil, err
	}
	//now we move the json data from redis to our struct pendingBookingCache
	var pending pendingBookingCache
	if err := json.Unmarshal([]byte(rawPending), &pending); err != nil {
		return nil, ErrBookingInvalid
	}
	//ensuring that if that user really owns that bookingid or not
	if pending.UserID != userID {
		return nil, ErrBookingInvalid
	}

	// 2. Verify every seat lock in Redis still exists and belongs to this user
	//Even though the booking exists in Redis,
	// another user might have claimed those seats if the 10-minute timer ran out.
	lockKeys := make([]string, len(pending.ShowtimeSeatIDs))
	for i, seatID := range pending.ShowtimeSeatIDs {
		lockKeys[i] = fmt.Sprintf("seat_lock:%s:%s", pending.ShowtimeID, seatID)
		ownerID, err := rdb.Get(c, lockKeys[i]).Result()
		if err != nil || ownerID != userID {
			return nil, ErrLockExpired
		}
	}

	// 3. Now that payment succeeded,
	//  open a PostgreSQL transaction to permanently save the booking
	tx, err := db.Begin(c)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(c)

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

	// Insert the confirmed booking row directly into PostgreSQL
	insertConfirmedQuery := `
		INSERT INTO bookings (id, user_id, showtime_id,
		total_amount, status, payment_method, payment_ref, created_at)
		VALUES ($1, $2, $3, $4, 'CONFIRMED', $5, $6, $7)
		RETURNING status, payment_method, payment_ref
	`
	err = tx.QueryRow(
		c, insertConfirmedQuery,
		booking.ID, booking.UserID, booking.ShowtimeID, booking.TotalAmount,
		paymentMethod, paymentRef, booking.CreatedAt,
	).Scan(&booking.Status, &booking.PaymentMethod, &booking.PaymentRef)
	if err != nil {
		return nil, err
	}

	// Permanently mark seats as BOOKED in PostgreSQL
	// here we are marking status of that seats as booked
	tag, err := tx.Exec(
		c,
		`UPDATE showtime_seats SET status = 'BOOKED', 
		booking_id = $1 WHERE showtime_id = $2 AND id = ANY($3) 
		AND status = 'AVAILABLE'`,
		booking.ID, pending.ShowtimeID, pending.ShowtimeSeatIDs,
	)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() != int64(len(pending.ShowtimeSeatIDs)) {
		return nil, ErrSeatsUnavailable
	}

	//now tx.Commit guaratees showtime_seats as booked and bookings as confirmed
	// if anything fails tx.rollback that is written in start will
	// undo all the changes
	if err := tx.Commit(c); err != nil {
		return nil, err
	}

	// 4. Clean up temporary Redis lock and pending booking keys
	keysToDelete := append(lockKeys, pendingKey)
	rdb.Del(c, keysToDelete...)

	return booking, nil
}

func GetUserBookings(c context.Context, db *pgxpool.Pool, userID string) ([]UserBookingView, error) {
	//here we are integrating all the details from the 7 tables
	// that will be further sent to the user
	//joins (showtimes->movies,screens->theater)
	//left join for showtimes_seats and seats are important here
	// When a user cancels a ticket (CancelBooking)
	// showtime_seats.booking_id is reset to NULL
	//  so those seats can be booked by someone else.
	//  If this used an INNER JOIN,
	// canceled bookings would disappear
	// from the user's history—LEFT JOIN keeps the canceled booking record visible.
	query := `
		SELECT
			b.id AS booking_id,
			b.status,
			b.total_amount,
			b.payment_method,
			b.payment_ref,
			b.created_at AS booked_at,
			m.title AS movie_title,
			m.poster_url,
			st.start_time,
			st.language,
			st.format,
			t.name AS theater_name,
			ci.name AS city_name,
			sc.name AS screen_name,
			COALESCE(STRING_AGG(s.row_label || s.seat_number::text, ', ' ORDER BY s.row_label, s.seat_number), '') AS seats
		FROM bookings b
		JOIN showtimes st ON b.showtime_id = st.id
		JOIN movies m ON st.movie_id = m.id
		JOIN screens sc ON st.screen_id = sc.id
		JOIN theaters t ON sc.theater_id = t.id
		JOIN cities ci ON t.city_id = ci.id
		LEFT JOIN showtime_seats ss ON ss.booking_id = b.id
		LEFT JOIN seats s ON ss.seat_id = s.id
		WHERE b.user_id = $1
		GROUP BY b.id, m.title, m.poster_url, st.start_time, st.language, st.format, t.name, ci.name, sc.name
		ORDER BY b.created_at DESC
	`
	rows, err := db.Query(c, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	bookings := []UserBookingView{}
	for rows.Next() {
		var item UserBookingView
		if err := rows.Scan(&item.BookingID, &item.Status, &item.TotalAmount,
			&item.PaymentMethod, &item.PaymentRef, &item.BookedAt,
			&item.MovieTitle, &item.PosterURL, &item.StartTime, &item.Language,
			&item.Format, &item.TheaterName, &item.CityName, &item.ScreenName, &item.Seats,
		); err != nil {
			return nil, err
		}
		bookings = append(bookings, item)
	}
	return bookings, rows.Err()
}

// cancel booking
func CancelBooking(c context.Context, db *pgxpool.Pool,
	bookingID, userID string) (string, []string, error) {
	// Start a PostgreSQL transaction to cancel the booking and free up seats
	tx, err := db.Begin(c)
	if err != nil {
		return "", nil, err
	}
	defer tx.Rollback(c)
	// b.id = $1 AND b.user_id = $2: Ensures a user can only cancel their own booking.
	// UPPER(b.status) != 'CANCELLED': Prevents double cancellation of the
	// same booking.
	tag, err := tx.Exec(c, `
		UPDATE bookings b
		SET status = 'CANCELLED'
		FROM showtimes st
		WHERE b.showtime_id = st.id
		  AND b.id = $1
		  AND b.user_id = $2
		  AND UPPER(b.status) != 'CANCELLED'
		  AND st.start_time > NOW() + INTERVAL '10 minutes'
	`, bookingID, userID)
	if err != nil {
		return "", nil, err
	}
	if tag.RowsAffected() == 0 {
		return "", nil, pgx.ErrNoRows
	}
	// Reset the status of all seats associated with this booking to AVAILABLE
	rows, err := tx.Query(c, `
		UPDATE showtime_seats
		SET status = 'AVAILABLE',
		    booking_id = NULL,
		    locked_by = NULL,
		    locked_until = NULL
		WHERE booking_id = $1
		RETURNING showtime_id::text, id::text
	`, bookingID)
	if err != nil {
		return "", nil, err
	}

	var showtimeID string
	var releasedSeatIDs []string
	for rows.Next() {
		var stID, seatID string
		if err := rows.Scan(&stID, &seatID); err != nil {
			rows.Close()
			return "", nil, err
		}
		showtimeID = stID
		releasedSeatIDs = append(releasedSeatIDs, seatID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", nil, err
	}

	if err := tx.Commit(c); err != nil {
		return "", nil, err
	}
	return showtimeID, releasedSeatIDs, nil
}

// this function is necessary because if a user has locked the seats
// and have closed the browser or tab, then those seats will be locked for 10 minutes
// and no one will be able to book those seats, so we need to release those seats
func ReleasePendingBooking(c context.Context, db *pgxpool.Pool, rdb *redis.Client, bookingID, userID string, seatIDs []string) (string, []string, error) {
	if rdb == nil {
		return "", nil, nil
	}
	// Fetch the pending booking from Redis and verify it belongs to this user

	pendingKey := fmt.Sprintf("pending_booking:%s", bookingID)
	// rdb.get Looks up pending_booking
	// if redis key is not found, it means the lock has expired
	// so we return pgx.ErrNoRows to indicate that the booking is no longer valid
	rawPending, err := rdb.Get(c, pendingKey).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return "", nil, pgx.ErrNoRows
		}
		return "", nil, err
	}
	//converting the json data from redis to our struct pendingBookingCache
	// so that we can access the fields of the struct
	var pending pendingBookingCache
	if err := json.Unmarshal([]byte(rawPending), &pending); err != nil {
		return "", nil, err
	}
	if pending.UserID != userID {
		return "", nil, ErrBookingInvalid
	}
	// Delete the Redis locks for the seats and the pending booking key
	// We only delete the locks that belong to this user
	// This ensures that if another user has already locked or booked the same seats,
	// we don't accidentally release their locks.
	keysToDelete := make([]string, 0, len(pending.ShowtimeSeatIDs)+1)
	releasedSeatIDs := make([]string, 0, len(pending.ShowtimeSeatIDs))
	for _, seatID := range pending.ShowtimeSeatIDs {
		lockKey := fmt.Sprintf("seat_lock:%s:%s", pending.ShowtimeID, seatID)
		ownerID, err := rdb.Get(c, lockKey).Result()
		if err == nil && ownerID == userID {
			keysToDelete = append(keysToDelete, lockKey)
			releasedSeatIDs = append(releasedSeatIDs, seatID)
		}
	}
	keysToDelete = append(keysToDelete, pendingKey)

	if err := rdb.Del(c, keysToDelete...).Err(); err != nil {
		return "", nil, err
	}
	return pending.ShowtimeID, releasedSeatIDs, nil
}

func VerifyTicket(c context.Context, db *pgxpool.Pool, ref string) (*VerifiedTicket, error) {
	var ticket VerifiedTicket

	query := `
		SELECT
			b.id::text AS booking_id,
			COALESCE(b.payment_ref, '') AS payment_ref,
			COALESCE(b.payment_method, '') AS payment_method,
			b.status,
			b.total_amount,
			m.title AS movie_title,
			COALESCE(m.poster_url, '') AS poster_url,
			COALESCE(st.language, '') AS language,
			COALESCE(st.format, '') AS format,
			t.name AS theater_name,
			COALESCE(ci.name, '') AS city_name,
			sc.name AS screen_name,
			st.start_time,
			COALESCE(
				NULLIF(STRING_AGG(s.row_label || s.seat_number::text, ', ' ORDER BY s.row_label, s.seat_number), ''),
				'Reserved'
			) AS seats
		FROM bookings b
		JOIN showtimes st ON b.showtime_id = st.id
		JOIN movies m ON st.movie_id = m.id
		JOIN screens sc ON st.screen_id = sc.id
		JOIN theaters t ON sc.theater_id = t.id
		LEFT JOIN cities ci ON t.city_id = ci.id
		LEFT JOIN showtime_seats ss ON ss.booking_id = b.id
		LEFT JOIN seats s ON ss.seat_id = s.id
		WHERE b.payment_ref = $1 OR b.id::text = $1
		GROUP BY b.id, b.payment_ref, b.payment_method, b.status, b.total_amount,
		         m.title, m.poster_url, st.language, st.format, t.name, ci.name, sc.name, st.start_time
		LIMIT 1
	`

	err := db.QueryRow(c, query, ref).Scan(
		&ticket.BookingID,
		&ticket.PaymentRef,
		&ticket.PaymentMethod,
		&ticket.Status,
		&ticket.TotalAmount,
		&ticket.MovieTitle,
		&ticket.PosterURL,
		&ticket.Language,
		&ticket.Format,
		&ticket.TheaterName,
		&ticket.CityName,
		&ticket.ScreenName,
		&ticket.StartTime,
		&ticket.Seats,
	)
	if err != nil {
		return nil, err
	}

	return &ticket, nil
}
