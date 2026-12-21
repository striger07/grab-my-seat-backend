package movie

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// it will return a slice of movie review and error
func GetMovieReviews(ctx context.Context, db *pgxpool.Pool, movieID string) ([]MovieReview, error) {
	// Performs an INNER JOIN between movie_reviews mr and users u on mr.user_id = u.id
	// so the UI displays the reviewer's full_name alongside their review,
	//  ordered newest-updated first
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
	//: Guarantees database connections return to the pool even
	//  if a scan fails mid-loop, and catches any network errors
	//  that occurred while streaming rows.
	defer rows.Close()
	// creating a slice of review
	reviews := []MovieReview{}
	for rows.Next() {
		var r MovieReview
		if err := rows.Scan(&r.ID, &r.UserID, &r.UserName, &r.MovieID, &r.Rating, &r.ReviewText, &r.CreatedAt); err != nil {
			return nil, err
		}
		//pushing all review to reviews
		reviews = append(reviews, r)
	}
	return reviews, rows.Err()
}

// inserts and updates the review of users
func UpsertMovieReview(ctx context.Context, db *pgxpool.Pool,
	userID, movieID string, rating int, reviewText string) (float64, error) {
	//transaction started to ensure that the average user rating is updated
	// atomically with the upsert of the review.
	tx, err := db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	// Relies on the composite UNIQUE(user_id, movie_id) constraint.
	// ON CONFLICT (user_id, movie_id): PostgreSQL checks the
	// unique composite index on (user_id, movie_id) before inserting.
	//If no row matches, it performs a standard INSERT
	//If a row already exists (the user is editing their previous review),
	//  it switches to DO UPDATE instead of throwing a unique-constraint error.
	// A special virtual table in PostgreSQL that holds the exact row values
	// that would have been inserted ($3 and $4). rating = EXCLUDED.rating
	//  cleanly copies the new rating into the existing row without needing extra $ parameters.
	upsertQuery := `
		INSERT INTO movie_reviews (user_id, movie_id, rating, review_text)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (user_id, movie_id)
		DO UPDATE SET rating = EXCLUDED.rating, review_text = EXCLUDED.review_text, updated_at = NOW()
	`
	if _, err := tx.Exec(ctx, upsertQuery, userID, movieID, rating, reviewText); err != nil {
		return 0, err
	}
	// updating the movie table's user_ratings column
	// with the new average rating for the movie after the upsert.
	// COALESCE(..., 0.0): Fallback guard that converts NULL to 0.0 if no rows exist.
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

func GetMovies(ctx context.Context, db *pgxpool.Pool, sectionTag, language,
	genre, search, sortBy string, limit, offset int) ([]Movie, int, error) {
	var total int
	// Counts total matching rows (total) so the frontend knows how many pages exist.
	// ($1='' pr section_tag=$1):Every filter parameter (sectionTag, language, genre, search)
	// is passed as a string,
	// even when the user hasn't selected that filter.
	// When $1 is '', $1 = '' evaluates to TRUE,
	// so PostgreSQL ignores section_tag = $1 for that request.
	// Because languages and genres are PostgreSQL TEXT[] arrays
	//  (e.g., {"English", "Hindi"}), a standard = check won't work.
	// ANY(languages) checks whether $2 matches at least one element inside the array.
	//For the search bar ($4), unnest(genres) g expands the array
	//  into temporary rows so g ILIKE '%' || $4 || '%' can perform
	// a case-insensitive partial match across every genre
	//  and language tag (e.g., typing "hin" matches "Hindi"),
	// wrapped in EXISTS (...) so a movie with multiple
	// matching tags isn't duplicated in the result set.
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

	movies := []Movie{}
	for rows.Next() {
		var m Movie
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

func GetMoviesbyID(ctx context.Context, db *pgxpool.Pool, id string) (*Movie, error) {
	// Retrieves a single movie by its ID,
	// returning a pointer to a Movie struct or an error if not found.
	query := `
		SELECT id, title, description, certificate, poster_url, rating, user_ratings, duration_mins,
		       genres, languages, formats, section_tag, COALESCE(is_featured, FALSE), release_date, created_at
		FROM movies
		WHERE id = $1
	`
	var m Movie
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

func CreateMovie(ctx context.Context, db *pgxpool.Pool, m *Movie) error {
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

func UpdateMovie(ctx context.Context, db *pgxpool.Pool, m *Movie) (*Movie, error) {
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
	var updated Movie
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
	//Clears the previous featured movie
	if _, err := tx.Exec(ctx, `UPDATE movies SET is_featured = FALSE WHERE is_featured = TRUE`); err != nil {
		return err
	}
	// Sets the new featured movie
	cmdTag, err := tx.Exec(ctx, `UPDATE movies SET is_featured = TRUE WHERE id = $1`, movieID)
	if err != nil {
		return err
	}
	// Validates the movie exists
	if cmdTag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}

	return tx.Commit(ctx)
}
