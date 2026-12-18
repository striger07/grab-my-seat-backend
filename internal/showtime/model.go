package showtime

import "time"

type ShowTime struct {
	ID         string             `json:"id"`
	MovieID    string             `json:"movie_id"`
	ScreenID   string             `json:"screen_id"`
	StartTime  time.Time          `json:"start_time"`
	EndTime    time.Time          `json:"end_time"`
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
