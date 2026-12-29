package jobs

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"io"
	"log"
	"os"
	"strconv"
	"strings"

	"movie-booking-backend/pkg/mailer"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func formatBulkRowError(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return "duplicate theater: a theater already exists at this address in this city"
		case "23503":
			return "invalid city_id: city does not exist"
		}
	}
	return err.Error()
}

func ProcessBulkTheaterJob(ctx context.Context, pgPool *pgxpool.Pool, m *mailer.Mailer, jobID string) {
	var adminEmail, filePath string
	//updates the job id and set status to pending
	//and pulls out admin_email and file_path
	err := pgPool.QueryRow(ctx, `
		UPDATE bulk_jobs
		SET status = 'PROCESSING'
		WHERE id = $1 AND status = 'PENDING'
		RETURNING admin_email, file_path
	`, jobID).Scan(&adminEmail, &filePath)
	if err != nil {
		log.Printf("[jobs] failed to claim job %s: %v", jobID, err)
		return
	}
	//Deletes ./uploads/<uuid>.csv when the function returns.
	//It's placed before defer f.Close() because Go runs
	//defers in LIFO order—so f.Close()
	//executes first, releasing the OS file lock, and then
	//os.Remove(filePath) deletes the file.
	//!os.IsNotExist(rmErr) avoids noisy logs if the file was already gone.
	defer func() {
		if filePath != "" {
			if rmErr := os.Remove(filePath); rmErr != nil && !os.IsNotExist(rmErr) {
				log.Printf("[jobs] failed to delete temp CSV %s: %v", filePath, rmErr)
			}
		}
	}()
	//Open CSV & skip header
	//Opens the file for reading and defers closing it.
	//If opening fails, marks the job FAILED and returns
	f, err := os.Open(filePath)
	if err != nil {
		log.Printf("[jobs] failed to open CSV %s: %v", filePath, err)
		_, _ = pgPool.Exec(ctx, `UPDATE bulk_jobs SET status = 'FAILED', completed_at = NOW() WHERE id = $1`, jobID)
		return
	}
	defer f.Close()

	//Wraps the file in a streaming csv.Reader
	//and calls reader.Read() once to discard the
	//header row (e.g., city_id,name,address,logo_url).
	//If the file is empty or unreadable, marks the job FAILED and returns.
	reader := csv.NewReader(f)
	if _, err := reader.Read(); err != nil {
		_, _ = pgPool.Exec(ctx, `UPDATE bulk_jobs SET status = 'FAILED', completed_at = NOW() WHERE id = $1`, jobID)
		return
	}

	//Creates an in-memory CSV (errBuf) only for failed rows, and writes its header row
	var (
		errBuf       bytes.Buffer
		errWriter    = csv.NewWriter(&errBuf)
		totalRows    int
		successCount int
		failedCount  int
	)
	_ = errWriter.Write([]string{"city_id", "name", "address", "logo_url", "error"})

	const batchSize = 1000
	type theaterRow struct {
		rawCityID string
		cityID    int
		name      string
		address   string
		logoURL   string
	}
	pending := make([]theaterRow, 0, batchSize)

	flushBatch := func() {
		if len(pending) == 0 {
			return
		}
		batch := &pgx.Batch{}
		for _, row := range pending {
			batch.Queue(`
				INSERT INTO theaters (city_id, name, address, logo_url)
				VALUES ($1, $2, $3, NULLIF($4, ''))
			`, row.cityID, row.name, row.address, row.logoURL)
		}
		br := pgPool.SendBatch(ctx, batch)
		for _, row := range pending {
			if _, err := br.Exec(); err != nil {
				//checking the error list and updating the failed count which will be used further for csv generation
				failedCount++
				_ = errWriter.Write([]string{row.rawCityID, row.name, row.address, row.logoURL, formatBulkRowError(err)})
				continue
			}
			successCount++
		}
		_ = br.Close()
		pending = pending[:0]
	}

	//Reads one CSV line at a time until io.EOF.
	//If the row is malformed or missing the
	//3 required columns (city_id, name, address),
	//logs it to errWriter and moves to the next row
	for {
		rec, err := reader.Read()
		if err == io.EOF {
			break
		}
		totalRows++
		if err != nil || len(rec) < 3 {
			failedCount++
			_ = errWriter.Write([]string{"", "", "", "", "invalid or incomplete CSV row"})
			continue
		}
		//Parses and trims each column (logo_url is optional),
		//validates them, and records invalid rows in errWriter
		cityID, err := strconv.Atoi(strings.TrimSpace(rec[0]))
		name := strings.TrimSpace(rec[1])
		address := strings.TrimSpace(rec[2])
		logoURL := ""
		if len(rec) >= 4 {
			logoURL = strings.TrimSpace(rec[3])
		}
		//checking the error list and updating the failed count which will be used further for csv generation
		if err != nil || cityID <= 0 || name == "" || address == "" {
			failedCount++
			_ = errWriter.Write([]string{rec[0], name, address, logoURL, "invalid city_id, name, or address"})
			continue
		}

		pending = append(pending, theaterRow{
			rawCityID: rec[0],
			cityID:    cityID,
			name:      name,
			address:   address,
			logoURL:   logoURL,
		})
		if len(pending) == batchSize {
			flushBatch()
		}
	}
	flushBatch()
	errWriter.Flush()

	//Sets final status based on counts and updates bulk_jobs with the summary stats and completion timestamp.
	status := "COMPLETED"
	if failedCount > 0 && successCount == 0 {
		status = "FAILED"
	} else if failedCount > 0 {
		status = "COMPLETED_WITH_ERRORS"
	}

	_, _ = pgPool.Exec(ctx, `
		UPDATE bulk_jobs
		SET status = $1, total_rows = $2, success_count = $3, failed_count = $4, completed_at = NOW()
		WHERE id = $5
	`, status, totalRows, successCount, failedCount, jobID)

	//Attaches theater_import_errors.csv only
	//if at least one row failed, then sends
	//the summary email via SendGrid.
	// When ProcessBulkTheaterJob returns, f.Close()
	// runs first, then os.Remove(filePath) cleans up the CSV from ./uploads/
	summary := mailer.BulkJobSummary{
		JobId:        jobID,
		Status:       status,
		TotalRows:    totalRows,
		SuccessCount: successCount,
		FailedCount:  failedCount,
	}
	if failedCount > 0 {
		summary.ReportCSV = errBuf.Bytes()
		summary.ReportFilename = "theater_import_errors.csv"
	}

	if err := m.SendBulkJobNotification(adminEmail, summary); err != nil {
		log.Printf("[jobs] failed to send notification email for job %s: %v", jobID, err)
	}
}
