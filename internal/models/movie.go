package models

import "time"

type Movie struct {
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	Description  *string   `json:"description"`
	Certificates *string   `json:"certificate"`
	PosterURL    string    `json:"poster_url"`
	Rating       float64   `json:"rating"`
	UserRatings  float64   `json:"user_ratings"`
	DurationMins int       `json:"duration_mins"`
	Genres       []string  `json:"genres"`
	Languages    []string  `json:"languages"`
	Formats      []string  `json:"formats"`
	SectionTag   string    `json:"section_tag"`
	IsFeatured   bool      `json:"is_featured"`
	ReleaseDate  time.Time `json:"release_date"`
	CreatedAt    time.Time `json:"created_at"`
}

type MovieReview struct {
	ID         string    `json:"id"`
	UserID     string    `json:"user_id"`
	UserName   string    `json:"user_name"`
	MovieID    string    `json:"movie_id"`
	Rating     int       `json:"rating"`
	ReviewText string    `json:"review_text"`
	CreatedAt  time.Time `json:"created_at"`
}
