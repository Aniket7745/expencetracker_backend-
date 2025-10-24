package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/otiai10/gosseract/v2"
)

type Receipt struct {
	ID      int    `json:"id"`
	Date    string `json:"date"`
	Time    string `json:"time"`
	Vendor  string `json:"vendor"`
	Total   int    `json:"total"`
	RawText string `json:"raw_text"`
}

var counter = 1

func main() {
	http.HandleFunc("/upload", uploadHandler)

	fmt.Println("Server running on :8080")
	log.Fatal(http.ListenAndServe(":8080", nil))
}

func uploadHandler(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(50 << 20); err != nil { // max 50MB
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	files := r.MultipartForm.File["images"]
	if len(files) == 0 {
		http.Error(w, "No images uploaded", http.StatusBadRequest)
		return
	}

	client := gosseract.NewClient()
	defer client.Close()

	var receipts []Receipt

	for _, fileHeader := range files {
		file, err := fileHeader.Open()
		if err != nil {
			log.Println("Failed to open file:", err)
			continue
		}

		// Save temporarily
		tempPath := filepath.Join(os.TempDir(), fileHeader.Filename)
		out, _ := os.Create(tempPath)
		io.Copy(out, file)
		file.Close()
		out.Close()

		// OCR
		client.SetImage(tempPath)
		text, err := client.Text()
		if err != nil {
			log.Println("OCR failed:", err)
			os.Remove(tempPath)
			continue
		}

		date, timeStr, vendor, total := parseReceipt(text)

		receipt := Receipt{
			ID:      counter,
			Date:    date,
			Time:    timeStr,
			Vendor:  vendor,
			Total:   total,
			RawText: text,
		}
		counter++

		receipts = append(receipts, receipt)

		os.Remove(tempPath)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(receipts)
}

// parseReceipt extracts date, time, vendor, total from raw OCR text
func parseReceipt(text string) (date, timeStr, vendor string, total int) {
	lines := strings.Split(text, "\n")

	for i, line := range lines {
		line = strings.TrimSpace(line)

		// --- Time + Date ---
		timeDateRe := regexp.MustCompile(`(?i)(\d{1,2}:\d{2}\s*(?:am|pm))\s*on\s*(\d{1,2}\s+[A-Za-z]{3,9}\s+20\d{2})`)
		if matches := timeDateRe.FindStringSubmatch(line); len(matches) == 3 {
			timeStr = matches[1]
			date = matches[2]
		}

		// --- Vendor + Amount ---
		if strings.HasPrefix(strings.ToLower(line), "paid to") && i+1 < len(lines) {
			vendorLine := strings.TrimSpace(lines[i+1])
			vendorLine = strings.Trim(vendorLine, "‘' ")

			// Extract first number as total
			amountRe := regexp.MustCompile(`([0-9]{1,6}(?:\.\d{1,2})?)`)
			if matches := amountRe.FindStringSubmatch(vendorLine); len(matches) == 2 {
				val := strings.ReplaceAll(matches[1], ",", "")
				if f, err := strconv.ParseFloat(val, 64); err == nil {
					total = int(f)
				}
			}

			// Clean vendor name
			vendorLine = regexp.MustCompile(`[0-9]+`).ReplaceAllString(vendorLine, "")
			vendor = strings.TrimSpace(vendorLine)
		}
	}

	return date, timeStr, vendor, total
}
