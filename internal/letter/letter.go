// Package letter beschreibt einen Brief so, wie ihn das Typst-Layout erwartet.
package letter

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"briefwerk/internal/placeholder"
)

// Grenzen nach DIN 5008.
const (
	MaxAddressLines = 6 // Anschriftzone
	MaxNoteLines    = 3 // Zusatz- und Vermerkzone (neben der Rücksendeangabe)
	MaxRefLineItems = 3 // Bezugszeichenzeile: drei Spalten + Datum
)

// Briefarten: ein normaler Brief oder ein Adressblatt (nur Anschrift, z. B.
// als Deckblatt für zurückgeschickte Formulare im Fensterumschlag).
const (
	KindLetter = ""
	KindSheet  = "sheet"
)

type Letter struct {
	// Kind: KindLetter oder KindSheet.
	Kind       string     `json:"kind,omitempty"`
	Layout     Layout     `json:"layout"`
	Sender     Sender     `json:"sender"`
	Recipient  Recipient  `json:"recipient"`
	Info       []InfoItem `json:"info"`
	Date       string     `json:"date"`
	Subject    string     `json:"subject"`
	Salutation string     `json:"salutation"`
	Body       string     `json:"body"`
	Closing    string     `json:"closing"`
	Signature  Signature  `json:"signature"`
	Enclosures []string   `json:"enclosures"`
	Copies     []string   `json:"copies"`
	// Postage: Internetmarke mit Anschrift statt Rücksendeangabe und
	// Anschrift. Nur der Server setzt ein Bild; vom Aufrufer zählt nur
	// "vorhanden" (dann zeigt die Vorschau einen Platzhalter).
	Postage *Postage `json:"postage,omitempty"`
	// Vars sind die Werte für Platzhalter wie {{empfaenger.anrede}}. Sie
	// werden in Normalize eingesetzt und danach verworfen.
	Vars map[string]string `json:"vars,omitempty"`
	// TemplateID: Vorlage, mit der der Brief erstellt wurde (nur zur Information).
	TemplateID *int64 `json:"template-id,omitempty"`
	// Output wird vom Renderer gesetzt, nicht vom Aufrufer.
	Output Output `json:"output"`
	// Draft ist der Entwurf der Oberfläche; er wird im Quell-PDF mit
	// eingebettet, damit sich der Brief vollständig wiederherstellen lässt.
	Draft json.RawMessage `json:"-"`
	// Warnings sind Hinweise aus Normalize (z. B. leere Platzhalter).
	Warnings []string `json:"-"`
	// unknown: unbekannte Platzhalter (Fehler in Validate)
	unknown []string
	// Files sind zusätzliche Dateien im Render-Verzeichnis (Logo, Unterschrift),
	// Schlüssel relativ zur Wurzel, z. B. "assets/logo.png". Vom Server gesetzt.
	Files map[string][]byte `json:"-"`
}

type Layout struct {
	// Name des Layouts: "din5008" (eingebaut) oder ein Ordner unter /data/layouts.
	Name string `json:"name,omitempty"`
	Form string `json:"form"` // "A" oder "B"
	// RefStyle: "block" = Infoblock rechts, "line" = Bezugszeichenzeile.
	RefStyle        string `json:"ref-style,omitempty"`
	Marks           *bool  `json:"marks,omitempty"`
	FooterEveryPage bool   `json:"footer-every-page"`
}

type Sender struct {
	Name       string     `json:"name"`
	Tagline    string     `json:"tagline"`
	ReturnLine string     `json:"return-line"`
	Footer     [][]string `json:"footer"`
	// LogoImage verweist auf ein gespeichertes Bild; Logo ist der Pfad für
	// Typst und wird vom Server gesetzt.
	LogoImage *int64 `json:"logo-image,omitempty"`
	Logo      string `json:"logo,omitempty"`
}

type Recipient struct {
	Notes []string `json:"notes"`
	Lines []string `json:"lines"`
}

// Postage ist die gedruckte Internetmarke (PNG in Originalgröße).
type Postage struct {
	Placeholder bool    `json:"placeholder,omitempty"`
	Image       string  `json:"image,omitempty"` // Pfad für Typst
	Width       float64 `json:"width-mm,omitempty"`
	Height      float64 `json:"height-mm,omitempty"`
}

type InfoItem struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type Signature struct {
	Company string `json:"company"`
	Name    string `json:"name"`
	Title   string `json:"title"`
	// ImageID verweist auf ein gespeichertes Bild; Image ist der Pfad für Typst.
	ImageID *int64 `json:"image-id,omitempty"`
	Image   string `json:"image,omitempty"`
}

type Output struct {
	Flat         bool `json:"flat"`
	AttachSource bool `json:"attach-source"`
}

//go:embed sample.json
var sampleJSON []byte

// Sample liefert einen vollständigen Beispielbrief.
func Sample() Letter {
	var l Letter
	if err := json.Unmarshal(sampleJSON, &l); err != nil {
		panic("letter: sample.json ungültig: " + err.Error())
	}
	return l
}

// Parse liest einen Brief aus JSON; unbekannte Felder sind ein Fehler.
func Parse(data []byte) (Letter, error) {
	var l Letter
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&l); err != nil {
		return l, fmt.Errorf("ungültige Briefdaten: %w", err)
	}
	return l, nil
}

// Normalize setzt Standardwerte und entfernt leere Zeilen.
func (l *Letter) Normalize(now time.Time) {
	l.Layout.Form = strings.ToUpper(strings.TrimSpace(l.Layout.Form))
	if l.Layout.Form == "" {
		l.Layout.Form = "B"
	}
	if strings.TrimSpace(l.Date) == "" {
		l.Date = now.Format("02.01.2006")
	}
	l.Layout.Name = strings.ToLower(strings.TrimSpace(l.Layout.Name))
	if l.Layout.Name == "" {
		l.Layout.Name = "din5008"
	}
	if l.Layout.RefStyle == "" {
		l.Layout.RefStyle = "block"
	}
	l.Kind = strings.ToLower(strings.TrimSpace(l.Kind))
	if l.Kind == KindSheet {
		// Adressblatt: kein Brieftext, kein Gruß, keine Unterschrift
		l.Salutation, l.Body, l.Closing = "", "", ""
		l.Signature = Signature{}
		l.Copies = nil
	}
	l.expandPlaceholders(now)
	l.Recipient.Lines = compact(l.Recipient.Lines)
	l.Recipient.Notes = compact(l.Recipient.Notes)
	l.Enclosures = compact(l.Enclosures)
	l.Copies = compact(l.Copies)
	for i := range l.Sender.Footer {
		l.Sender.Footer[i] = compact(l.Sender.Footer[i])
	}
	l.Info = slicesFilter(l.Info, func(i InfoItem) bool {
		return strings.TrimSpace(i.Label) != "" && strings.TrimSpace(i.Value) != ""
	})
	// Nil-Slices als leere Arrays ausgeben, damit Typst immer Arrays sieht.
	l.Info = nonNil(l.Info)
	l.Enclosures = nonNil(l.Enclosures)
	l.Copies = nonNil(l.Copies)
	l.Recipient.Notes = nonNil(l.Recipient.Notes)
	l.Sender.Footer = nonNil(l.Sender.Footer)
}

// Validate prüft die DIN-5008-Grenzen. Alle Fehler werden gesammelt.
func (l *Letter) Validate() error {
	var errs []error
	if l.Kind != KindLetter && l.Kind != KindSheet {
		errs = append(errs, fmt.Errorf("Briefart %q unbekannt", l.Kind))
	}
	if l.Layout.Form != "A" && l.Layout.Form != "B" {
		errs = append(errs, fmt.Errorf("Form %q unbekannt (erlaubt: A, B)", l.Layout.Form))
	}
	if strings.TrimSpace(l.Sender.Name) == "" {
		errs = append(errs, errors.New("Absendername fehlt"))
	}
	if n := len(l.Recipient.Lines); n == 0 {
		errs = append(errs, errors.New("Empfängeranschrift fehlt"))
	} else if n > MaxAddressLines {
		errs = append(errs, fmt.Errorf("Anschrift hat %d Zeilen, erlaubt sind %d", n, MaxAddressLines))
	}
	if n := len(l.Recipient.Notes); n > MaxNoteLines {
		errs = append(errs, fmt.Errorf("%d Vermerkzeilen, erlaubt sind %d", n, MaxNoteLines))
	}
	if strings.TrimSpace(l.Subject) == "" && l.Kind != KindSheet {
		errs = append(errs, errors.New("Betreff fehlt"))
	}
	if len(l.Sender.Footer) > 4 {
		errs = append(errs, errors.New("höchstens 4 Spalten in der Fußzeile"))
	}
	switch l.Layout.RefStyle {
	case "block":
	case "line":
		if len(l.Info) > MaxRefLineItems {
			errs = append(errs, fmt.Errorf("Bezugszeichenzeile: höchstens %d Angaben neben dem Datum", MaxRefLineItems))
		}
	default:
		errs = append(errs, fmt.Errorf("Bezugszeichen-Stil %q unbekannt (erlaubt: block, line)", l.Layout.RefStyle))
	}
	if len(l.unknown) > 0 {
		errs = append(errs, fmt.Errorf("unbekannte Platzhalter: %s", strings.Join(l.unknown, ", ")))
	}
	return errors.Join(errs...)
}

// expandPlaceholders setzt Platzhalter in alle Textbausteine ein.
func (l *Letter) expandPlaceholders(now time.Time) {
	vars := map[string]string{}
	for k, v := range l.Vars {
		vars[placeholder.Key(k)] = v
	}
	vars["heute"] = now.Format("02.01.2006")
	vars["jahr"] = now.Format("2006")
	vars["datum"] = l.Date
	var r placeholder.Result
	x := func(s *string) { *s = r.Expand(*s, vars) }
	xs := func(ss []string) {
		for i := range ss {
			x(&ss[i])
		}
	}
	x(&l.Subject)
	x(&l.Salutation)
	x(&l.Body)
	x(&l.Closing)
	x(&l.Signature.Name)
	x(&l.Signature.Title)
	x(&l.Signature.Company)
	xs(l.Recipient.Notes)
	xs(l.Enclosures)
	xs(l.Copies)
	for i := range l.Info {
		x(&l.Info[i].Value)
	}
	l.Vars = nil
	l.unknown = r.Unknown
	for _, e := range r.Empty {
		l.Warnings = append(l.Warnings, e+" ist für diesen Brief leer")
	}
}

func compact(in []string) []string {
	out := in[:0:0]
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func slicesFilter[T any](in []T, keep func(T) bool) []T {
	var out []T
	for _, v := range in {
		if keep(v) {
			out = append(out, v)
		}
	}
	return out
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
