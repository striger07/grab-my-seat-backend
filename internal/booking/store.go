package booking

import (
	"context"
	"encoding/json"
	"errors"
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

// GetShowtimePricing fetches the base ticket price and any seat-tier prices
func GetShowtimePricing(ctx context.Context,
	db *pgxpool.Pool, showtimeID string) (float64, map[string]float64, error) {
	var ticketPrice float64
	var tierBytes []byte
	//status = 'ACTIVE' AND start_time > NOW()
	// ensures you can't lock or buy tickets
	// for a cancelled showtime or a show that has already started.
	err := db.QueryRow(ctx, `
		SELECT price, COALESCE(tier_prices, '{}'::jsonb)
		FROM showtimes
		WHERE id = $1 AND status = 'ACTIVE' AND start_time > NOW()
	`, showtimeID).Scan(&ticketPrice, &tierBytes)
	if err != nil {
		return 0, nil, err
	}
	//converts json to go format
	tierPrices := map[string]float64{}
	if len(tierBytes) > 0 {
		_ = json.Unmarshal(tierBytes, &tierPrices)
	}
	return ticketPrice, tierPrices, nil
}

// GetShowtimeSeatsForBooking fetches the status
// (e.g., AVAILABLE, BOOKED) and seat tier (e.g., BASIC, PRIME, RECLINER)
func GetShowtimeSeatsForBooking(ctx context.Context, db *pgxpool.Pool,
	showtimeID string, seatIDs []string) ([]SeatCheckRow, error) {
	//showtime_seats holds the live booking status for that showtime
	//Joining seats gives you the seat_type
	rows, err := db.Query(ctx, `
		SELECT ss.id, ss.status, s.seat_type
		FROM showtime_seats ss
		JOIN seats s ON ss.seat_id = s.id
		WHERE ss.showtime_id = $1 AND ss.id = ANY($2)
	`, showtimeID, seatIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	// now fetching the rows come
	//here we fetch every row
	var result []SeatCheckRow
	for rows.Next() {
		var r SeatCheckRow
		if err := rows.Scan(&r.ID, &r.Status, &r.SeatType); err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, rows.Err()
}

// setting lock for a seat
func SetSeatLock(ctx context.Context, rdb *redis.Client,
	key, userID string, ttl time.Duration) (bool, error) {
	//here we use SETNX
	return rdb.SetNX(ctx, key, userID, ttl).Result()
}

// getting owner of that seat
func GetSeatLockOwner(ctx context.Context, rdb *redis.Client, key string) (string, error) {
	return rdb.Get(ctx, key).Result()
}

// deleting the redis keys
func DeleteRedisKeys(ctx context.Context, rdb *redis.Client, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	return rdb.Del(ctx, keys...).Err()
}

// SavePendingBooking stores the pending booking session in Redis with a TTL.
func SavePendingBooking(ctx context.Context, rdb *redis.Client,
	key string, data PendingBookingCache, ttl time.Duration) error {
	payloadBytes, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return rdb.Set(ctx, key, payloadBytes, ttl).Err()
}

// fetching the pending bookings
func GetPendingBooking(ctx context.Context, rdb *redis.Client, key string) (*PendingBookingCache, error) {
	//getting the details of a pending booking
	//through rdb.get
	rawPending, err := rdb.Get(ctx, key).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return nil, ErrLockExpired
		}
		return nil, err
	}
	// pending booking cache stores the details of a pending booking
	//json.Unmarshal converts JSON bytes -> Go struct
	var pending PendingBookingCache
	if err := json.Unmarshal([]byte(rawPending), &pending); err != nil {
		return nil, ErrBookingInvalid
	}
	return &pending, nil
}

// InsertConfirmedBookingTx atomically creates
// the permanent CONFIRMED booking row and marks the
// selected seats as BOOKED inside a single PostgreSQL transaction
func InsertConfirmedBookingTx(ctx context.Context, db *pgxpool.Pool,
	booking *Booking, seatIDs []string, paymentMethod, paymentRef string) error {
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	err = tx.QueryRow(ctx, `
		INSERT INTO bookings (id, user_id, showtime_id, total_amount,
		status, payment_method, payment_ref, created_at)
		VALUES ($1, $2, $3, $4, 'CONFIRMED', $5, $6, $7)
		RETURNING status, payment_method, payment_ref
	`, booking.ID, booking.UserID, booking.ShowtimeID, booking.TotalAmount, paymentMethod, paymentRef, booking.CreatedAt).
		Scan(&booking.Status, &booking.PaymentMethod, &booking.PaymentRef)
	if err != nil {
		return err
	}

	tag, err := tx.Exec(ctx, `
		UPDATE showtime_seats
		SET status = 'BOOKED', booking_id = $1
		WHERE showtime_id = $2 AND id = ANY($3) AND status = 'AVAILABLE'
	`, booking.ID, booking.ShowtimeID, seatIDs)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != int64(len(seatIDs)) {
		return ErrSeatsUnavailable
	}
	return tx.Commit(ctx)
}

func GetUserBookings(ctx context.Context,
	db *pgxpool.Pool, userID string) ([]UserBookingView, error) {
	// Joining all 8 tables to build the user's booking history
	// that will be further sent to the user
	//joins (showtimes->movies,screens->theater)
	//left join for showtimes_seats and seats are important here
	// When a user cancels a ticket (CancelBooking)
	// showtime_seats.booking_id is reset to NULL
	//  so those seats can be booked by someone else.
	//  If this used an INNER JOIN,
	// canceled bookings would disappear
	// from the user's history—LEFT JOIN keeps the canceled booking record visible.
	rows, err := db.Query(ctx, `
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
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	bookings := []UserBookingView{}
	for rows.Next() {
		var item UserBookingView
		if err := rows.Scan(
			&item.BookingID, &item.Status, &item.TotalAmount,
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

func CancelBookingTx(ctx context.Context, db *pgxpool.Pool, bookingID, userID string) (string, []string, error) {
	tx, err := db.Begin(ctx)
	if err != nil {
		return "", nil, err
	}
	defer tx.Rollback(ctx)

	// b.id = $1 AND b.user_id = $2: Ensures a user can only cancel their own booking.
	// UPPER(b.status) != 'CANCELLED': Prevents double cancellation of the
	// same booking.
	tag, err := tx.Exec(ctx, `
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
	rows, err := tx.Query(ctx, `
		UPDATE showtime_seats
		SET status = 'AVAILABLE', booking_id = NULL, locked_by = NULL, locked_until = NULL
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

	if err := tx.Commit(ctx); err != nil {
		return "", nil, err
	}
	return showtimeID, releasedSeatIDs, nil
}

func VerifyTicket(ctx context.Context, db *pgxpool.Pool, ref string) (*VerifiedTicket, error) {
	var ticket VerifiedTicket
	err := db.QueryRow(ctx, `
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
	`, ref).Scan(
		&ticket.BookingID, &ticket.PaymentRef, &ticket.PaymentMethod,
		&ticket.Status, &ticket.TotalAmount, &ticket.MovieTitle,
		&ticket.PosterURL, &ticket.Language, &ticket.Format,
		&ticket.TheaterName, &ticket.CityName, &ticket.ScreenName,
		&ticket.StartTime, &ticket.Seats,
	)
	if err != nil {
		return nil, err
	}
	return &ticket, nil
}
