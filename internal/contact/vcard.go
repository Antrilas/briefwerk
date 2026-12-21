package contact

import (
	"bufio"
	"fmt"
	"io"
	"sort"
	"strings"
)

// WriteVCards schreibt Kontakte als vCard 3.0 (von den meisten Programmen lesbar).
// Die Briefanrede steht zusätzlich in X-BRIEFWERK-ANREDE.
func WriteVCards(w io.Writer, contacts []Contact) error {
	bw := bufio.NewWriter(w)
	for _, c := range contacts {
		lines := []string{
			"BEGIN:VCARD",
			"VERSION:3.0",
			"N:" + vjoin(c.LastName, c.FirstName, "", c.Title, ""),
			"FN:" + vesc(firstNonEmpty(c.DisplayNameNoCompany(), c.Company)),
		}
		if c.Company != "" || c.Department != "" {
			lines = append(lines, "ORG:"+vjoin(c.Company, c.Department))
		}
		if c.Street != "" || c.City != "" || c.Postcode != "" || c.AddressExtra != "" {
			lines = append(lines, "ADR;TYPE=WORK:"+vjoin(c.AddressExtra, "", c.Street, c.City, "", c.Postcode, c.Country))
		}
		if c.Email != "" {
			lines = append(lines, "EMAIL;TYPE=INTERNET:"+vesc(c.Email))
		}
		if c.Phone != "" {
			lines = append(lines, "TEL;TYPE=VOICE:"+vesc(c.Phone))
		}
		if c.Notes != "" {
			lines = append(lines, "NOTE:"+vesc(c.Notes))
		}
		if len(c.Tags) > 0 {
			esc := make([]string, len(c.Tags))
			for i, t := range c.Tags {
				esc[i] = vesc(t)
			}
			lines = append(lines, "CATEGORIES:"+strings.Join(esc, ","))
		}
		if c.Salutation != None {
			lines = append(lines, "X-BRIEFWERK-ANREDE:"+c.Salutation)
		}
		keys := make([]string, 0, len(c.Fields))
		for k := range c.Fields {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			lines = append(lines, "X-BRIEFWERK-FELD;NAME="+paramEsc(k)+":"+vesc(c.Fields[k]))
		}
		lines = append(lines, "END:VCARD")
		for _, l := range lines {
			if _, err := bw.WriteString(fold(l) + "\r\n"); err != nil {
				return err
			}
		}
	}
	return bw.Flush()
}

// DisplayNameNoCompany: Titel, Vor- und Nachname; bei Familie und Paar mit Anrede.
func (c *Contact) DisplayNameNoCompany() string {
	if c.Salutation == Familie || c.Salutation == Paar {
		return c.PersonLine()
	}
	return strings.Join(nonEmpty(c.Title, c.FirstName, c.LastName), " ")
}

// ReadVCards liest vCard 2.1/3.0/4.0. Unbekannte Eigenschaften werden ignoriert.
func ReadVCards(r io.Reader) ([]Contact, error) {
	lines, err := unfold(r)
	if err != nil {
		return nil, err
	}
	var out []Contact
	var cur *Contact
	var gender, fn string
	for i, line := range lines {
		name, params, value, ok := splitProp(line)
		if !ok {
			continue
		}
		switch name {
		case "BEGIN":
			if strings.EqualFold(value, "VCARD") {
				cur = &Contact{Fields: map[string]string{}}
				gender, fn = "", ""
			}
			continue
		case "END":
			if cur != nil && strings.EqualFold(value, "VCARD") {
				if cur.LastName == "" && cur.FirstName == "" && cur.Company == "" && fn != "" {
					cur.LastName = fn
				}
				if cur.Salutation == "" {
					cur.Salutation = gender
				}
				cur.Normalize()
				out = append(out, *cur)
				cur = nil
			}
			continue
		}
		if cur == nil {
			continue
		}
		switch name {
		case "N":
			p := vsplit(value, ';')
			cur.LastName, cur.FirstName, cur.Title = at(p, 0), at(p, 1), at(p, 3)
			if mid := at(p, 2); mid != "" {
				cur.FirstName = strings.TrimSpace(cur.FirstName + " " + mid)
			}
		case "FN":
			fn = vunesc(value)
		case "ORG":
			p := vsplit(value, ';')
			cur.Company, cur.Department = at(p, 0), at(p, 1)
		case "ADR":
			if cur.Street != "" || cur.City != "" { // nur die erste Anschrift
				continue
			}
			p := vsplit(value, ';')
			cur.AddressExtra = strings.TrimSpace(at(p, 0) + " " + at(p, 1))
			cur.Street, cur.City, cur.Postcode, cur.Country = at(p, 2), at(p, 3), at(p, 5), at(p, 6)
		case "EMAIL":
			if cur.Email == "" {
				cur.Email = vunesc(value)
			}
		case "TEL":
			if cur.Phone == "" {
				cur.Phone = strings.TrimPrefix(vunesc(value), "tel:")
			}
		case "NOTE":
			cur.Notes = vunesc(value)
		case "CATEGORIES":
			cur.Tags = append(cur.Tags, vsplit(value, ',')...)
		case "GENDER", "X-GENDER":
			switch strings.ToUpper(firstRune(value)) {
			case "F":
				gender = Frau
			case "M":
				gender = Herr
			case "O", "N":
				gender = Divers
			}
		case "X-BRIEFWERK-ANREDE":
			cur.Salutation = vunesc(value)
		case "X-BRIEFWERK-FELD":
			if k := params["NAME"]; k != "" {
				cur.Fields[k] = vunesc(value)
			}
		}
		_ = i
	}
	if cur != nil {
		return out, fmt.Errorf("vCard ohne END:VCARD am Dateiende")
	}
	return out, nil
}

func unfold(r io.Reader) ([]string, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 4<<20)
	var lines []string
	for sc.Scan() {
		l := strings.TrimRight(sc.Text(), "\r")
		if len(lines) == 0 {
			l = strings.TrimPrefix(l, "\ufeff")
		}
		if (strings.HasPrefix(l, " ") || strings.HasPrefix(l, "\t")) && len(lines) > 0 {
			lines[len(lines)-1] += l[1:]
			continue
		}
		lines = append(lines, l)
	}
	return lines, sc.Err()
}

// splitProp zerlegt "item1.ADR;TYPE=WORK:…" in Name, Parameter und Wert.
func splitProp(line string) (name string, params map[string]string, value string, ok bool) {
	colon := -1
	inQuote := false
	for i, r := range line {
		if r == '"' {
			inQuote = !inQuote
		}
		if r == ':' && !inQuote {
			colon = i
			break
		}
	}
	if colon < 0 {
		return "", nil, "", false
	}
	head, value := line[:colon], line[colon+1:]
	parts := strings.Split(head, ";")
	name = strings.ToUpper(parts[0])
	if dot := strings.LastIndex(name, "."); dot >= 0 {
		name = name[dot+1:]
	}
	params = map[string]string{}
	for _, p := range parts[1:] {
		k, v, _ := strings.Cut(p, "=")
		params[strings.ToUpper(k)] = strings.Trim(v, `"`)
	}
	return name, params, value, true
}

func vsplit(s string, sep rune) []string {
	var out []string
	var b strings.Builder
	esc := false
	for _, r := range s {
		switch {
		case esc:
			switch r {
			case 'n', 'N':
				b.WriteRune('\n')
			default:
				b.WriteRune(r)
			}
			esc = false
		case r == '\\':
			esc = true
		case r == sep:
			out = append(out, strings.TrimSpace(b.String()))
			b.Reset()
		default:
			b.WriteRune(r)
		}
	}
	return append(out, strings.TrimSpace(b.String()))
}

func vunesc(s string) string { return strings.Join(vsplit(s, 0), "") }

func vesc(s string) string {
	return strings.NewReplacer(`\`, `\\`, "\n", `\n`, ",", `\,`, ";", `\;`).Replace(s)
}

func vjoin(parts ...string) string {
	for i := range parts {
		parts[i] = vesc(parts[i])
	}
	return strings.Join(parts, ";")
}

func paramEsc(s string) string {
	if strings.ContainsAny(s, ";:,") {
		return `"` + strings.ReplaceAll(s, `"`, "'") + `"`
	}
	return s
}

// fold bricht Zeilen nach 75 Bytes um (RFC 6350), ohne UTF-8 zu zerschneiden.
func fold(l string) string {
	if len(l) <= 75 {
		return l
	}
	var b strings.Builder
	n := 0
	for _, r := range l {
		size := len(string(r))
		if n+size > 75 {
			b.WriteString("\r\n ")
			n = 1
		}
		b.WriteRune(r)
		n += size
	}
	return b.String()
}

func at(p []string, i int) string {
	if i < len(p) {
		return p[i]
	}
	return ""
}

func firstRune(s string) string {
	for _, r := range strings.TrimSpace(s) {
		return string(r)
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
