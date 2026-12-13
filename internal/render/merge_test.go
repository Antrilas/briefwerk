package render

import (
	"context"
	"testing"
)

func TestMerge(t *testing.T) {
	r := newTestRenderer(t)
	ctx := context.Background()
	one := sample("B")
	two := sample("A")
	two.Body += "\n\n<pagebreak>\n\nZweite Seite"
	a, err := r.Render(ctx, one, ModeFlat)
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.Render(ctx, two, ModeSource)
	if err != nil {
		t.Fatal(err)
	}
	if PageCount(a) != 1 || PageCount(b) != 2 {
		t.Fatalf("Seitenzahl: %d %d", PageCount(a), PageCount(b))
	}
	merged, err := r.Merge(ctx, [][]byte{a, b})
	if err != nil {
		t.Fatal(err)
	}
	if PageCount(merged) != 3 {
		t.Fatalf("zusammengefügt: %d Seiten", PageCount(merged))
	}
	// Das Druck-PDF enthält keine Quelldaten, auch wenn ein Brief welche hatte
	if _, err := ExtractSource(merged); err == nil {
		t.Fatal("Druck-PDF enthält Quelldaten")
	}
}
