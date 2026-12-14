// Package paperless lädt Briefe in eine Paperless-ngx-Instanz hoch.
//
// Genutzt wird nur der dokumentierte Upload-Endpunkt
// POST /api/documents/post_document/ (multipart, Feld "document", optional
// title, created, tags, document_type) mit "Authorization: Token <token>".
// Paperless antwortet mit HTTP 200 und der UUID der Verarbeitungsaufgabe.
package paperless

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Client spricht eine Paperless-Instanz an.
type Client struct {
	BaseURL      string // z. B. http://paperless:8000
	Token        string
	Tags         []int // Tag-IDs, die jedes Dokument bekommt
	DocumentType int   // Dokumenttyp-ID, 0 = keiner
	HTTP         *http.Client
}

// Document ist ein hochzuladender Brief.
type Document struct {
	Filename string
	Data     []byte
	Title    string
	Created  string // YYYY-MM-DD, leer = Paperless ermittelt selbst
}

// New prüft die Einstellungen und liefert einen Client.
func New(baseURL, token string, tags []int, documentType int) (*Client, error) {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("Paperless-Adresse %q ist keine gültige http(s)-URL", baseURL)
	}
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("Paperless-Token fehlt")
	}
	return &Client{
		BaseURL:      strings.TrimRight(u.String(), "/"),
		Token:        strings.TrimSpace(token),
		Tags:         tags,
		DocumentType: documentType,
		HTTP:         &http.Client{Timeout: 2 * time.Minute},
	}, nil
}

// Upload übergibt ein Dokument und liefert die UUID der Verarbeitungsaufgabe.
func (c *Client) Upload(ctx context.Context, d Document) (string, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("document", d.Filename)
	if err != nil {
		return "", err
	}
	fw.Write(d.Data)
	if d.Title != "" {
		mw.WriteField("title", d.Title)
	}
	if d.Created != "" {
		mw.WriteField("created", d.Created)
	}
	for _, t := range c.Tags {
		mw.WriteField("tags", strconv.Itoa(t))
	}
	if c.DocumentType > 0 {
		mw.WriteField("document_type", strconv.Itoa(c.DocumentType))
	}
	if err := mw.Close(); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/documents/post_document/", &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Token "+c.Token)
	req.Header.Set("Accept", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("Paperless nicht erreichbar: %w", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if res.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(raw))
		if len(msg) > 300 {
			msg = msg[:300] + " …"
		}
		switch res.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return "", fmt.Errorf("Paperless lehnt den Token ab (HTTP %d): %s", res.StatusCode, msg)
		}
		return "", fmt.Errorf("Paperless antwortet mit HTTP %d: %s", res.StatusCode, msg)
	}
	// Die Antwort ist die Task-UUID als JSON-String.
	var task string
	if err := json.Unmarshal(raw, &task); err != nil {
		task = strings.Trim(strings.TrimSpace(string(raw)), `"`)
	}
	return task, nil
}

// ParseIDs liest eine Komma-Liste von IDs ("3, 7").
func ParseIDs(s string) ([]int, error) {
	var out []int
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		n, err := strconv.Atoi(p)
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("%q ist keine gültige ID", p)
		}
		out = append(out, n)
	}
	return out, nil
}

// CreatedDate macht aus einem Briefdatum TT.MM.JJJJ das ISO-Datum für Paperless.
func CreatedDate(d string) string {
	t, err := time.Parse("02.01.2006", strings.TrimSpace(d))
	if err != nil {
		return ""
	}
	return t.Format("2006-01-02")
}
