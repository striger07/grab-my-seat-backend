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

	defer func() {
		if filePath != "" {
			if rmErr := os.Remove(filePath); rmErr != nil && !os.IsNotExist(rmErr) {
				log.Printf("[jobs] failed to delete temp CSV %s: %v", filePath, rmErr)
			}
		}
	}()

	f, err := os.Open(filePath)
	if err != nil {
		log.Printf("[jobs] failed to open CSV %s: %v", filePath, err)
		_, _ = pgPool.Exec(ctx, `UPDATE bulk_jobs SET status = 'FAILED', completed_at = NOW() WHERE id = $1`, jobID)
		return
	}
	defer f.Close()

	reader := csv.NewReader(f)
	if _, err := reader.Read(); err != nil {
		_, _ = pgPool.Exec(ctx, `UPDATE bulk_jobs SET status = 'FAILED', completed_at = NOW() WHERE id = $1`, jobID)
		return
	}

	var (
		errBuf       bytes.Buffer
		errWriter    = csv.NewWriter(&errBuf)
		totalRows    int
		successCount int
		failedCount  int
	)
	_ = errWriter.Write([]string{"city_id", "name", "address", "logo_url", "error"})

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

		cityID, err := strconv.Atoi(strings.TrimSpace(rec[0]))
		name := strings.TrimSpace(rec[1])
		address := strings.TrimSpace(rec[2])
		logoURL := ""
		if len(rec) >= 4 {
			logoURL = strings.TrimSpace(rec[3])
		}
		if err != nil || cityID <= 0 || name == "" || address == "" {
			failedCount++
			_ = errWriter.Write([]string{rec[0], name, address, logoURL, "invalid city_id, name, or address"})
			continue
		}

		_, err = pgPool.Exec(ctx, `
			INSERT INTO theaters (city_id, name, address, logo_url)
			VALUES ($1, $2, $3, NULLIF($4, ''))
		`, cityID, name, address, logoURL)
		if err != nil {
			failedCount++
			_ = errWriter.Write([]string{rec[0], name, address, logoURL, formatBulkRowError(err)})
			continue
		}
		successCount++
	}
	errWriter.Flush()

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
