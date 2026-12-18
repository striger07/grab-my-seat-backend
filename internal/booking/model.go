package booking

import (
	"time"
)

// Standard booking errors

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

// PendingBookingCache holds temporary reservation details in Redis for 10 minutes
type PendingBookingCache struct {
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

// SeatCheckRow is used when fetching seat availability and type for pricing
type SeatCheckRow struct {
	ID       string
	Status   string
	SeatType string
}
