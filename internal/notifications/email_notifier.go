package notifications

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"net/smtp"
	"os"
	"path/filepath"
	"strings"

	"watchtower/internal/models"
)

// EmailNotifier implements the Notifier interface to send emails with zipped logs.
type EmailNotifier struct {
	getConfig func() models.Config
}

// NewEmailNotifier creates a new Email plugin connected to live config.
func NewEmailNotifier(getConfig func() models.Config) *EmailNotifier {
	return &EmailNotifier{getConfig: getConfig}
}

func (e *EmailNotifier) Name() string {
	return "Email SMTP Notifier"
}

func (e *EmailNotifier) SendAlert(alert models.AlertData) error {
	cfg := e.getConfig().Alerting.Email
	
	// Skip if disabled or not properly configured
	if !cfg.Enabled || cfg.SMTPServer == "" || len(cfg.ToAddrs) == 0 {
		return nil
	}

	// 1. Zip the log files
	zipBuffer := new(bytes.Buffer)
	zipWriter := zip.NewWriter(zipBuffer)

	homeDir, _ := os.UserHomeDir()
	watchtowerDir := filepath.Join(homeDir, ".watchtower")

	files, err := os.ReadDir(watchtowerDir)
	if err == nil {
		for _, file := range files {
			if strings.HasPrefix(file.Name(), "history.jsonl") {
				filePath := filepath.Join(watchtowerDir, file.Name())
				_ = addFileToZip(zipWriter, filePath, file.Name())
			}
		}
	}
	zipWriter.Close()

	// 2. Build the Multipart MIME Email
	boundary := "watchtower-multipart-boundary"
	
	var msg bytes.Buffer
	msg.WriteString(fmt.Sprintf("From: %s\r\n", cfg.FromAddr))
	msg.WriteString(fmt.Sprintf("To: %s\r\n", strings.Join(cfg.ToAddrs, ",")))
	msg.WriteString("Subject: Watchtower Alert - Resource Threshold Breached\r\n")
	msg.WriteString("MIME-Version: 1.0\r\n")
	msg.WriteString(fmt.Sprintf("Content-Type: multipart/mixed; boundary=%s\r\n", boundary))
	msg.WriteString("\r\n")
	
	// Text Body
	msg.WriteString(fmt.Sprintf("--%s\r\n", boundary))
	msg.WriteString("Content-Type: text/plain; charset=\"utf-8\"\r\n\r\n")
	msg.WriteString("Watchtower Resource Alert!\r\n")
	msg.WriteString(fmt.Sprintf("Reason: %s\r\n\r\n", alert.Reason))
	
	if len(alert.Snapshot.Processes) > 0 {
		topHog := alert.Snapshot.Processes[0]
		msg.WriteString(fmt.Sprintf("Top Offender: %s (PID: %d)\r\n", topHog.Name, topHog.PID))
		msg.WriteString(fmt.Sprintf("CPU: %.1f%% | Memory: %.1f%%\r\n\r\n", topHog.CPUPercentage, topHog.MemPercentage))
	}
	msg.WriteString("Attached is a ZIP archive containing the recent daemon JSONL metrics logs for time-travel debugging.\r\n\r\n")

	// Zip Attachment
	msg.WriteString(fmt.Sprintf("--%s\r\n", boundary))
	msg.WriteString("Content-Type: application/zip\r\n")
	msg.WriteString("Content-Transfer-Encoding: base64\r\n")
	msg.WriteString("Content-Disposition: attachment; filename=\"watchtower_logs.zip\"\r\n\r\n")
	
	// Base64 encode and format into 76-character chunks (standard MIME)
	encodedZip := base64.StdEncoding.EncodeToString(zipBuffer.Bytes())
	for i := 0; i < len(encodedZip); i += 76 {
		end := i + 76
		if end > len(encodedZip) {
			end = len(encodedZip)
		}
		msg.WriteString(encodedZip[i:end] + "\r\n")
	}
	
	msg.WriteString(fmt.Sprintf("\r\n--%s--\r\n", boundary))

	// 3. Send Email
	var auth smtp.Auth
	if cfg.Username != "" {
		auth = smtp.PlainAuth("", cfg.Username, cfg.Password, cfg.SMTPServer)
	}
	addr := fmt.Sprintf("%s:%d", cfg.SMTPServer, cfg.SMTPPort)
	
	return smtp.SendMail(addr, auth, cfg.FromAddr, cfg.ToAddrs, msg.Bytes())
}

func addFileToZip(zipWriter *zip.Writer, filePath string, filename string) error {
	file, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer file.Close()

	w, err := zipWriter.Create(filename)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, file)
	return err
}
