package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed documents/document.typ
var documentTyp []byte

//go:embed fonts/*.ttf
var fontFiles embed.FS

var errDocumentOverflow = errors.New("document text does not fit")

type taxLine struct {
	Name    string `json:"name"`
	Rate    *int   `json:"rate"`
	Reduced bool   `json:"reduced"`
	Amount  int64  `json:"amount"`
}

type taxTotal struct {
	Rate    *int  `json:"rate"`
	Reduced bool  `json:"reduced"`
	Amount  int64 `json:"amount"`
	Tax     int64 `json:"tax"`
}

type documentData struct {
	Kind           string     `json:"kind"`
	Number         string     `json:"number"`
	Design         string     `json:"design"`
	IssuedOn       string     `json:"issued_on"`
	Recipient      string     `json:"recipient"`
	Honorific      string     `json:"honorific"`
	Facility       string     `json:"facility"`
	Issuer         string     `json:"issuer"`
	Address        string     `json:"address"`
	Phone          string     `json:"phone"`
	Amount         int64      `json:"amount"`
	PaidOn         string     `json:"paid_on"`
	Note           string     `json:"note"`
	StayPeriod     string     `json:"stay_period"`
	Invoice        bool       `json:"invoice"`
	RegistrationNo string     `json:"registration_no"`
	Lines          []taxLine  `json:"lines"`
	Totals         []taxTotal `json:"totals"`
	CheckIn        string     `json:"check_in"`
	CheckOut       string     `json:"check_out"`
	Text           string     `json:"text"`
}

// Fonts are extracted once and reused; the temp directory is not personal data.
var (
	fontMu   sync.Mutex
	fontPath string
)

var fontNames = []string{"BIZUDPGothic-Bold.ttf", "BIZUDPGothic-Regular.ttf", "BIZUDPMincho-Regular.ttf"}

func fontsPresent(dir string) bool {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	for _, name := range fontNames {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil || !info.Mode().IsRegular() {
			return false
		}
	}
	return true
}

func fontDir() (string, error) {
	fontMu.Lock()
	defer fontMu.Unlock()
	if fontPath != "" && fontsPresent(fontPath) {
		return fontPath, nil
	}
	dir, err := os.MkdirTemp("", "hotel-frontdesk-fonts-")
	if err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	for _, name := range fontNames {
		data, err := fontFiles.ReadFile("fonts/" + name)
		if err != nil {
			_ = os.RemoveAll(dir)
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			_ = os.RemoveAll(dir)
			return "", err
		}
	}
	fontPath = dir
	return dir, nil
}

func renderDocument(ctx context.Context, data documentData) ([]byte, error) {
	payload, err := json.Marshal(data)
	if err != nil {
		return nil, errors.New("document encode failed")
	}

	dir, err := os.MkdirTemp("", "hotel-frontdesk-document-")
	if err != nil {
		return nil, errors.New("document temp failed")
	}
	defer os.RemoveAll(dir)
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, errors.New("document temp failed")
	}
	if err := os.WriteFile(filepath.Join(dir, "document.typ"), documentTyp, 0o600); err != nil {
		return nil, errors.New("document temp failed")
	}
	if err := os.WriteFile(filepath.Join(dir, "data.json"), payload, 0o600); err != nil {
		return nil, errors.New("document temp failed")
	}

	fonts, err := fontDir()
	if err != nil {
		return nil, errors.New("document font failed")
	}
	bin := os.Getenv("TYPST")
	if bin == "" {
		bin = "typst"
	}

	// Keep personal data out of argv/env; only the fixed compile paths are passed.
	runCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, bin,
		"compile",
		"--root", dir,
		"--ignore-system-fonts",
		"--font-path", fonts,
		filepath.Join(dir, "document.typ"),
		filepath.Join(dir, "out.pdf"),
	)
	var stderr bytes.Buffer
	cmd.Stdout = io.Discard
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if strings.Contains(stderr.String(), "DOCUMENT_OVERFLOW") {
			return nil, errDocumentOverflow
		}
		return nil, errors.New("typst failed")
	}

	pdf, err := os.ReadFile(filepath.Join(dir, "out.pdf"))
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF")) {
		return nil, errors.New("typst failed")
	}
	return pdf, nil
}
