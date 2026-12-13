package placeholder

import (
	"reflect"
	"testing"
)

func TestKey(t *testing.T) {
	for in, want := range map[string]string{
		"heute":                 "heute",
		" Empfänger.Anrede ":    "empfaenger.anrede",
		"empfaenger.Kunden-Nr.": "empfaenger.kunden_nr",
		"Kunden Nr":             "kunden_nr",
		"absender . name":       "absender.name",
		"Straße":                "strasse",
	} {
		if got := Key(in); got != want {
			t.Errorf("Key(%q) = %q, erwartet %q", in, got, want)
		}
	}
}

func TestExpand(t *testing.T) {
	vars := map[string]string{"heute": "13.12.2026", "empfaenger.anrede": "Sehr geehrte Frau Beispiel,", "empfaenger.kunden_nr": "K-1"}
	var r Result
	got := r.Expand("{{ Empfänger.Anrede }} Stand {{heute}}, Kd. {{empfaenger.Kunden-Nr.}}{{empfaenger.vertrag}} {{foo}}", vars)
	want := "Sehr geehrte Frau Beispiel, Stand 13.12.2026, Kd. K-1 {{foo}}"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	if !reflect.DeepEqual(r.Empty, []string{"{{empfaenger.vertrag}}"}) || !reflect.DeepEqual(r.Unknown, []string{"{{foo}}"}) {
		t.Fatalf("Result = %+v", r)
	}
	if got := r.Expand("ohne Platzhalter {x}", vars); got != "ohne Platzhalter {x}" {
		t.Fatal(got)
	}
}
