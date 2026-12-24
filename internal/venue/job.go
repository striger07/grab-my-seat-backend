package venue

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/mail"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"movie-booking-backend/internal/jobs"
	"movie-booking-backend/pkg/mailer"
)

type BulkTheaterRow struct {
	CityID  int    `json:"city_id"`
	Name    string `json:"name"`
	Address string `json:"address"`
	LogoURL string `json:"logo_url"`
}

// Handler: POST /api/v1/theaters/bulk-upload (AdminRequired)
// Expects multipart/form-data with fields: "file" (.csv) and "email"
func (h *VenueHandler) BulkUploadTheaters(c *gin.Context) {
	// Firstly we check that email is in its correct format or not
	adminEmail := strings.TrimSpace(c.PostForm("email"))
	if _, err := mail.ParseAddress(adminEmail); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "A valid notification email is required"})
		return
	}

	// Then we check if admin uploaded file or not
	fileHeader, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "CSV file is required"})
		return
	}

	// Then we open the file
	file, err := fileHeader.Open()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to open uploaded file"})
		return
	}
	// If you open the file it's your responsibility to close the file
	defer file.Close()

	// Then if file is opened then parsing will be done
	rows, err := parseTheatersCSV(file)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if len(rows) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "CSV file contains no data rows"})
		return
	}

	// We have got all the things from parseTheatersCSV function; convert Go format to JSON format
	payloadBytes, _ := json.Marshal(rows)

	// Running a query to bulk_jobs to enter the details
	var jobID string
	err = h.Service.DB.QueryRow(c.Request.Context(), `
		INSERT INTO bulk_jobs (job_type, admin_email, status, total_rows, payload)
		VALUES ('THEATER_IMPORT', $1, 'PENDING', $2, $3)
		RETURNING id::text
	`, adminEmail, len(rows), payloadBytes).Scan(&jobID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create import job"})
		return
	}

	// Push job ID onto Redis queue using shared internal/jobs infrastructure
	if err := jobs.Enqueue(c.Request.Context(), h.Service.RDB, jobs.QueueBulkTheaters, jobID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to enqueue import job"})
		return
	}

	// After successful enqueue we send 202 Accepted
	c.JSON(http.StatusAccepted, gin.H{
		"message":    "Bulk import job queued. You will receive an email when it completes.",
		"job_id":     jobID,
		"status":     "PENDING",
		"total_rows": len(rows),
		"email":      adminEmail,
	})
}

// Expected CSV header: city_id,name,address,logo_url
func parseTheatersCSV(r io.Reader) ([]BulkTheaterRow, error) {
	// Create a reader for reading a CSV
	reader := csv.NewReader(r)
	records, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("invalid CSV format: %w", err)
	}
	if len(records) < 2 {
		return nil, fmt.Errorf("CSV must include a header row and at least one theater row")
	}

	// As file is in CSV format we have to convert it to Go format, so we create a slice of rows
	var rows []BulkTheaterRow
	for i, rec := range records[1:] {
		// city_id, name, and address are mandatory; logo_url is optional
		if len(rec) < 3 {
			return nil, fmt.Errorf("row %d is missing required columns (city_id,name,address)", i+2)
		}
		cityID, err := strconv.Atoi(strings.TrimSpace(rec[0]))
		if err != nil || cityID <= 0 {
			return nil, fmt.Errorf("row %d has invalid city_id", i+2)
		}
		logoURL := ""
		if len(rec) >= 4 {
			logoURL = strings.TrimSpace(rec[3])
		}
		rows = append(rows, BulkTheaterRow{
			CityID:  cityID,
			Name:    strings.TrimSpace(rec[1]),
			Address: strings.TrimSpace(rec[2]),
			LogoURL: logoURL,
		})
	}
	return rows, nil
}

// ProcessBulkTheaterJob executes one bulk theater import job
// from start to finish when dispatched by internal/jobs.Worker.
func ProcessBulkTheaterJob(ctx context.Context, db *pgxpool.Pool, m *mailer.Mailer, jobID string) {
	var adminEmail string
	var payloadBytes []byte

	// Marks the job as PROCESSING and fetches the notification email and JSON payload
	err := db.QueryRow(ctx, `
		UPDATE bulk_jobs
		SET status = 'PROCESSING'
		WHERE id = $1
		RETURNING admin_email, payload
	`, jobID).Scan(&adminEmail, &payloadBytes)
	if err != nil {
		log.Printf("Bulk job %s fetch error: %v", jobID, err)
		return
	}

	var rows []BulkTheaterRow
	// Converts payloadBytes (JSON) back into a Go slice
	if err := json.Unmarshal(payloadBytes, &rows); err != nil {
		_, _ = db.Exec(ctx, `UPDATE bulk_jobs SET status = 'FAILED', completed_at = NOW() WHERE id = $1`, jobID)
		return
	}

	// Sets up the in-memory error CSV
	var csvBuf bytes.Buffer
	csvWriter := csv.NewWriter(&csvBuf)
	_ = csvWriter.Write([]string{"city_id", "name", "address", "logo_url", "error"})

	successCount := 0
	var rowErrors []string

	for i, row := range rows {
		// For each theater, insert into theaters table
		_, err := db.Exec(ctx, `
			INSERT INTO theaters (city_id, name, address, logo_url, status)
			VALUES ($1, $2, $3, NULLIF($4, ''), 'ACTIVE')
		`, row.CityID, row.Name, row.Address, row.LogoURL)

		if err != nil {
			errMsg := formatBulkRowError(err)
			rowErrors = append(rowErrors, fmt.Sprintf("Row %d (%s): %s", i+2, row.Name, errMsg))

			// Write ONLY failed rows to the CSV
			_ = csvWriter.Write([]string{
				strconv.Itoa(row.CityID),
				row.Name,
				row.Address,
				row.LogoURL,
				errMsg,
			})
			continue
		}
		successCount++
	}
	csvWriter.Flush()

	// Calculates the final status & saves job results
	failedCount := len(rowErrors)
	status := "COMPLETED"
	if failedCount > 0 && successCount == 0 {
		status = "FAILED"
	} else if failedCount > 0 {
		status = "COMPLETED_WITH_ERRORS"
	}

	errorReportBytes, _ := json.Marshal(rowErrors)
	_, err = db.Exec(ctx, `
		UPDATE bulk_jobs
		SET status = $1, success_count = $2, failed_count = $3, error_report = $4, completed_at = NOW()
		WHERE id = $5
	`, status, successCount, failedCount, errorReportBytes, jobID)
	if err != nil {
		log.Printf("Bulk job %s update error: %v", jobID, err)
	}

	var reportCSV []byte
	var reportFilename string
	if failedCount > 0 {
		reportCSV = csvBuf.Bytes()
		reportFilename = "theater_import_errors.csv"
	}

	// Send the SendGrid Notification Email
	err = m.SendBulkJobNotification(adminEmail, mailer.BulkJobSummary{
		JobId:          jobID,
		Status:         status,
		TotalRows:      len(rows),
		SuccessCount:   successCount,
		FailedCount:    failedCount,
		Errors:         rowErrors,
		ReportCSV:      reportCSV,
		ReportFilename: reportFilename,
	})
	if err != nil {
		log.Printf("Bulk job %s SendGrid email error: %v", jobID, err)
	}
}

func formatBulkRowError(err error) string {
	errStr := err.Error()
	switch {
	case strings.Contains(errStr, "23505"):
		return "Duplicate theater: already exists in this city/address"
	case strings.Contains(errStr, "23503"):
		return "Invalid city_id: city does not exist"
	default:
		return errStr
	}
}
