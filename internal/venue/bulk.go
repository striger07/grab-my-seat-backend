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
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"movie-booking-backend/pkg/mailer"
)

const BulkTheaterQueueKey = "queue:bulk_theaters"

type BulkTheaterRow struct {
	CityID  int    `json:"city_id"`
	Name    string `json:"name"`
	Address string `json:"address"`
	LogoURL string `json:"logo_url"`
}

// Handler: POST /api/v1/theaters/bulk-upload (AdminRequired)
// Expects multipart/form-data with fields: "file" (.csv) and "email"
func (h *VenueHandler) BulkUploadTheaters(c *gin.Context) {
	//firstly we check that email is in its correct format or not
	adminEmail := strings.TrimSpace(c.PostForm("email"))
	if _, err := mail.ParseAddress(adminEmail); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "A valid notification email is required"})
		return
	}
	//then we check if admin uploaded file or not
	fileHeader, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "CSV file is required"})
		return
	}
	//then we open the file
	file, err := fileHeader.Open()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to open uploaded file"})
		return
	}
	// if you open the file its your responsibility to close the file
	defer file.Close()

	//then if file is opened then parsing will be done
	rows, err := parseTheatersCSV(file)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if len(rows) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "CSV file contains no data rows"})
		return
	}
	//we have got all the things from parsetheatre function
	//converts go format to json format
	payloadBytes, _ := json.Marshal(rows)

	//running a query to bulk_jobs to enter the details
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

	// Push job ID onto Redis queue
	//LPush(...) — Stands for Left Push.
	// It adds jobID to the front (left side) of a Redis list named BulkTheaterQueueKey
	if err := h.Service.RDB.LPush(c.Request.Context(), BulkTheaterQueueKey, jobID).Err(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to enqueue import job"})
		return
	}
	//after successful completion we will send this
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
	//create a reader for reading a csv
	reader := csv.NewReader(r)
	records, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("invalid CSV format: %w", err)
	}
	if len(records) < 2 {
		return nil, fmt.Errorf("CSV must include a header row and at least one theater row")
	}
	//as file is in csv format we have to convert it to go format
	// so we have created a slice of rows
	var rows []BulkTheaterRow
	for i, rec := range records[1:] {
		//if all the inputs are not present that is cityid name address and logourl then
		//we will return the error
		// as cityid name address are mandatary
		// if user dont provide any logourl then we simply mark it as empty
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

// Background Worker: started once in cmd/main.go
// it runs quietly in the background for the entire lifetime of your server
// StartBulkTheaterWorker is the long-running background listener
//
//	that continuously watches your Redis queue
//
// and picks up bulk CSV import jobs one by one so they get processed asynchronously
func StartBulkTheaterWorker(ctx context.Context, db *pgxpool.Pool, rdb *redis.Client, m *mailer.Mailer) {
	log.Println("Bulk theater worker listening on Redis queue:", BulkTheaterQueueKey)
	//An infinite loop so the worker never exits
	// after finishing one job—it immediately goes
	// back to waiting for the next upload
	for {
		//BRPop stands for Blocking Right Pop
		//It sits and waits efficiently
		// (using virtually zero CPU) until a jobID
		// appears in the queue:bulk_theaters Redis list
		//The 0 means block forever (no timeout) until a job arrives
		//When your HTTP handler calls LPush,
		// BRPop immediately wakes up and returns
		//  a 2-element slice: [queueName, jobID]
		res, err := rdb.BRPop(ctx, 0, BulkTheaterQueueKey).Result()
		if err != nil {
			//When you stop your server (Ctrl + C),
			// ctx gets cancelled, BRPop returns an error,
			// and this check lets the worker exit cleanly instead of looping forever
			if ctx.Err() != nil {
				return
			}
			//If Redis temporarily disconnects or blips,
			// the worker logs the error, waits 2 seconds
			//(so it doesn't spam logs in a tight loop), and retries
			log.Println("Bulk worker Redis BRPop error:", err)
			time.Sleep(2 * time.Second)
			continue
		}
		//A quick safety guard making sure
		//  Redis actually returned both the queue name (res[0]) and the value (res[1])
		if len(res) < 2 {
			continue
		}
		jobID := res[1]
		processBulkTheaterJob(ctx, db, m, jobID)
	}
}

// processBulkTheaterJob is the core function that
// executes one bulk theater import job
// from start to finish after the worker pulls its jobID from Redis
func processBulkTheaterJob(ctx context.Context, db *pgxpool.Pool, m *mailer.Mailer, jobID string) {
	var adminEmail string
	var payloadBytes []byte
	//This marks the job as in progress
	// and grabs the notification email
	// and the JSON array of parsed theater
	// rows in a single database query.
	// If the job isn't found or the query fails,
	// it logs the error and exits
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
	//Converts payloadBytes (JSON) back into a Go slice
	//If the JSON is corrupted or unreadable, it marks the job FAILED in PostgreSQL
	if err := json.Unmarshal(payloadBytes, &rows); err != nil {
		_, _ = db.Exec(ctx, `UPDATE bulk_jobs SET status = 'FAILED', completed_at = NOW() WHERE id = $1`, jobID)
		return
	}

	//Sets up the in-memory error CSV
	var csvBuf bytes.Buffer
	csvWriter := csv.NewWriter(&csvBuf)
	_ = csvWriter.Write([]string{"city_id", "name", "address", "logo_url", "error"})

	successCount := 0
	var rowErrors []string

	for i, row := range rows {
		//For each theater, it runs INSERT INTO theaters
		_, err := db.Exec(ctx, `
			INSERT INTO theaters (city_id, name, address, logo_url, status)
			VALUES ($1, $2, $3, NULLIF($4, ''), 'ACTIVE')
		`, row.CityID, row.Name, row.Address, row.LogoURL)

		if err != nil {
			//now the entries that failed to update in postgres
			//we have to write it in csv file(that will be sent to admin's mail)
			//so formatbulkeerror will take that err and checks which error matches
			//with the errors as we have write it in csv
			errMsg := formatBulkRowError(err)
			rowErrors = append(rowErrors, fmt.Sprintf("Row %d (%s): %s", i+2, row.Name, errMsg))

			// Write ONLY failed rows to the CSV
			_ = csvWriter.Write([]string{
				//itoa converts integer to string
				//as we have to store string inside csv
				//so cityid(int) should be converted back to string
				strconv.Itoa(row.CityID),
				row.Name,
				row.Address,
				row.LogoURL,
				errMsg,
			})
			continue
		}
		//if a row get written in postgres then update successcount
		successCount++
	}
	//Calls csvWriter.Flush() after the loop so all buffered rows are actually written into csvBuf
	csvWriter.Flush()

	//Calculates the final status & saves job results
	//now if the job has succe
	failedCount := len(rowErrors)
	status := "COMPLETED"
	//COMPLETED: Zero errors—every theater row was inserted.
	// FAILED: Every single row failed
	//COMPLETED_WITH_ERRORS: A mix—some theaters were created, and some failed.
	if failedCount > 0 && successCount == 0 {
		status = "FAILED"
	} else if failedCount > 0 {
		status = "COMPLETED_WITH_ERRORS"
	}
	//It converts the rowErrors slice into JSON and
	// updates the bulk_jobs row in the database
	// with the final status, the success/failure counts,
	//  the error list, and the current timestamp (NOW()) for completed_at
	errorReportBytes, _ := json.Marshal(rowErrors)
	_, err = db.Exec(ctx, `
		UPDATE bulk_jobs
		SET status = $1, success_count = $2, failed_count = $3, error_report = $4, completed_at = NOW()
		WHERE id = $5
	`, status, successCount, failedCount, errorReportBytes, jobID)
	if err != nil {
		log.Printf("Bulk job %s update error: %v", jobID, err)
	}
	//If at least one row failed,
	// it grabs the raw bytes from
	// csvBuf (which only holds the failed
	// rows and their error reasons)
	// and sets the attachment filename
	// to theater_import_errors.csv.
	// If all rows succeeded, both stay empty
	// (nil and ""), so no file will be attached.
	var reportCSV []byte
	var reportFilename string
	if failedCount > 0 {
		reportCSV = csvBuf.Bytes()
		reportFilename = "theater_import_errors.csv"
	}

	// Send the SendGrid Notification Email
	//Finally, it always calls the mailer to email adminEmail
	// with the summary counts
	// (TotalRows, SuccessCount, FailedCount, Status)
	// . Because mailer.go checks if
	// len(summary.ReportCSV) > 0, the email
	// will include the theater_import_errors.csv
	//  attachment only when errors occurred,
	// and send a plain summary email when everything succeeded.
	// If SendGrid returns an error, it logs it instead of crashing the worker.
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
	//checking the error the entry was causing
	errStr := err.Error()
	switch {
	//if it has duplicate values existing theatre
	case strings.Contains(errStr, "23505"):
		return "Duplicate theater: already exists in this city/address"
	//if the city does not exist
	case strings.Contains(errStr, "23503"):
		return "Invalid city_id: city does not exist"
	default:
		return errStr
	}
}
