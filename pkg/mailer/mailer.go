package mailer

import (
	"encoding/base64"
	"fmt"

	"github.com/sendgrid/sendgrid-go"
	"github.com/sendgrid/sendgrid-go/helpers/mail"
)

// Holds your SendGrid API key, sender email address, and sender display name
type Mailer struct {
	apiKey    string
	fromEmail string
	fromName  string
}

type BulkJobSummary struct {
	JobId          string
	Status         string
	TotalRows      int
	SuccessCount   int
	FailedCount    int
	Errors         []string
	ReportCSV      []byte
	ReportFilename string
}

func NewMailer(apiKey, fromEmail string) *Mailer {
	return &Mailer{
		apiKey:    apiKey,
		fromEmail: fromEmail,
		fromName:  "Grab My Seat",
	}
}

func (m *Mailer) SendBulkJobNotification(toEmail string, summary BulkJobSummary) error {
	if m.apiKey == "" || m.fromEmail == "" {
		return fmt.Errorf("sendgrid credentials not configured")
	}

	from := mail.NewEmail(m.fromName, m.fromEmail)
	to := mail.NewEmail("Admin", toEmail)
	subject := fmt.Sprintf("Grab My Seat: Bulk Theater Import %s", summary.Status)

	var errorNote string
	var plainText string
	if len(summary.ReportCSV) > 0 {
		errorNote = "<p>Please find the attached CSV file containing only the failed rows and their error details.</p>"
		plainText = fmt.Sprintf(
			"Your bulk theater import finished with errors (status: %s).\nTotal rows: %d\nCreated: %d\nFailed: %d\nPlease see the attached CSV for the failed rows and error details.\n",
			summary.Status, summary.TotalRows, summary.SuccessCount, summary.FailedCount,
		)
	} else {
		plainText = fmt.Sprintf(
			"Your bulk theater import finished successfully (status: %s).\nTotal rows: %d\nCreated: %d\nFailed: %d\n",
			summary.Status, summary.TotalRows, summary.SuccessCount, summary.FailedCount,
		)
	}

	htmlContent := fmt.Sprintf(`
		<h2>Bulk Theater Import Update</h2>
		<p><strong>Status:</strong> %s</p>
		<ul>
			<li><strong>Total Rows:</strong> %d</li>
			<li><strong>Successfully Created:</strong> %d</li>
			<li><strong>Failed:</strong> %d</li>
		</ul>
		%s
	`, summary.Status, summary.TotalRows, summary.SuccessCount, summary.FailedCount, errorNote)

	message := mail.NewSingleEmail(from, subject, to, plainText, htmlContent)

	if len(summary.ReportCSV) > 0 {
		filename := summary.ReportFilename
		if filename == "" {
			filename = "theater_import_errors.csv"
		}
		attachment := mail.NewAttachment()
		attachment.SetContent(base64.StdEncoding.EncodeToString(summary.ReportCSV))
		attachment.SetType("text/csv")
		attachment.SetFilename(filename)
		attachment.SetDisposition("attachment")
		message.AddAttachment(attachment)
	}

	client := sendgrid.NewSendClient(m.apiKey)
	resp, err := client.Send(message)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("sendgrid error: status %d, body: %s", resp.StatusCode, resp.Body)
	}
	return nil
}
