package models

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)
// IST timezone is used for all showtime calculations and display
var istLocation = time.FixedZone("IST", 5*60*60+30*60)

func toIST(t time.Time) time.Time {
	if t.IsZero() {
		return t
	}
	return t.In(istLocation)
}

type ShowTime struct {
	ID         string             `json:"id"`
	MovieID    string             `json:"movie_id"`
	ScreenID   string             `json:"screen_id"`
	StartTime  time.Time          `json:"start_time"`
	EndTime    time.Time          `json:"end_time"` //non overlapping showtimes are enforced in the database
	Language   string             `json:"language"`
	Format     string             `json:"format"`
	Price      float64            `json:"price"`
	TierPrices map[string]float64 `json:"tier_prices"`
	Status     string             `json:"status"`
}

type ShowtimeWithVenue struct {
	ID          string             `json:"id"`
	MovieID     string             `json:"movie_id"`
	MovieTitle  string             `json:"movie_title,omitempty"`
	ScreenID    string             `json:"screen_id"`
	ScreenName  string             `json:"screen_name"`
	TheaterID   string             `json:"theater_id"`
	TheaterName string             `json:"theater_name"`
	Address     string             `json:"address"`
	StartTime   time.Time          `json:"start_time"`
	EndTime     time.Time          `json:"end_time"`
	Language    string             `json:"language"`
	Format      string             `json:"format"`
	Price       float64            `json:"price"`
	TierPrices  map[string]float64 `json:"tier_prices"`
	Status      string             `json:"status"`
}

type ShowtimeSeatView struct {
	ShowtimeSeatID string  `json:"showtime_seat_id"`
	SeatID         string  `json:"seat_id"`
	RowLabel       string  `json:"row_label"`
	SeatNumber     int     `json:"seat_number"`
	SeatType       string  `json:"seat_type"`
	Price          float64 `json:"price"`
	Status         string  `json:"status"`
}
//resolveTierPrice figures out the exact ticket price 
// for a single seat based on its category 
// (BASIC, PRIME, RECLINER, etc.) while safely
//  falling back to the showtime's base price if no matching tier price exists.
//tierPrices is a map of seat category names (normalized to uppercase) to their respective prices.
// seatType: the seat's category from the seats table
// fallbackPrice: the showtime's base st.price (used if the tier isn't found).
func resolveTierPrice(tierPrices map[string]float64, seatType string, fallbackPrice float64) float64 {
	if len(tierPrices) > 0 {
		upper := strings.ToUpper(strings.TrimSpace(seatType))
		//Checks if the exact uppercase key (like "PRIME") 
		// exists in tierPrices (ok == true) 
		// and has a valid positive price (p > 0)
		//  If so, it returns p immediately
		if p, ok := tierPrices[upper]; ok && p > 0 {
			return p
		}
		//Case-insensitive fallback loop: If the fast path 
		// didn't match (for instance, if older data
		//  in the database was saved as "Prime" or "recliner "
		//  instead of "PRIME"), it loops through every key-value pair in tierPrices.
		//Fallback case-insensitive scan (strings.EqualFold)
		//  in case older keys in JSONB weren't uppercase
		for k, v := range tierPrices {
			if strings.EqualFold(strings.TrimSpace(k), upper) && v > 0 {
				return v
			}
		}
	}
	return fallbackPrice
}

func CreateShowtime(c context.Context, db *pgxpool.Pool, st *ShowTime) error {
	//creating a transaction

	tx, err := db.Begin(c)
	if err != nil {
		return err
	}
	defer tx.Rollback(c)

	var durationMins int
	err = tx.QueryRow(c, `SELECT duration_mins FROM movies WHERE id = $1`, st.MovieID).Scan(&durationMins)
	if err != nil {
		return fmt.Errorf("movie not found")
	}
	//here we are calculating the end time of the showtime by
	//adding the duration of the movie and 20 minutes buffer time to the start time
	st.StartTime = toIST(st.StartTime)
	st.EndTime = st.StartTime.Add(time.Duration(durationMins+20) * time.Minute)

	normalizedTiers := make(map[string]float64)
	var minTierPrice float64
	// Tracks minTierPrice: if st.Price <= 0
	// (e.g., an admin only entered tier prices),
	//  st.Price automatically defaults to the lowest tier price
	//  ("Starting at ₹X") before marshaling normalizedTiers into JSON bytes (tierPricesJSON).
	for k, v := range st.TierPrices {
		upperKey := strings.ToUpper(strings.TrimSpace(k))
		if upperKey != "" && v > 0 {
			normalizedTiers[upperKey] = v
			if minTierPrice == 0 || v < minTierPrice {
				minTierPrice = v
			}
		}
	}
	if st.Price <= 0 && minTierPrice > 0 {
		st.Price = minTierPrice
	}
	st.TierPrices = normalizedTiers

	tierPricesJSON, err := json.Marshal(normalizedTiers)
	if err != nil {
		return err
	}

	//inserting into showtimes table
	//the value provided by the admin
	showtimeQuery := `
		INSERT INTO showtimes (movie_id, screen_id, start_time, end_time, language, format, price, tier_prices)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, status
	`

	err = tx.QueryRow(
		c, showtimeQuery, st.MovieID, st.ScreenID, st.StartTime, st.EndTime, st.Language, st.Format, st.Price, tierPricesJSON,
	).Scan(&st.ID, &st.Status)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23P01" {
			return fmt.Errorf("screen time collision: another showtime is already scheduled on this screen during this window")
		}
		return err
	}

	// Automatically generate showtime_seats for every seat on this screen
	seedSeatsQuery := `
		INSERT INTO showtime_seats (showtime_id, seat_id, status)
		SELECT $1, id, 'AVAILABLE'
		FROM seats
		WHERE screen_id = $2
	`
	tag, err := tx.Exec(c, seedSeatsQuery, st.ID, st.ScreenID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("screen has no seats configured")
	}
	//if all things are fine
	//then transaction is commited and changes are saved to the database
	return tx.Commit(c)
}

func UpdateShowtime(c context.Context, db *pgxpool.Pool, st *ShowTime) error {
	tx, err := db.Begin(c)
	if err != nil {
		return err
	}
	defer tx.Rollback(c)

	var existingMovieID string
	var existingScreenID string
	err = tx.QueryRow(c, `SELECT movie_id, 
	screen_id FROM showtimes WHERE id = $1`, st.ID).Scan(&existingMovieID, &existingScreenID)
	if err != nil {
		return err
	}
	if st.MovieID == "" {
		st.MovieID = existingMovieID
	}
	//Fetch Existing State & Recalculate Window: Reads existingMovieID
	// and existingScreenID from showtimes, recalculates EndTime
	// using the movie's duration_mins + 20 buffer,
	//  normalizes TierPrices, and updates the showtimes row
	// (again catching 23P01 if the new time window collides with another show on that screen).
	var durationMins int
	err = tx.QueryRow(c, `SELECT duration_mins FROM movies WHERE id = $1`, st.MovieID).Scan(&durationMins)
	if err != nil {
		return fmt.Errorf("movie not found")
	}

	st.StartTime = toIST(st.StartTime)
	st.EndTime = st.StartTime.Add(time.Duration(durationMins+20) * time.Minute)

	normalizedTiers := make(map[string]float64)
	var minTierPrice float64
	for k, v := range st.TierPrices {
		upperKey := strings.ToUpper(strings.TrimSpace(k))
		if upperKey != "" && v > 0 {
			normalizedTiers[upperKey] = v
			if minTierPrice == 0 || v < minTierPrice {
				minTierPrice = v
			}
		}
	}
	if st.Price <= 0 && minTierPrice > 0 {
		st.Price = minTierPrice
	}
	st.TierPrices = normalizedTiers

	tierPricesJSON, err := json.Marshal(normalizedTiers)
	if err != nil {
		return err
	}

	updateQuery := `
		UPDATE showtimes
		SET movie_id = $1, screen_id = $2, start_time = $3, end_time = $4,
		    language = $5, format = $6, price = $7, tier_prices = $8
		WHERE id = $9
		RETURNING status
	`
	err = tx.QueryRow(
		c, updateQuery, st.MovieID, st.ScreenID, st.StartTime, st.EndTime,
		st.Language, st.Format, st.Price, tierPricesJSON, st.ID,
	).Scan(&st.Status)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23P01" {
			return fmt.Errorf("screen time collision: another showtime is already scheduled on this screen during this window")
		}
		return err
	}
	//if admin has changed the screen for the showtime,
	// we need to delete the existing showtime_seats and create new ones for the new screen
	if existingScreenID != st.ScreenID {
		var bookedCount int
		if err := tx.QueryRow(c, `SELECT COUNT(*) FROM showtime_seats WHERE showtime_id = $1 AND status <> 'AVAILABLE'`, st.ID).Scan(&bookedCount); err != nil {
			return err
		}
		if bookedCount > 0 {
			return fmt.Errorf("cannot change screen because seats are already booked for this showtime")
		}

		if _, err := tx.Exec(c, `DELETE FROM showtime_seats WHERE showtime_id = $1`, st.ID); err != nil {
			return err
		}

		seedSeatsQuery := `
			INSERT INTO showtime_seats (showtime_id, seat_id, status)
			SELECT $1, id, 'AVAILABLE'
			FROM seats
			WHERE screen_id = $2
		`
		tag, err := tx.Exec(c, seedSeatsQuery, st.ID, st.ScreenID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("screen has no seats configured")
		}
	}

	return tx.Commit(c)
}

func GetShowtimesbyMovie(c context.Context, db *pgxpool.Pool, movieID string,
	cityID int, date string, includePast bool) ([]ShowtimeWithVenue, error) {
	//Joins showtimes st → screens sc → theaters t
	//so the frontend can display the showtime with theater and screen details
	// sql query: Filters out inactive or expired shows
	//This query powers the Theatre & Showtime Selection page
	// (TheatreSelection.jsx). When a user clicks "Book Tickets" on a movie,
	// it gathers all upcoming, active screenings across theaters along with
	// their venue details and pricing tiers.
	//showtimes only stores screen_id, not theater_id or city_id.
	// Joining screens (st.screen_id = sc.id) and then theaters
	//  (sc.theater_id = t.id) brings in the auditorium name (screen_name),
	// theater name, street address, and city_id in one query.
	query := `
		SELECT
			st.id, st.movie_id, st.screen_id, sc.name AS screen_name,
			t.id AS theater_id, t.name AS theater_name, t.address,
			st.start_time, st.end_time, st.language, st.format, st.price,
			COALESCE(st.tier_prices, '{}'::jsonb), st.status
		FROM showtimes st
		JOIN screens sc ON st.screen_id = sc.id
		JOIN theaters t ON sc.theater_id = t.id
		WHERE st.movie_id = $1
		  AND st.status = 'ACTIVE'
		  AND COALESCE(t.status, 'ACTIVE') = 'ACTIVE'
		  AND (($4 = true AND st.end_time > NOW()) OR st.start_time > NOW())
		  AND ($2 = 0 OR t.city_id = $2)
		  AND ($3 = '' OR (st.start_time AT TIME ZONE 'Asia/Kolkata')::date = $3::date)
		ORDER BY t.name ASC, st.start_time ASC
	`
	rows, err := db.Query(c, query, movieID, cityID, date, includePast)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	//adding the showtime with theater and screen details to the list

	list := []ShowtimeWithVenue{}
	for rows.Next() {
		var item ShowtimeWithVenue
		var tierBytes []byte
		err := rows.Scan(
			&item.ID, &item.MovieID, &item.ScreenID,
			&item.ScreenName, &item.TheaterID, &item.TheaterName,
			&item.Address, &item.StartTime, &item.EndTime, &item.Language, &item.Format,
			&item.Price, &tierBytes, &item.Status,
		)
		if err != nil {
			return nil, err
		}
		item.StartTime = toIST(item.StartTime)
		item.EndTime = toIST(item.EndTime)
		//PostgreSQL stores tier_prices as a JSONB column
		//  (for example: {"BASIC": 180, "PRIME": 250, "RECLINER": 420}),
		//  which pgx returns as raw UTF-8 bytes (tierBytes []byte).
		item.TierPrices = map[string]float64{}
		if len(tierBytes) > 0 {
			_ = json.Unmarshal(tierBytes, &item.TierPrices)
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

func GetShowtimeByID(c context.Context, db *pgxpool.Pool, showtimeID string) (*ShowtimeWithVenue, error) {
	query := `
		SELECT
			st.id, st.movie_id, m.title AS movie_title, st.screen_id, sc.name AS screen_name,
			t.id AS theater_id, t.name AS theater_name, t.address,
			st.start_time, st.end_time, st.language, st.format, st.price,
			COALESCE(st.tier_prices, '{}'::jsonb), st.status
		FROM showtimes st
		JOIN movies m ON st.movie_id = m.id
		JOIN screens sc ON st.screen_id = sc.id
		JOIN theaters t ON sc.theater_id = t.id
		WHERE st.id = $1
	`
	var item ShowtimeWithVenue
	var tierBytes []byte
	err := db.QueryRow(c, query, showtimeID).Scan(
		&item.ID, &item.MovieID, &item.MovieTitle, &item.ScreenID,
		&item.ScreenName, &item.TheaterID, &item.TheaterName,
		&item.Address, &item.StartTime, &item.EndTime, &item.Language, &item.Format,
		&item.Price, &tierBytes, &item.Status,
	)
	if err != nil {
		return nil, err
	}
	item.StartTime = toIST(item.StartTime)
	item.EndTime = toIST(item.EndTime)
	item.TierPrices = map[string]float64{}
	if len(tierBytes) > 0 {
		_ = json.Unmarshal(tierBytes, &item.TierPrices)
	}
	return &item, nil
}

func GetShowtimeSeats(c context.Context, db *pgxpool.Pool, rdb *redis.Client, showtimeID string) ([]ShowtimeSeatView, error) {
	// PostgreSQL tracks permanent statuses ('AVAILABLE' or 'BOOKED')
	// temporary locks live in Redis

	//Queries showtime_seats joined with seats and showtimes,
	// sorted by row_label and seat_number
	// so React renders rows (A1, A2...) in exact theater order.
	query := `
		SELECT
			ss.id AS showtime_seat_id, s.id AS seat_id, s.row_label,
			s.seat_number, s.seat_type, st.price,
			COALESCE(st.tier_prices, '{}'::jsonb), ss.status
		FROM showtime_seats ss
		JOIN seats s ON ss.seat_id = s.id
		JOIN showtimes st ON ss.showtime_id = st.id
		WHERE ss.showtime_id = $1
		ORDER BY s.row_label ASC, s.seat_number ASC
	`
	rows, err := db.Query(c, query, showtimeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	//adding the showtime_seats to the list
	seats := []ShowtimeSeatView{}
	for rows.Next() {
		var sv ShowtimeSeatView
		var basePrice float64
		var tierBytes []byte
		if err := rows.Scan(
			&sv.ShowtimeSeatID, &sv.SeatID, &sv.RowLabel,
			&sv.SeatNumber, &sv.SeatType, &basePrice, &tierBytes, &sv.Status,
		); err != nil {
			return nil, err
		}
		tierPrices := map[string]float64{}
		if len(tierBytes) > 0 {
			_ = json.Unmarshal(tierBytes, &tierPrices)
		}
		sv.Price = resolveTierPrice(tierPrices, sv.SeatType, basePrice)
		seats = append(seats, sv)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Overlay active Redis locks so locked seats appear as 'LOCKED' to other users
	if len(seats) > 0 && rdb != nil {
		//creating a slice of keys for the showtime_seats in redis
		keys := make([]string, len(seats))
		for i, s := range seats {
			keys[i] = fmt.Sprintf("seat_lock:%s:%s", showtimeID, s.ShowtimeSeatID)
		}
		lockedVals, err := rdb.MGet(c, keys...).Result()
		if err == nil {
			for i, val := range lockedVals {
				if seats[i].Status == "AVAILABLE" && val != nil {
					seats[i].Status = "LOCKED"
				}
			}
		}
	}

	return seats, nil
}

// DeleteShowtime removes dependent bookings and
// cascades showtime_seats when deleting a showtime
func DeleteShowtime(c context.Context, db *pgxpool.Pool, showtimeID string) error {
	//creating a transaction
	tx, err := db.Begin(c)
	if err != nil {
		return err
	}
	defer tx.Rollback(c)
	//deleting a showtime
	// here query is not large
	//so we passed it directly to the Exec function
	if _, err := tx.Exec(c, `DELETE FROM bookings WHERE showtime_id = $1`, showtimeID); err != nil {
		return err
	}

	tag, err := tx.Exec(c, `DELETE FROM showtimes WHERE id = $1`, showtimeID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}

	return tx.Commit(c)
}
