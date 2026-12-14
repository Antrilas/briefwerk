package paperless

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestUpload(t *testing.T) {
	var got struct {
		auth, path, file, title, created, docType string
		tags                                      []string
		data                                      []byte
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.auth = r.Header.Get("Authorization")
		got.path = r.URL.Path
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		f, h, err := r.FormFile("document")
		if err != nil {
			t.Fatal(err)
		}
		got.file = h.Filename
		got.data, _ = io.ReadAll(f)
		got.title = r.FormValue("title")
		got.created = r.FormValue("created")
		got.docType = r.FormValue("document_type")
		got.tags = r.MultipartForm.Value["tags"]
		w.Write([]byte(`"2f8b6a3c-1111-4c3a-9d0e-123456789abc"`))
	}))
	defer ts.Close()

	c, err := New(ts.URL+"/", "geheim", []int{3, 7}, 5)
	if err != nil {
		t.Fatal(err)
	}
	task, err := c.Upload(context.Background(), Document{Filename: "brief.pdf", Data: []byte("%PDF-x"), Title: "Kündigung", Created: "2026-12-14"})
	if err != nil {
		t.Fatal(err)
	}
	if task != "2f8b6a3c-1111-4c3a-9d0e-123456789abc" {
		t.Errorf("task = %q", task)
	}
	if got.auth != "Token geheim" || got.path != "/api/documents/post_document/" {
		t.Errorf("auth/path = %q %q", got.auth, got.path)
	}
	if got.file != "brief.pdf" || string(got.data) != "%PDF-x" || got.title != "Kündigung" || got.created != "2026-12-14" || got.docType != "5" {
		t.Errorf("Felder: %+v", got)
	}
	if !reflect.DeepEqual(got.tags, []string{"3", "7"}) {
		t.Errorf("tags = %v", got.tags)
	}
}

func TestUploadError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"detail":"Ungültiges Token."}`, http.StatusUnauthorized)
	}))
	defer ts.Close()
	c, _ := New(ts.URL, "falsch", nil, 0)
	_, err := c.Upload(context.Background(), Document{Filename: "a.pdf", Data: []byte("x")})
	if err == nil || !strings.Contains(err.Error(), "Token") || !strings.Contains(err.Error(), "401") {
		t.Fatalf("err = %v", err)
	}
}

func TestNewAndHelpers(t *testing.T) {
	if _, err := New("paperless:8000", "x", nil, 0); err == nil {
		t.Error("URL ohne Schema akzeptiert")
	}
	if _, err := New("http://p", " ", nil, 0); err == nil {
		t.Error("leerer Token akzeptiert")
	}
	ids, err := ParseIDs(" 3, 7 ,")
	if err != nil || !reflect.DeepEqual(ids, []int{3, 7}) {
		t.Errorf("ParseIDs = %v %v", ids, err)
	}
	if _, err := ParseIDs("3,abc"); err == nil {
		t.Error("ungültige ID akzeptiert")
	}
	if CreatedDate("14.12.2026") != "2026-12-14" || CreatedDate("morgen") != "" {
		t.Error("CreatedDate")
	}
}
