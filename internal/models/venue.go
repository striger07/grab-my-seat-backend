package models

import "time"

type City struct {
	ID        int     `json:"id"`
	Name      string  `json:"name"`
	State     string  `json:"state"`
	IconURL   *string `json:"icon_url"`
	IsPopular bool    `json:"is_popular"`
}

type Theater struct {
	ID        string    `json:"id"`
	CityID    int       `json:"city_id"`
	Name      string    `json:"name"`
	Address   string    `json:"address"`
	LogoURL   *string   `json:"logo_url"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

type Screen struct {
	ID         string   `json:"id"`
	TheaterID  string   `json:"theater_id"`
	Name       string   `json:"name"`
	TotalSeats int      `json:"total_seats"`
	SeatTiers  []string `json:"seat_tiers,omitempty"`
}

type Seat struct {
	ID         string `json:"id"`
	ScreenID   string `json:"screen_id"`
	RowLabel   string `json:"row_label"`
	SeatNumber int    `json:"seat_number"`
	SeatType   string `json:"seat_type"`
}

type SeatTierConfig struct {
	Label       string `json:"label"`
	RowsCount   int    `json:"rows_count"`
	SeatsPerRow int    `json:"seats_per_row"`
}
