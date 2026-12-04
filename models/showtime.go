package models

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

type ShowTime struct {
	ID        string    `json:"id"`
	MovieID   string    `json:"movie_id"`
	ScreenID  string    `json:"screen_id"`
	StartTime time.Time `json:"start_time"`
	Language  string    `json:"language"`
	Format    string    `json:"format"`
	Price     float64   `json:"price"`
	Status    string    `json:"status"`
}

type ShowtimeWithVenue struct {
	ID          string    `json:"id"`
	MovieID     string    `json:"movie_id"`
	ScreenID    string    `json:"screen_id"`
	ScreenName  string    `json:"screen_name"`
	TheaterID   string    `json:"theater_id"`
	TheaterName string    `json:"theater_name"`
	Address     string    `json:"address"`
	StartTime   time.Time `json:"start_time"`
	Language    string    `json:"language"`
	Format      string    `json:"format"`
	Price       float64   `json:"price"`
	Status      string    `json:"status"`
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

func CreateShowtime(c context.Context, db *pgxpool.Pool, st *ShowTime) error {
	//creating a transaction

	tx, err := db.Begin(c)
	if err != nil {
		return err
	}
	defer tx.Rollback(c)
	//inserting into showtimes table
	//the value provided by the admin
	showtimeQuery := `
		INSERT INTO showtimes (movie_id, screen_id, start_time, language, format, price)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, status
	`

	err = tx.QueryRow(
		c, showtimeQuery, st.MovieID, st.ScreenID, st.StartTime, st.Language, st.Format, st.Price,
	).Scan(&st.ID, &st.Status)
	if err != nil {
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

func GetShowtimesbyMovie(c context.Context, db *pgxpool.Pool, movieID string,
	cityID int, date string) ([]ShowtimeWithVenue, error) {
	//joining showtimes,screens and theaters
	//so the frontend can display the showtime with theater and screen details

	// sql query:- Filters out inactive or expired shows
	query := `
		SELECT
			st.id, st.movie_id, st.screen_id, sc.name AS screen_name,
			t.id AS theater_id, t.name AS theater_name, t.address,
			st.start_time, st.language, st.format, st.price, st.status
		FROM showtimes st
		JOIN screens sc ON st.screen_id = sc.id
		JOIN theaters t ON sc.theater_id = t.id
		WHERE st.movie_id = $1
		  AND st.status = 'ACTIVE'
		  AND st.start_time > NOW()
		  AND ($2 = 0 OR t.city_id = $2)
		  AND ($3 = '' OR st.start_time::date = $3::date)
		ORDER BY t.name ASC, st.start_time ASC
	`
	rows, err := db.Query(c, query, movieID, cityID, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	//adding the showtime with theater and screen details to the list

	list := []ShowtimeWithVenue{}
	for rows.Next() {
		var item ShowtimeWithVenue
		err := rows.Scan(
			&item.ID, &item.MovieID, &item.ScreenID,
			&item.ScreenName, &item.TheaterID, &item.TheaterName,
			&item.Address, &item.StartTime, &item.Language, &item.Format,
			&item.Price, &item.Status,
		)
		if err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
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
			s.seat_number, s.seat_type, st.price, ss.status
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
		if err := rows.Scan(
			&sv.ShowtimeSeatID, &sv.SeatID, &sv.RowLabel,
			&sv.SeatNumber, &sv.SeatType, &sv.Price, &sv.Status,
		); err != nil {
			return nil, err
		}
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
