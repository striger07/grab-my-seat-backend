package repository

import (
	"context"

	"movie-booking-backend/internal/models"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func GetMovieReviews(ctx context.Context, db *pgxpool.Pool, movieID string) ([]models.MovieReview, error) {
	query := `
		SELECT mr.id, mr.user_id, u.full_name, mr.movie_id, mr.rating,
		       mr.review_text, mr.updated_at
		FROM movie_reviews mr
		JOIN users u ON mr.user_id = u.id
		WHERE mr.movie_id = $1
		ORDER BY mr.updated_at DESC
	`
	rows, err := db.Query(ctx, query, movieID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	reviews := []models.MovieReview{}
	for rows.Next() {
		var r models.MovieReview
		if err := rows.Scan(&r.ID, &r.UserID, &r.UserName, &r.MovieID, &r.Rating, &r.ReviewText, &r.CreatedAt); err != nil {
			return nil, err
		}
		reviews = append(reviews, r)
	}
	return reviews, rows.Err()
}

func UpsertMovieReview(ctx context.Context, db *pgxpool.Pool, userID, movieID string, rating int, reviewText string) (float64, error) {
	tx, err := db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	upsertQuery := `
		INSERT INTO movie_reviews (user_id, movie_id, rating, review_text)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (user_id, movie_id)
		DO UPDATE SET rating = EXCLUDED.rating, review_text = EXCLUDED.review_text, updated_at = NOW()
	`
	if _, err := tx.Exec(ctx, upsertQuery, userID, movieID, rating, reviewText); err != nil {
		return 0, err
	}

	var avgUserRating float64
	updateMovieQuery := `
		UPDATE movies
		SET user_ratings = sub.avg_rating
		FROM (
			SELECT COALESCE(ROUND(AVG(rating)::numeric, 1), 0.0) AS avg_rating
			FROM movie_reviews
			WHERE movie_id = $1
		) sub
		WHERE movies.id = $1
		RETURNING movies.user_ratings
	`
	if err := tx.QueryRow(ctx, updateMovieQuery, movieID).Scan(&avgUserRating); err != nil {
		return 0, err
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return avgUserRating, nil
}

func GetMovies(ctx context.Context, db *pgxpool.Pool, sectionTag, language, genre, search, sortBy string, limit, offset int) ([]models.Movie, int, error) {
	var total int
	countQuery := `
		SELECT COUNT(*)
		FROM movies
		WHERE ($1 = '' OR section_tag = $1)
		  AND ($2 = '' OR $2 = ANY(languages))
		  AND ($3 = '' OR $3 = ANY(genres))
		  AND (
		    $4 = '' OR
		    title ILIKE '%' || $4 || '%' OR
		    EXISTS (SELECT 1 FROM unnest(genres) g WHERE g ILIKE '%' || $4 || '%') OR
		    EXISTS (SELECT 1 FROM unnest(languages) l WHERE l ILIKE '%' || $4 || '%')
		  )
	`
	if err := db.QueryRow(ctx, countQuery, sectionTag, language, genre, search).Scan(&total); err != nil {
		return nil, 0, err
	}

	orderClause := `release_date DESC, created_at DESC`
	switch sortBy {
	case "latest_created":
		orderClause = `created_at DESC, id DESC`
	case "first_created":
		orderClause = `created_at ASC, id ASC`
	case "alpha":
		orderClause = `LOWER(TRIM(title)) ASC, created_at DESC`
	}

	query := `
		SELECT id, title, description, certificate, poster_url, rating, user_ratings, duration_mins,
		       genres, languages, formats, section_tag, COALESCE(is_featured, FALSE), release_date, created_at
		FROM movies
		WHERE ($1 = '' OR section_tag = $1)
		  AND ($2 = '' OR $2 = ANY(languages))
		  AND ($3 = '' OR $3 = ANY(genres))
		  AND (
		    $4 = '' OR
		    title ILIKE '%' || $4 || '%' OR
		    EXISTS (SELECT 1 FROM unnest(genres) g WHERE g ILIKE '%' || $4 || '%') OR
		    EXISTS (SELECT 1 FROM unnest(languages) l WHERE l ILIKE '%' || $4 || '%')
		  )
		ORDER BY ` + orderClause + `
		LIMIT NULLIF($5, 0) OFFSET $6
	`
	rows, err := db.Query(ctx, query, sectionTag, language, genre, search, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	movies := []models.Movie{}
	for rows.Next() {
		var m models.Movie
		err := rows.Scan(
			&m.ID, &m.Title, &m.Description, &m.Certificates, &m.PosterURL, &m.Rating,
			&m.UserRatings, &m.DurationMins, &m.Genres, &m.Languages, &m.Formats,
			&m.SectionTag, &m.IsFeatured, &m.ReleaseDate, &m.CreatedAt,
		)
		if err != nil {
			return nil, 0, err
		}
		movies = append(movies, m)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return movies, total, nil
}

func GetMoviesbyID(ctx context.Context, db *pgxpool.Pool, id string) (*models.Movie, error) {
	query := `
		SELECT id, title, description, certificate, poster_url, rating, user_ratings, duration_mins,
		       genres, languages, formats, section_tag, COALESCE(is_featured, FALSE), release_date, created_at
		FROM movies
		WHERE id = $1
	`
	var m models.Movie
	err := db.QueryRow(ctx, query, id).Scan(
		&m.ID, &m.Title, &m.Description, &m.Certificates, &m.PosterURL, &m.Rating,
		&m.UserRatings, &m.DurationMins, &m.Genres, &m.Languages, &m.Formats,
		&m.SectionTag, &m.IsFeatured, &m.ReleaseDate, &m.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func CreateMovie(ctx context.Context, db *pgxpool.Pool, m *models.Movie) error {
	if m.Genres == nil {
		m.Genres = []string{}
	}
	if m.Languages == nil {
		m.Languages = []string{}
	}
	if m.Formats == nil {
		m.Formats = []string{}
	}

	query := `
		INSERT INTO movies (
			title, description, certificate, poster_url, rating,
			duration_mins, genres, languages, formats, section_tag, release_date
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		RETURNING id, user_ratings, COALESCE(is_featured, FALSE), created_at
	`
	return db.QueryRow(ctx, query,
		m.Title, m.Description, m.Certificates, m.PosterURL, m.Rating,
		m.DurationMins, m.Genres, m.Languages, m.Formats, m.SectionTag, m.ReleaseDate,
	).Scan(&m.ID, &m.UserRatings, &m.IsFeatured, &m.CreatedAt)
}

func UpdateMovie(ctx context.Context, db *pgxpool.Pool, m *models.Movie) (*models.Movie, error) {
	if m.Genres == nil {
		m.Genres = []string{}
	}
	if m.Languages == nil {
		m.Languages = []string{}
	}
	if m.Formats == nil {
		m.Formats = []string{}
	}

	query := `
		UPDATE movies
		SET title = $1, description = $2, certificate = $3, poster_url = $4,
		    rating = $5, duration_mins = $6, genres = $7, languages = $8,
		    formats = $9, section_tag = $10, release_date = $11
		WHERE id = $12
		RETURNING id, title, description, certificate, poster_url, rating, user_ratings,
		          duration_mins, genres, languages, formats, section_tag, COALESCE(is_featured, FALSE), release_date, created_at
	`
	var updated models.Movie
	err := db.QueryRow(ctx, query,
		m.Title, m.Description, m.Certificates, m.PosterURL, m.Rating,
		m.DurationMins, m.Genres, m.Languages, m.Formats, m.SectionTag, m.ReleaseDate, m.ID,
	).Scan(
		&updated.ID, &updated.Title, &updated.Description, &updated.Certificates, &updated.PosterURL,
		&updated.Rating, &updated.UserRatings, &updated.DurationMins, &updated.Genres, &updated.Languages,
		&updated.Formats, &updated.SectionTag, &updated.IsFeatured, &updated.ReleaseDate, &updated.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

func DeleteMovie(ctx context.Context, db *pgxpool.Pool, id string) error {
	cmdtag, err := db.Exec(ctx, `DELETE FROM movies WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if cmdtag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

func SetFeaturedMovie(ctx context.Context, db *pgxpool.Pool, movieID string) error {
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `UPDATE movies SET is_featured = FALSE WHERE is_featured = TRUE`); err != nil {
		return err
	}

	cmdTag, err := tx.Exec(ctx, `UPDATE movies SET is_featured = TRUE WHERE id = $1`, movieID)
	if err != nil {
		return err
	}
	if cmdTag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}

	return tx.Commit(ctx)
}
