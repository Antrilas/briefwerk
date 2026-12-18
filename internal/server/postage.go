package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"briefwerk/internal/contact"
	"briefwerk/internal/internetmarke"
	"briefwerk/internal/letter"
	"briefwerk/internal/store"
)

// Postage: Porto per INTERNETMARKE; nil = ausgeschaltet.
type Postage struct {
	IM *internetmarke.Client
	// DailyLimitCents: höchstens so viel Porto pro Kalendertag (ohne Erstattungen).
	DailyLimitCents int
	mu              sync.Mutex // Limitprüfung und Kauf nacheinander
}

// refundDays: Erstattung ohne Angabe von Gründen innerhalb von 14 Tagen
// (FAQ der Post, Prüfliste H7). Ob die Post erstattet, entscheidet sie.
const refundDays = 14

var errPostageOff = errors.New("das Porto per Internetmarke ist nicht eingeschaltet (BRIEFWERK_PORTO)")

func (s *Server) routesPostage(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/postage", s.postageInfo)
	mux.HandleFunc("GET /api/postage/products", s.postageProducts)
	mux.HandleFunc("GET /api/postage/balance", s.postageBalance)
	mux.HandleFunc("GET /api/postage/country", s.postageCountry)
	mux.HandleFunc("POST /api/postage/check", s.postageCheck)
	mux.HandleFunc("GET /api/postage/stamps", s.listStamps)
	mux.HandleFunc("POST /api/postage/stamps", s.buyStamp)
	mux.HandleFunc("POST /api/postage/stamps/{id}/refund", s.refundStamp)
}

// postageOrder: eine Marke kaufen.
type postageOrder struct {
	ProductCode int
	PriceCents  int // in der Oberfläche bestätigter Preis
	Sender      store.PostalAddress
	Receiver    store.PostalAddress
	Contact     json.RawMessage // Empfänger als Kontakt (zum Übernehmen in einen Brief)
	LetterID    *int64          // gleich diesem Brief zuordnen
}

// buyRequest: POST /api/postage/stamps
type buyRequest struct {
	ProductCode int              `json:"product_code"`
	PriceCents  int              `json:"price_cents"`
	SenderID    int64            `json:"sender_id"`
	Contact     *contact.Contact `json:"contact"`
	LetterID    *int64           `json:"letter_id"`
}

// buyStamp kauft eine Marke für einen Empfänger (Kontakt aus dem Adressbuch
// oder eingegebene Anschrift), auf Wunsch gleich für einen Brief.
func (s *Server) buyStamp(w http.ResponseWriter, r *http.Request) {
	if s.Postage == nil {
		writeError(w, http.StatusConflict, errPostageOff)
		return
	}
	var req buyRequest
	if !readJSON(w, r, &req) {
		return
	}
	if req.Contact == nil {
		writeError(w, http.StatusUnprocessableEntity, errors.New("Empfänger fehlt"))
		return
	}
	sender, err := s.Store.Sender(r.Context(), req.SenderID)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, errors.New("Absender nicht gefunden"))
		return
	}
	var rec *store.Letter
	if req.LetterID != nil {
		l, err := s.Store.Letter(r.Context(), *req.LetterID)
		if err != nil {
			s.fail(w, err)
			return
		}
		switch {
		case l.Kind == "series":
			writeError(w, http.StatusUnprocessableEntity, errors.New("Serienbriefe können keine Internetmarke bekommen"))
			return
		case l.Stamp != nil:
			writeError(w, http.StatusConflict, errors.New("dieser Brief hat schon eine Marke"))
			return
		}
		rec = &l
	}
	c := *req.Contact
	c.Normalize()
	receiver, problems := receiverFromContact(c)
	if len(problems) > 0 {
		writeError(w, http.StatusUnprocessableEntity, errors.New(strings.Join(problems, "\n")))
		return
	}
	if sender.PostageAddress.Empty() {
		writeError(w, http.StatusUnprocessableEntity, errors.New("Absender: im Absenderprofil fehlt die Anschrift für die Internetmarke"))
		return
	}
	cj, _ := json.Marshal(c)
	st, err := s.obtainStamp(r.Context(), &postageOrder{
		ProductCode: req.ProductCode, PriceCents: req.PriceCents, Sender: sender.PostageAddress, Receiver: receiver,
		Contact: cj, LetterID: req.LetterID,
	})
	if err != nil {
		var pe *postageError
		if errors.As(err, &pe) {
			writeError(w, pe.status, pe.err)
		} else {
			s.Log.Error("Porto", "err", err)
			writeError(w, http.StatusInternalServerError, err)
		}
		return
	}
	if rec != nil {
		if err := s.recipientFromStamp(r, rec, *st); err != nil {
			s.fail(w, err)
			return
		}
	}
	st.PNG = nil
	writeJSON(w, http.StatusCreated, st)
}

func (s *Server) postageInfo(w http.ResponseWriter, r *http.Request) {
	if s.Postage == nil {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false})
		return
	}
	spent, err := s.Store.SpentCents(r.Context(), s.dayStart())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": true, "daily_limit_cents": s.Postage.DailyLimitCents, "spent_today_cents": spent,
		"refund_days": refundDays,
	})
}

// dayStart: Beginn des heutigen Tages (Zeitzone des Servers) als UTC-Zeitstempel wie in der DB.
func (s *Server) dayStart() string {
	now := time.Now().In(s.Location)
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, s.Location)
	return start.UTC().Format("2006-01-02T15:04:05Z")
}

// postageProducts: Briefprodukte zum Stichtag (?date=JJJJ-MM-TT, leer = heute).
func (s *Server) postageProducts(w http.ResponseWriter, r *http.Request) {
	if s.Postage == nil {
		writeError(w, http.StatusConflict, errPostageOff)
		return
	}
	date := r.URL.Query().Get("date")
	if date != "" {
		if _, err := time.Parse("2006-01-02", date); err != nil {
			writeError(w, http.StatusBadRequest, errors.New("Datum im Format JJJJ-MM-TT angeben"))
			return
		}
	}
	list, err := s.letterProducts(r.Context(), date)
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"products": list})
}

// letterProducts: Briefe und Postkarten, die am Stichtag gültig sind.
func (s *Server) letterProducts(ctx context.Context, date string) ([]internetmarke.Product, error) {
	all, err := s.Postage.IM.Products(ctx, date)
	if err != nil {
		return nil, err
	}
	day := date
	if day == "" {
		day = time.Now().In(s.Location).Format("2006-01-02")
	}
	out := []internetmarke.Product{}
	for _, p := range all {
		if !internetmarke.IsLetterProduct(p) {
			continue
		}
		// startDate/endDate z. B. "2025-01-01T00:00:00"; Vergleich der Tage genügt
		if p.StartDate != "" && p.StartDate[:min(10, len(p.StartDate))] > day {
			continue
		}
		if p.EndDate != "" && p.EndDate[:min(10, len(p.EndDate))] < day {
			continue
		}
		out = append(out, p)
	}
	return out, nil
}

func (s *Server) postageBalance(w http.ResponseWriter, r *http.Request) {
	if s.Postage == nil {
		writeError(w, http.StatusConflict, errPostageOff)
		return
	}
	cents, err := s.Postage.IM.Balance(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"balance_cents": cents})
}

// postageCountry: ISO-3-Code zu einem Ländernamen (?name=POLEN).
func (s *Server) postageCountry(w http.ResponseWriter, r *http.Request) {
	code, ok := internetmarke.CountryCode(r.URL.Query().Get("name"))
	writeJSON(w, http.StatusOK, map[string]any{"code": code, "found": ok})
}

func (s *Server) listStamps(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.Stamps(r.Context(), 200)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"stamps": list})
}

// receiverFromContact: Empfänger in den Feldern der Post. Person in "name"
// (mit Anrede und Titel wie in der Anschrift), Firma/Abteilung in
// "additionalName" (wird darüber gedruckt), Adresszusatz in "addressLine2".
// Ohne Person: Firma in "additionalName", Abteilung in "name" – so steht die
// Firma oben wie nach DIN 5008 (Druckreihenfolge laut Testkauf 18.12.2026).
func receiverFromContact(c contact.Contact) (store.PostalAddress, []string) {
	var problems []string
	a := store.PostalAddress{Name: c.PersonLine(), Street: c.Street, Extra: c.AddressExtra, Postcode: c.Postcode, City: c.City}
	org := strings.Join(nonEmpty(c.Company, c.Department), ", ")
	if a.Name == "" {
		a.Name, org = c.Company, ""
		if c.Department != "" {
			a.Name, org = c.Department, c.Company
		}
	}
	a.AdditionalName = org
	code, ok := internetmarke.CountryCode(c.Country)
	if !ok {
		problems = append(problems, fmt.Sprintf("Land %q steht nicht in der Länderliste der Post – bitte im Kontakt den deutschen Ländernamen eintragen (z. B. POLEN)", c.Country))
	}
	a.Country = code
	return a, problems
}

func nonEmpty(s ...string) []string {
	out := []string{}
	for _, v := range s {
		if strings.TrimSpace(v) != "" {
			out = append(out, v)
		}
	}
	return out
}

// postageCheck: Empfänger aus einem Kontakt ableiten und Absender/Empfänger
// gegen die Grenzen der Post prüfen, bevor gekauft wird.
func (s *Server) postageCheck(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Contact *contact.Contact     `json:"contact"`
		Sender  *store.PostalAddress `json:"sender"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	resp := map[string]any{"problems": []string{}}
	problems := []string{}
	if req.Contact != nil {
		req.Contact.Normalize()
		rcv, p := receiverFromContact(*req.Contact)
		problems = append(problems, p...)
		if len(p) == 0 {
			if err := toIM(rcv).Validate("Empfänger"); err != nil {
				problems = append(problems, strings.Split(err.Error(), "\n")...)
			}
		}
		resp["receiver"] = rcv
		// Testkauf 18.12.2026: bei 6 Zeilen liegt die letzte Zeile bei etwa
		// 91 mm, also unter dem Anschriftfeld (Form B endet bei 90 mm).
		lines := len(nonEmpty(rcv.AdditionalName, rcv.Name, rcv.Street, rcv.Extra, rcv.Postcode+rcv.City))
		if rcv.Country != "DEU" {
			lines++
		}
		if lines >= 6 {
			resp["warnings"] = []string{"Die Anschrift hat 6 Zeilen; die letzte steht dann unter dem Sichtfenster. Besser Firma oder Adresszusatz weglassen."}
		}
	}
	if req.Sender != nil {
		req.Sender.Normalize()
		if req.Sender.Empty() {
			problems = append(problems, "Absender: im Absenderprofil fehlt die Anschrift für die Internetmarke")
		} else if err := toIM(*req.Sender).Validate("Absender"); err != nil {
			problems = append(problems, strings.Split(err.Error(), "\n")...)
		}
	}
	resp["problems"] = problems
	writeJSON(w, http.StatusOK, resp)
}

// toIM wandelt eine Anschrift in das Format der Post.
func toIM(a store.PostalAddress) internetmarke.Address {
	if a.Country == "" {
		a.Country = "DEU"
	}
	return internetmarke.Address{
		Name: a.Name, AdditionalName: a.AdditionalName, AddressLine1: a.Street, AddressLine2: a.Extra,
		PostalCode: a.Postcode, City: a.City, Country: a.Country,
	}
}

// postageError: Fehler beim Frankieren, mit HTTP-Status.
type postageError struct {
	status int
	err    error
}

func (e *postageError) Error() string { return e.err.Error() }

// obtainStamp kauft eine Marke und speichert sie.
func (s *Server) obtainStamp(ctx context.Context, o *postageOrder) (*store.Stamp, error) {
	if s.Postage == nil {
		return nil, &postageError{http.StatusConflict, errPostageOff}
	}

	o.Sender.Normalize()
	o.Receiver.Normalize()
	sender, receiver := toIM(o.Sender), toIM(o.Receiver)
	if err := errors.Join(sender.Validate("Absender"), receiver.Validate("Empfänger")); err != nil {
		return nil, &postageError{http.StatusUnprocessableEntity, err}
	}
	p := s.Postage
	p.mu.Lock()
	defer p.mu.Unlock()

	products, err := s.letterProducts(ctx, "")
	if err != nil {
		return nil, &postageError{http.StatusBadGateway, err}
	}
	var prod *internetmarke.Product
	for i := range products {
		if products[i].Code == o.ProductCode {
			prod = &products[i]
		}
	}
	if prod == nil {
		return nil, &postageError{http.StatusUnprocessableEntity, fmt.Errorf("Produkt %d gibt es heute nicht (mehr)", o.ProductCode)}
	}
	if prod.PriceCents != o.PriceCents {
		return nil, &postageError{http.StatusConflict, fmt.Errorf("der Preis für %s ist jetzt %s statt %s – bitte erneut bestätigen",
			prod.Name, euro(prod.PriceCents), euro(o.PriceCents))}
	}
	if want := "national"; receiver.Country != "DEU" {
		want = "international"
		if prod.Transport != want {
			return nil, &postageError{http.StatusUnprocessableEntity, fmt.Errorf("%s ist ein Inlandsprodukt, der Empfänger wohnt im Ausland", prod.Name)}
		}
	} else if prod.Transport != want {
		return nil, &postageError{http.StatusUnprocessableEntity, fmt.Errorf("%s ist ein Auslandsprodukt, der Empfänger wohnt in Deutschland", prod.Name)}
	}
	spent, err := s.Store.SpentCents(ctx, s.dayStart())
	if err != nil {
		return nil, err
	}
	if spent+prod.PriceCents > p.DailyLimitCents {
		return nil, &postageError{http.StatusConflict, fmt.Errorf("Tageslimit für Porto erreicht: heute %s gekauft, Limit %s (BRIEFWERK_PORTO_LIMIT)",
			euro(spent), euro(p.DailyLimitCents))}
	}
	if err := p.IM.Health(ctx); err != nil {
		return nil, &postageError{http.StatusBadGateway, fmt.Errorf("INTERNETMARKE nicht erreichbar: %w", err)}
	}

	bought, err := p.IM.BuyPNG(ctx, prod.Code, prod.PriceCents, sender, receiver)
	if bought == nil {
		return nil, &postageError{http.StatusBadGateway, err}
	}
	st := &store.Stamp{
		ShopOrderID: bought.ShopOrderID, VoucherID: bought.VoucherID, TrackID: bought.TrackID,
		ProductCode: prod.Code, ProductName: prod.Name, PriceCents: prod.PriceCents,
		Receiver: o.Receiver, Contact: o.Contact, LetterID: o.LetterID, PNG: bought.PNG,
	}
	// Gekauft ist gekauft: immer speichern, auch wenn der Download fehlschlug.
	if serr := s.Store.AddStamp(ctx, st); serr != nil {
		s.Log.Error("Gekaufte Marke nicht gespeichert", "bestellung", bought.ShopOrderID, "marke", bought.VoucherID, "err", serr)
		return nil, fmt.Errorf("Marke %s gekauft (Bestellung %s), aber nicht gespeichert: %w", bought.VoucherID, bought.ShopOrderID, serr)
	}
	s.Log.Info("Internetmarke gekauft", "marke", st.ID, "produkt", prod.Code, "cent", prod.PriceCents, "guthaben", bought.Balance)
	if err != nil {
		return nil, &postageError{http.StatusBadGateway, err}
	}
	return st, nil
}

func euro(cents int) string {
	return strings.Replace(fmt.Sprintf("%.2f €", float64(cents)/100), ".", ",", 1)
}

// applyStamp setzt die Marke in Originalgröße in den Brief.
func applyStamp(l *letter.Letter, st *store.Stamp) error {
	wmm, hmm, err := pngSizeMM(st.PNG)
	if err != nil {
		return err
	}
	const path = "assets/internetmarke.png"
	if l.Files == nil {
		l.Files = map[string][]byte{}
	}
	l.Files[path] = st.PNG
	l.Postage = &letter.Postage{Image: "/" + path, Width: wmm, Height: hmm}
	return nil
}

// pngSizeMM: Maße einer PNG in mm. Gekauft wird mit DPI300; enthält die
// Datei eine Auflösung (pHYs), gilt diese.
func pngSizeMM(png []byte) (float64, float64, error) {
	if len(png) < 33 || !bytes.HasPrefix(png, []byte("\x89PNG\r\n\x1a\n")) || string(png[12:16]) != "IHDR" {
		return 0, 0, errors.New("Marke ist keine gültige PNG")
	}
	w := float64(binary.BigEndian.Uint32(png[16:20]))
	h := float64(binary.BigEndian.Uint32(png[20:24]))
	pxPerMM := 300 / 25.4
	for i := 8; i+12 <= len(png); {
		n := int(binary.BigEndian.Uint32(png[i : i+4]))
		typ := string(png[i+4 : i+8])
		if typ == "pHYs" && n == 9 && i+17 <= len(png) && png[i+16] == 1 {
			x := float64(binary.BigEndian.Uint32(png[i+8 : i+12]))
			if x > 0 {
				pxPerMM = x / 1000
			}
			break
		}
		if typ == "IDAT" || typ == "IEND" {
			break
		}
		i += 12 + n
	}
	return w / pxPerMM, h / pxPerMM, nil
}

func (s *Server) refundStamp(w http.ResponseWriter, r *http.Request) {
	if s.Postage == nil {
		writeError(w, http.StatusConflict, errPostageOff)
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	st, err := s.Store.Stamp(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	switch st.RefundStatus {
	case "refunded", "rejected":
		writeError(w, http.StatusConflict, errors.New("die Erstattung ist schon abgeschlossen"))
		return
	case "open":
		// nur Status abfragen
	default:
		bought, _ := time.Parse("2006-01-02T15:04:05Z", st.CreatedAt)
		if time.Since(bought) > refundDays*24*time.Hour {
			writeError(w, http.StatusConflict, fmt.Errorf("Erstattung ist nur innerhalb von %d Tagen nach dem Kauf möglich", refundDays))
			return
		}
		rid, err := s.Postage.IM.Refund(r.Context(), st.ShopOrderID, st.VoucherID)
		if err != nil {
			writeError(w, http.StatusBadGateway, err)
			return
		}
		st.RefundID, st.RefundStatus = rid, "open"
		if err := s.Store.SetStampRefund(r.Context(), id, rid, "open"); err != nil {
			s.fail(w, err)
			return
		}
		s.Log.Info("Erstattung beantragt", "marke", id, "retoure", rid)
	}
	state, err := s.Postage.IM.RefundStatus(r.Context(), st.RefundID)
	if err == nil {
		status := "open"
		for _, v := range state.Refunded {
			if v == st.VoucherID {
				status = "refunded"
			}
		}
		for _, v := range state.Rejected {
			if v == st.VoucherID {
				status = "rejected"
			}
		}
		if status != "open" {
			s.Store.SetStampRefund(r.Context(), id, st.RefundID, status)
		}
		st.RefundStatus = status
	} else {
		s.Log.Warn("Erstattungsstatus", "marke", id, "err", err)
	}
	writeJSON(w, http.StatusOK, map[string]any{"refund_status": st.RefundStatus, "refund_id": st.RefundID})
}

// stampPrintCheck: vor der Ausgabe einer Fassung mit Marke. Wurde die Marke
// schon ausgegeben (auch in einer anderen Fassung), ist ein Nachdruck nur mit
// ?reprint=1 möglich (weiche Sperre: ein Blatt kann kaputtgegangen sein).
// Jede Ausgabe wird vermerkt.
func (s *Server) stampPrintCheck(w http.ResponseWriter, r *http.Request, e store.ArchiveEntry) (ok, stamped, reprint bool) {
	archiveID := e.ID
	for _, st := range e.Stamps {
		reprint = len(st.Prints) > 0
		if reprint && r.URL.Query().Get("reprint") != "1" {
			last := st.Prints[len(st.Prints)-1].PrintedAt
			if t, err := time.Parse("2006-01-02T15:04:05Z", last); err == nil {
				last = t.In(s.Location).Format("02.01.2006 um 15:04 Uhr")
			}
			writeJSON(w, http.StatusConflict, map[string]any{
				"error": "Diese Internetmarke wurde schon am " + last +
					" ausgegeben. Jede Marke darf nur einmal verwendet werden.",
				"reprint_required": true,
			})
			return false, true, true
		}
		if err := s.Store.AddStampPrint(r.Context(), st.ID, reprint); err != nil {
			s.fail(w, err)
			return false, true, reprint
		}
		if reprint {
			s.Log.Info("Nachdruck einer Internetmarke", "marke", st.ID, "archiv", archiveID)
		}
	}
	return true, len(e.Stamps) > 0, reprint
}
