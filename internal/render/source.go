package render

import (
	"bytes"
	"compress/zlib"
	"encoding/json"
	"errors"
	"io"

	"briefwerk/internal/letter"
)

// SourceFormat kennzeichnet die im PDF eingebetteten Quelldaten.
const SourceFormat = "briefwerk-letter"

// Source sind die aus einem PDF gelesenen Quelldaten.
type Source struct {
	Format  string          `json:"format"`
	Version int             `json:"version"`
	Letter  json.RawMessage `json:"letter"`
	Editor  json.RawMessage `json:"editor,omitempty"`
}

// ErrNoSource: Das PDF enthält keine Briefwerk-Quelldaten (z. B. ein flaches PDF).
var ErrNoSource = errors.New("das PDF enthält keine Briefwerk-Quelldaten (nur PDFs „mit Quelldaten“ lassen sich wiederherstellen)")

// ExtractSource sucht in einem von Briefwerk erzeugten PDF die eingebettete
// Datei briefwerk-quelle.json. Dafür werden alle Datenströme entpackt und auf
// das Briefwerk-Format geprüft; ein vollständiger PDF-Parser ist nicht nötig.
func ExtractSource(pdf []byte) (Source, error) {
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		return Source{}, errors.New("keine PDF-Datei")
	}
	rest := pdf
	for {
		i := bytes.Index(rest, []byte("stream"))
		if i < 0 {
			return Source{}, ErrNoSource
		}
		start := i + len("stream")
		// "endstream" enthält ebenfalls "stream"
		if i >= 3 && string(rest[i-3:i]) == "end" {
			rest = rest[start:]
			continue
		}
		if start < len(rest) && rest[start] == '\r' {
			start++
		}
		if start < len(rest) && rest[start] == '\n' {
			start++
		}
		end := bytes.Index(rest[start:], []byte("endstream"))
		if end < 0 {
			return Source{}, ErrNoSource
		}
		data := rest[start : start+end]
		rest = rest[start+end:]
		if src, ok := tryStream(data); ok {
			return src, nil
		}
	}
}

func tryStream(data []byte) (Source, bool) {
	candidates := [][]byte{data}
	if zr, err := zlib.NewReader(bytes.NewReader(data)); err == nil {
		// Obergrenze gegen "Zip-Bomben"
		if raw, err := io.ReadAll(io.LimitReader(zr, 8<<20)); err == nil || len(raw) > 0 {
			candidates = append(candidates, raw)
		}
	}
	for _, c := range candidates {
		c = bytes.TrimSpace(c)
		if len(c) == 0 || c[0] != '{' || !bytes.Contains(c, []byte(SourceFormat)) {
			continue
		}
		var src Source
		if json.Unmarshal(c, &src) == nil && src.Format == SourceFormat && len(src.Letter) > 0 {
			return src, true
		}
	}
	return Source{}, false
}

// ParseSourceLetter prüft die Briefdaten aus einer Quelle.
func (s Source) ParseLetter() (letter.Letter, error) {
	return letter.Parse(s.Letter)
}
