//go:build !console

package main

import (
	"fmt"
	"net/http"
	"os/exec"
	"strings"
)

func ocrAvailable() (bool, string) {
	p, err := exec.LookPath("tesseract")
	if err != nil {
		return false, "Tesseract CLI not found on PATH; digital PDF text extraction (scan_pdf.go) remains active."
	}
	return true, p
}

func runLocalTesseract(imagePath string) (string, error) {
	ok, path := ocrAvailable()
	if !ok {
		return "", fmt.Errorf("%s", path)
	}
	out, err := exec.Command(path, imagePath, "stdout", "--psm", "6").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func ocrStatusHandler(w http.ResponseWriter, r *http.Request) {
	ok, info := ocrAvailable()
	writeJSON(w, map[string]interface{}{
		"ok":                true,
		"digital_pdf_ready": true,
		"tesseract_ready":   ok,
		"tesseract_info":    info,
		"note":              "Uses pure-Go scan_pdf.go for born-digital PDFs and optional local Tesseract CLI for scanned images (zero paid APIs).",
	})
}
