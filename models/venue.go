package models

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type City struct {
	ID      int     `json:"id"` // id is int because we have define it int and use serial postgres(auto incrementing)
	Name    string  `json:"name"`
	State   string  `json:"state"`
	IconURL *string `json:"icon_url"`
}
type Theater struct {
	ID        string    `json:"id"`
	CityID    int       `json:"city_id"`
	Name      string    `json:"name"`
	Address   string    `json:"address"`
	LogoURL   *string   `json:"logo_url"`
	CreatedAt time.Time `json:"created_at"`
}
type Screen struct {
	ID         string `json:"id"`
	TheaterID  string `json:"theater_id"`
	Name       string `json:"name"`
	TotalSeats int    `json:"total_seats"`
}
type Seat struct {
	ID         string `json:"id"`
	ScreenID   string `json:"screen_id"`
	RowLabel   string `json:"row_label"`
	SeatNumber int    `json:"seat_number"`
	SeatType   string `json:"seat_type"`
}

func GetCities(c context.Context, db *pgxpool.Pool) ([]City, error) {
	rows, err := db.Query(c, `
	SELECT id,name,state,icon_url from cities order by name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cities := []City{}
	for rows.Next() { //scanning for all the rows that matches our query
		var city City
		if err := rows.Scan(&city.ID, &city.Name, &city.State, &city.IconURL); err != nil {
			return nil, err
		}
		cities = append(cities, city)
	}
	return cities, rows.Err()
}
func CreateCity(c context.Context, db *pgxpool.Pool, city *City) error {
	var exists bool
	checkQuery := `SELECT EXISTS(SELECT 1 FROM cities WHERE LOWER(TRIM(name)) = LOWER(TRIM($1)))`
	if err := db.QueryRow(c, checkQuery, city.Name).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return &pgconn.PgError{Code: "23505"}
	}
	query := `
	INSERT INTO cities(name,state,icon_url)
	VALUES($1,$2,$3)
	RETURNING id`
	return db.QueryRow(c, query, city.Name, city.State, city.IconURL).Scan(&city.ID)
}
func GetTheatersbyCity(c context.Context, db *pgxpool.Pool, cityID int) ([]Theater, error) {
	query := `
	SELECT id,city_id,name,address,logo_url,created_at
	FROM theaters
	WHERE($1=0 OR city_id=$1)
	ORDER BY name ASC
	`
	rows, err := db.Query(c, query, cityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	theaters := []Theater{}
	for rows.Next() { //scanning for all the rows that matches our query
		var t Theater
		if err := rows.Scan(&t.ID, &t.CityID, &t.Name, &t.Address, &t.LogoURL, &t.CreatedAt); err != nil {
			return nil, err
		}
		theaters = append(theaters, t)
	}

	return theaters, rows.Err()
}
func CreateTheater(c context.Context, db *pgxpool.Pool, t *Theater) error {
	query := `
		INSERT INTO theaters (city_id, name, address, logo_url)
		VALUES ($1, $2, $3, $4)
		RETURNING id, created_at
	`
	return db.QueryRow(c, query, t.CityID, t.Name, t.Address, t.LogoURL).Scan(&t.ID, &t.CreatedAt)
}
func UpdateTheater(c context.Context, db *pgxpool.Pool, t *Theater) error {
	query := `
		UPDATE theaters
		SET city_id = $1, name = $2, address = $3, logo_url = $4
		WHERE id = $5
		RETURNING created_at
	`
	return db.QueryRow(c, query, t.CityID, t.Name, t.Address, t.LogoURL, t.ID).Scan(&t.CreatedAt)
}
func DeleteTheater(c context.Context, db *pgxpool.Pool, id string) error {
	cmdTag, err := db.Exec(c, `DELETE FROM theaters WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if cmdTag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}
func GetScreensbyTheater(c context.Context, db *pgxpool.Pool, theatreID string) ([]Screen, error) {
	query := `
	SELECT id,theater_id,name,total_seats
	FROM screens WHERE theater_id=$1
	ORDER BY name ASC
	`
	rows, err := db.Query(c, query, theatreID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	screens := []Screen{}
	for rows.Next() { //scans for all rows that matches with our query
		var s Screen
		if err := rows.Scan(&s.ID, &s.TheaterID, &s.Name, &s.TotalSeats); err != nil {
			return nil, err
		}
		screens = append(screens, s)
	}
	return screens, rows.Err()
}
func CreateScreenWithSeats(c context.Context, db *pgxpool.Pool, screen *Screen, rowsCount, seatsPerRow int) error {
	if rowsCount < 1 || rowsCount > 26 {
		return fmt.Errorf("rows must be between 1 and 26")
	}
	if seatsPerRow < 1 {
		return fmt.Errorf("seats_per_row must be at least 1")
	}
	//starting an atomic transaction
	tx, err := db.Begin(c) //starts a ps transaction
	if err != nil {        // notice in this query runs on tx instead of db
		return err //meaning none of the inserts are visible to other users until tx.Commit(c) runs at the very end.
	}
	defer tx.Rollback(c)
	screen.TotalSeats = rowsCount * seatsPerRow //calculating capacity and creating screen
	screenquery := `
	INSERT INTO screens(theater_id,name,total_seats)
	VALUES($1,$2,$3)
	RETURNING id
	`
	if err := tx.QueryRow(c, screenquery, screen.TheaterID, screen.Name, screen.TotalSeats).Scan(&screen.ID); err != nil {
		return err
	}
	seatQuery := `
	INSERT INTO seats(screen_id,row_label,seat_number,seat_type)
	VALUES($1,$2,$3,$4)
	`
	//generating rows tiers and seats
	for r := 0; r < rowsCount; r++ {
		rowLabel := string(rune('A' + r)) //in go 'A' is a rune means 'A' now holds its ascii value
		//so here we are iterating it to the rowcount
		seatType := "regular"                   //front half rows=0,1,2,3 [A,B,C,D] stays regular(closest to the screen)
		if r >= rowsCount-2 && rowsCount >= 4 { //rows=4 and rows 5 [E,F] so they will be recliner
			seatType = "recliner"
		} else if r >= rowsCount/2 { //rows=5 and 6 [G,H] THEY WILL BE PRIME
			seatType = "prime"
		}
		for num := 1; num <= seatsPerRow; num++ { //STARTS WITH NUM=1 INSTEAD OF 0 SO seats will be labelled as
			//A1,A2,A3,A4.........
			if _, err := tx.Exec(c, seatQuery, screen.ID, rowLabel, num, seatType); err != nil {
				return err
			}
		}
	}
	return tx.Commit(c) //COMMITING ALL CHANGES
}
