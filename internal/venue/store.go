package venue

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func normalizeTheaterStatus(raw string) string {
	if strings.ToUpper(strings.TrimSpace(raw)) == "INACTIVE" {
		return "INACTIVE"
	}
	return "ACTIVE"
}

func GetCities(ctx context.Context, db *pgxpool.Pool) ([]City, error) {
	rows, err := db.Query(ctx, `
		SELECT id, name, state, icon_url, COALESCE(is_popular, FALSE)
		FROM cities
		ORDER BY COALESCE(is_popular, FALSE) DESC, name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cities := []City{}
	for rows.Next() {
		var city City
		if err := rows.Scan(&city.ID, &city.Name, &city.State, &city.IconURL, &city.IsPopular); err != nil {
			return nil, err
		}
		cities = append(cities, city)
	}
	return cities, rows.Err()
}

func CreateCity(ctx context.Context, db *pgxpool.Pool, city *City) error {
	var exists bool
	checkQuery := `SELECT EXISTS(SELECT 1 FROM cities WHERE LOWER(TRIM(name)) = LOWER(TRIM($1)))`
	if err := db.QueryRow(ctx, checkQuery, city.Name).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return &pgconn.PgError{Code: "23505"}
	}

	query := `
		INSERT INTO cities (name, state, icon_url, is_popular)
		VALUES ($1, $2, $3, $4)
		RETURNING id
	`
	return db.QueryRow(ctx, query, city.Name, city.State, city.IconURL, city.IsPopular).Scan(&city.ID)
}

func UpdateCityPopular(ctx context.Context, db *pgxpool.Pool, id int, isPopular bool) (City, error) {
	var city City
	query := `
		UPDATE cities
		SET is_popular = $1
		WHERE id = $2
		RETURNING id, name, state, icon_url, COALESCE(is_popular, FALSE)
	`
	err := db.QueryRow(ctx, query, isPopular, id).Scan(&city.ID, &city.Name, &city.State, &city.IconURL, &city.IsPopular)
	return city, err
}

func GetTheatersbyCity(ctx context.Context, db *pgxpool.Pool, cityID int, state, citySearch, theaterSearch, sortBy string, limit, offset int) ([]Theater, int, error) {
	var total int
	countQuery := `
		SELECT COUNT(*)
		FROM theaters t
		LEFT JOIN cities c ON t.city_id = c.id
		WHERE ($1 = 0 OR t.city_id = $1)
		  AND ($2 = '' OR LOWER(TRIM(COALESCE(c.state, ''))) = LOWER(TRIM($2)))
		  AND ($3 = '' OR COALESCE(c.name, '') ILIKE '%' || $3 || '%' OR COALESCE(c.state, '') ILIKE '%' || $3 || '%')
		  AND ($4 = '' OR t.name ILIKE '%' || $4 || '%' OR t.address ILIKE '%' || $4 || '%')
	`
	if err := db.QueryRow(ctx, countQuery, cityID, state, citySearch, theaterSearch).Scan(&total); err != nil {
		return nil, 0, err
	}

	orderClause := `LOWER(TRIM(t.name)) ASC, t.created_at DESC`
	if sortBy == "latest" {
		orderClause = `t.created_at DESC, t.id DESC`
	}

	query := `
		SELECT t.id, t.city_id, t.name, t.address, t.logo_url, COALESCE(t.status, 'ACTIVE'), t.created_at
		FROM theaters t
		LEFT JOIN cities c ON t.city_id = c.id
		WHERE ($1 = 0 OR t.city_id = $1)
		  AND ($2 = '' OR LOWER(TRIM(COALESCE(c.state, ''))) = LOWER(TRIM($2)))
		  AND ($3 = '' OR COALESCE(c.name, '') ILIKE '%' || $3 || '%' OR COALESCE(c.state, '') ILIKE '%' || $3 || '%')
		  AND ($4 = '' OR t.name ILIKE '%' || $4 || '%' OR t.address ILIKE '%' || $4 || '%')
		ORDER BY ` + orderClause + `
		LIMIT NULLIF($5, 0) OFFSET $6
	`
	rows, err := db.Query(ctx, query, cityID, state, citySearch, theaterSearch, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	theaters := []Theater{}
	for rows.Next() {
		var t Theater
		if err := rows.Scan(&t.ID, &t.CityID, &t.Name, &t.Address, &t.LogoURL, &t.Status, &t.CreatedAt); err != nil {
			return nil, 0, err
		}
		theaters = append(theaters, t)
	}
	return theaters, total, rows.Err()
}

func CreateTheater(ctx context.Context, db *pgxpool.Pool, t *Theater) error {
	var exists bool
	checkQuery := `SELECT EXISTS(SELECT 1 FROM theaters WHERE city_id = $1 AND LOWER(TRIM(address)) = LOWER(TRIM($2)))`
	if err := db.QueryRow(ctx, checkQuery, t.CityID, t.Address).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return &pgconn.PgError{Code: "23505"}
	}

	t.Status = normalizeTheaterStatus(t.Status)
	query := `
		INSERT INTO theaters (city_id, name, address, logo_url, status)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, status, created_at
	`
	return db.QueryRow(ctx, query, t.CityID, t.Name, t.Address, t.LogoURL, t.Status).Scan(&t.ID, &t.Status, &t.CreatedAt)
}

func UpdateTheater(ctx context.Context, db *pgxpool.Pool, t *Theater) error {
	var exists bool
	checkQuery := `SELECT EXISTS(SELECT 1 FROM theaters WHERE city_id = $1 AND LOWER(TRIM(address)) = LOWER(TRIM($2)) AND id <> $3)`
	if err := db.QueryRow(ctx, checkQuery, t.CityID, t.Address, t.ID).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return &pgconn.PgError{Code: "23505"}
	}

	t.Status = normalizeTheaterStatus(t.Status)
	query := `
		UPDATE theaters
		SET city_id = $1, name = $2, address = $3, logo_url = $4, status = $5
		WHERE id = $6
		RETURNING status, created_at
	`
	return db.QueryRow(ctx, query, t.CityID, t.Name, t.Address, t.LogoURL, t.Status, t.ID).Scan(&t.Status, &t.CreatedAt)
}

func DeleteTheater(ctx context.Context, db *pgxpool.Pool, id string) error {
	cmdTag, err := db.Exec(ctx, `DELETE FROM theaters WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if cmdTag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

func GetScreensbyTheater(ctx context.Context, db *pgxpool.Pool, theatreID string) ([]Screen, error) {
	query := `
		SELECT sc.id, sc.theater_id, sc.name, sc.total_seats,
		       COALESCE(ARRAY(
		           SELECT UPPER(s.seat_type)
		           FROM seats s
		           WHERE s.screen_id = sc.id
		           GROUP BY UPPER(s.seat_type)
		           ORDER BY MIN(s.row_label) ASC
		       ), '{}')
		FROM screens sc
		WHERE sc.theater_id = $1
		ORDER BY sc.name ASC
	`
	rows, err := db.Query(ctx, query, theatreID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	screens := []Screen{}
	for rows.Next() {
		var s Screen
		if err := rows.Scan(&s.ID, &s.TheaterID, &s.Name, &s.TotalSeats, &s.SeatTiers); err != nil {
			return nil, err
		}
		screens = append(screens, s)
	}
	return screens, rows.Err()
}

func CreateScreenWithSeats(ctx context.Context, db *pgxpool.Pool, screen *Screen, rowsCount, seatsPerRow int, tiers []SeatTierConfig) error {
	if len(tiers) == 0 {
		if rowsCount < 1 || rowsCount > 26 {
			return fmt.Errorf("rows must be between 1 and 26")
		}
		if seatsPerRow < 1 {
			return fmt.Errorf("seats_per_row must be at least 1")
		}
		for r := 0; r < rowsCount; r++ {
			seatType := "REGULAR"
			if r >= rowsCount-2 && rowsCount >= 4 {
				seatType = "RECLINER"
			} else if r >= rowsCount/2 {
				seatType = "PRIME"
			}
			tiers = append(tiers, SeatTierConfig{
				Label:       seatType,
				RowsCount:   1,
				SeatsPerRow: seatsPerRow,
			})
		}
	}

	totalRows := 0
	totalSeats := 0
	tierSet := make(map[string]bool)
	uniqueTiers := make([]string, 0, len(tiers))

	for _, t := range tiers {
		label := strings.ToUpper(strings.TrimSpace(t.Label))
		if label == "" || len(label) > 20 {
			return fmt.Errorf("seat category label must be between 1 and 20 characters")
		}
		if t.RowsCount < 1 {
			return fmt.Errorf("rows_count must be at least 1 for %s", label)
		}
		if t.SeatsPerRow < 1 {
			return fmt.Errorf("seats_per_row must be at least 1 for %s", label)
		}
		totalRows += t.RowsCount
		totalSeats += t.RowsCount * t.SeatsPerRow
		if !tierSet[label] {
			tierSet[label] = true
			uniqueTiers = append(uniqueTiers, label)
		}
	}
	if totalRows < 1 || totalRows > 26 {
		return fmt.Errorf("total rows across categories must be between 1 and 26")
	}

	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	screen.TotalSeats = totalSeats
	screen.SeatTiers = uniqueTiers
	screenQuery := `
		INSERT INTO screens (theater_id, name, total_seats)
		VALUES ($1, $2, $3)
		RETURNING id
	`
	if err := tx.QueryRow(ctx, screenQuery, screen.TheaterID, screen.Name, screen.TotalSeats).Scan(&screen.ID); err != nil {
		return err
	}

	seatQuery := `
		INSERT INTO seats (screen_id, row_label, seat_number, seat_type)
		VALUES ($1, $2, $3, $4)
	`
	currentRowIdx := 0
	for _, tier := range tiers {
		seatType := strings.ToUpper(strings.TrimSpace(tier.Label))
		for r := 0; r < tier.RowsCount; r++ {
			rowLabel := string(rune('A' + currentRowIdx))
			currentRowIdx++
			for num := 1; num <= tier.SeatsPerRow; num++ {
				if _, err := tx.Exec(ctx, seatQuery, screen.ID, rowLabel, num, seatType); err != nil {
					return err
				}
			}
		}
	}

	return tx.Commit(ctx)
}

// here we are creating bulk theatre
func CreateBulkTheaterJob(ctx context.Context, db *pgxpool.Pool, adminEmail, filePath string) (string, error) {
	var jobID string
	query := `
		INSERT INTO bulk_jobs (job_type, admin_email, status, file_path)
		VALUES ('BULK_THEATERS', $1, 'PENDING', $2)
		RETURNING id
	`
	if err := db.QueryRow(ctx, query, adminEmail, filePath).Scan(&jobID); err != nil {
		return "", err
	}
	return jobID, nil
}
