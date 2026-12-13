package render

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestExtractSourceRoundTrip(t *testing.T) {
	r := newTestRenderer(t)
	l := sample("B")
	l.Draft = json.RawMessage(`{"templateId":2,"fields":{"subject":"Kündigung"}}`)

	pdf, err := r.Render(context.Background(), l, ModeSource)
	if err != nil {
		t.Fatal(err)
	}
	src, err := ExtractSource(pdf)
	if err != nil {
		t.Fatal(err)
	}
	got, err := src.ParseLetter()
	if err != nil || got.Subject != l.Subject {
		t.Fatalf("Brief: %v %q", err, got.Subject)
	}
	var draft map[string]any
	if json.Unmarshal(src.Editor, &draft) != nil || draft["templateId"] != float64(2) {
		t.Fatalf("Entwurf: %s", src.Editor)
	}

	flat, err := r.Render(context.Background(), l, ModeFlat)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ExtractSource(flat); !errors.Is(err, ErrNoSource) {
		t.Fatalf("flaches PDF: %v", err)
	}
	if _, err := ExtractSource([]byte("kein pdf")); err == nil {
		t.Fatal("erwartet Fehler")
	}
}
