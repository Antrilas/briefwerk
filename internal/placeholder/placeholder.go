// Package placeholder ersetzt Platzhalter wie {{heute}} oder
// {{empfaenger.anrede}} in Brieftexten.
//
// Namen werden vereinheitlicht: Groß-/Kleinschreibung, Umlaute und
// Sonderzeichen spielen keine Rolle ({{Empfänger.Kunden-Nr.}} ist dasselbe
// wie {{empfaenger.kunden_nr}}).
package placeholder

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// Namensräume, deren unbekannte Einträge als leer gelten (z. B. ein eigenes
// Kontaktfeld, das bei diesem Empfänger nicht gesetzt ist).
var Namespaces = []string{"empfaenger", "absender"}

var pattern = regexp.MustCompile(`\{\{\s*([^{}]{1,80}?)\s*\}\}`)

// Key vereinheitlicht einen Platzhalter- oder Feldnamen.
func Key(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss").Replace(s)
	var b strings.Builder
	underscore := false
	for _, r := range s {
		switch {
		case r == '.':
			b.WriteRune(r)
			underscore = false
		case r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			b.WriteRune(r)
			underscore = false
		default:
			if !underscore && b.Len() > 0 {
				b.WriteByte('_')
				underscore = true
			}
		}
	}
	out := b.String()
	for _, r := range [][2]string{{"_.", "."}, {"._", "."}, {"..", "."}} {
		for strings.Contains(out, r[0]) {
			out = strings.ReplaceAll(out, r[0], r[1])
		}
	}
	return strings.Trim(out, "._")
}

// Result sammelt, was beim Ersetzen aufgefallen ist.
type Result struct {
	Unknown []string // unbekannte Platzhalter (Fehler)
	Empty   []string // bekannter Namensraum, aber kein Wert (Hinweis)
}

func (r *Result) add(list *[]string, name string) {
	for _, n := range *list {
		if n == name {
			return
		}
	}
	*list = append(*list, name)
}

// Expand ersetzt alle Platzhalter in s. Unbekannte Platzhalter bleiben stehen.
func (r *Result) Expand(s string, vars map[string]string) string {
	if !strings.Contains(s, "{{") {
		return s
	}
	return pattern.ReplaceAllStringFunc(s, func(m string) string {
		raw := pattern.FindStringSubmatch(m)[1]
		k := Key(raw)
		if v, ok := vars[k]; ok {
			return v
		}
		for _, ns := range Namespaces {
			if strings.HasPrefix(k, ns+".") && len(k) > len(ns)+1 {
				r.add(&r.Empty, "{{"+k+"}}")
				return ""
			}
		}
		r.add(&r.Unknown, "{{"+strings.TrimSpace(raw)+"}}")
		return m
	})
}

// Names liefert die sortierten Schlüssel einer Variablenliste.
func Names(vars map[string]string) []string {
	out := make([]string, 0, len(vars))
	for k := range vars {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// With fügt Einträge mit Präfix hinzu, z. B. With(m, "empfaenger", c).
func With(dst map[string]string, prefix string, src map[string]string) map[string]string {
	if dst == nil {
		dst = map[string]string{}
	}
	for k, v := range src {
		dst[Key(prefix+"."+k)] = v
	}
	return dst
}
