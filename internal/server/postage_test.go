package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"briefwerk/internal/contact"
	"briefwerk/internal/internetmarke"
	"briefwerk/internal/letter"
	"briefwerk/internal/store"
)

// testStampPNG: 900 × 450 px, bei 300 dpi 76,2 × 38,1 mm.
func testStampPNG(t *testing.T) []byte {
	img := image.NewGray(image.Rect(0, 0, 900, 450))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	for x := 0; x < 130; x++ {
		for y := 0; y < 130; y++ {
			img.SetGray(500+x, 100+y, color.Gray{0})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// fakeIM ahmt die INTERNETMARKE-API und die Products API nach.
type fakeIM struct {
	png     []byte
	bought  atomic.Int32
	price   atomic.Int32 // Cent für Produkt 1
	lastPos atomic.Value // map[string]any
}

func (f *fakeIM) server(t *testing.T) *httptest.Server {
	mux := http.NewServeMux()
	var ts *httptest.Server
	mux.HandleFunc("GET /im/{$}", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{}`) })
	mux.HandleFunc("POST /im/user", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"access_token":"tok","walletBalance":5000,"expires_in":86400}`)
	})
	mux.HandleFunc("POST /im/app/shoppingcart", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"shopOrderId":"9000"}`)
	})
	mux.HandleFunc("POST /im/app/shoppingcart/png", func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		json.NewDecoder(r.Body).Decode(&req)
		f.lastPos.Store(req["positions"].([]any)[0].(map[string]any))
		n := f.bought.Add(1)
		io.WriteString(w, `{"link":"`+ts.URL+`/dl","shoppingCart":{"shopOrderId":"9000","voucherList":[{"voucherId":"A00655200000000`+string(rune('0'+n))+`","trackId":null}]},"walletBallance":4905}`)
	})
	mux.HandleFunc("GET /dl", func(w http.ResponseWriter, r *http.Request) { w.Write(f.png) })
	mux.HandleFunc("POST /im/app/retoure", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"shopRetoureId":"777"}`)
	})
	mux.HandleFunc("GET /im/app/retoure", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"RetrieveRetoureStateResponse":[{"countStillOpen":0,"retourePrice":95,"refundedVouchers":[{"voucherId":"A006552000000001"}]}]}`)
	})
	mux.HandleFunc("GET /products", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"shortSalesProducts":[
		 {"extProductid":"1","extProductname":"Standardbrief","transport":"national","grossprice":`+
			jsonCents(int(f.price.Load()))+`,"startDate":"2025-01-01T00:00:00","endDate":"2099-12-31T23:59:59"},
		 {"extProductid":"10001","extProductname":"Standardbrief Intern. GK","transport":"international","grossprice":1.25,"startDate":"2025-01-01T00:00:00"},
		 {"extProductid":"290","extProductname":"Warensendung","transport":"national","grossprice":2.7},
		 {"extProductid":"5","extProductname":"Alter Brief","transport":"national","grossprice":0.5,"endDate":"2020-12-31T23:59:59"}]}`)
	})
	ts = httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts
}

func jsonCents(c int) string {
	b, _ := json.Marshal(float64(c) / 100)
	return string(b)
}

func TestPostage(t *testing.T) {
	if !hasTypst() {
		t.Skip("typst fehlt")
	}
	fake := &fakeIM{png: testStampPNG(t)}
	fake.price.Store(95)
	ims := fake.server(t)
	var srv *Server
	ts := newTestServerWith(t, func(s *Server) {
		srv = s
		c, err := internetmarke.New(internetmarke.Config{ClientID: "k", ClientSecret: "s", Username: "u", Password: "p",
			BaseURL: ims.URL + "/im", ProductsURL: ims.URL + "/products"})
		if err != nil {
			t.Fatal(err)
		}
		s.Postage = &Postage{IM: c, DailyLimitCents: 200}
	})

	var info map[string]any
	call(t, ts, "GET", "/api/postage", nil, &info)
	if info["enabled"] != true || info["daily_limit_cents"] != 200.0 {
		t.Fatalf("info: %v", info)
	}
	var prods struct{ Products []internetmarke.Product }
	call(t, ts, "GET", "/api/postage/products", nil, &prods)
	if len(prods.Products) != 2 || prods.Products[0].Code != 1 || prods.Products[0].PriceCents != 95 {
		t.Fatalf("Produkte (ohne Warensendung und abgelaufene): %+v", prods.Products)
	}

	l := letter.Sample()
	l.Postage = &letter.Postage{Image: "/etc/passwd"} // darf vom Aufrufer nicht kommen
	raw, _ := json.Marshal(l)

	// Vorschau mit Platzhalter, ohne Kauf
	res := post(t, ts, "/api/preview", json.RawMessage(raw))
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || fake.bought.Load() != 0 {
		t.Fatalf("Vorschau: %d %s", res.StatusCode, body[:min(len(body), 300)])
	}

	snd := &store.SenderProfile{Label: "Test", Name: "Briefwerk Test",
		PostageAddress: store.PostalAddress{Name: "Briefwerk Test", Street: "Teststraße 1", Postcode: "10115", City: "Berlin", Country: "DEU"}}
	if err := srv.Store.SaveSender(t.Context(), snd); err != nil {
		t.Fatal(err)
	}
	erika := map[string]any{"first_name": "Erika", "last_name": "Mustermann", "company": "Muster GmbH",
		"street": "Heidestraße 17", "postcode": "51147", "city": "Köln"}
	buy := func(price int, extra map[string]any) (int, store.Stamp, string) {
		body := map[string]any{"product_code": 1, "price_cents": price, "sender_id": snd.ID, "contact": erika}
		for k, v := range extra {
			body[k] = v
		}
		res := post(t, ts, "/api/postage/stamps", body)
		b, _ := io.ReadAll(res.Body)
		var st store.Stamp
		json.Unmarshal(b, &st)
		return res.StatusCode, st, string(b)
	}

	// falscher Preis: kein Kauf
	if code, _, body := buy(90, nil); code != http.StatusConflict || !strings.Contains(body, "0,95 €") || fake.bought.Load() != 0 {
		t.Fatalf("Preisprüfung: %d %s", code, body)
	}
	// Auslandsprodukt für Inlandsempfänger
	if code, _, body := buy(125, map[string]any{"product_code": 10001}); code != http.StatusUnprocessableEntity || !strings.Contains(body, "Auslandsprodukt") {
		t.Fatalf("Inland/Ausland: %d %s", code, body)
	}
	if code, _, _ := buy(95, map[string]any{"sender_id": 999}); code != http.StatusUnprocessableEntity {
		t.Fatalf("unbekannter Absender: %d", code)
	}

	// Kauf für einen Brief: Marke ist zugeordnet, Empfänger übernommen
	l1 := newDraft(t, ts, nil)
	code, st1, msg := buy(95, map[string]any{"letter_id": l1.ID})
	if code != http.StatusCreated || st1.LetterID == nil || *st1.LetterID != l1.ID || fake.bought.Load() != 1 {
		t.Fatalf("Kauf: %d %s", code, msg)
	}
	pos := fake.lastPos.Load().(map[string]any)
	rcv := pos["address"].(map[string]any)["receiver"].(map[string]any)
	if pos["voucherLayout"] != "ADDRESS_ZONE" || rcv["additionalName"] != "Muster GmbH" || rcv["addressLine1"] != "Heidestraße 17" || rcv["country"] != "DEU" {
		t.Fatalf("an die Post gesendet: %v", pos)
	}
	var got store.Letter
	call(t, ts, "GET", "/api/letters/"+itoa(l1.ID), nil, &got)
	if got.Stamp == nil || got.Stamp.ID != st1.ID || !strings.Contains(got.Recipient, "Muster GmbH") || !bytes.Contains(got.Draft, []byte(`"Heidestraße 17"`)) {
		t.Fatalf("Brief nach Kauf: %+v %s", got, got.Draft)
	}
	if code, _, _ := buy(95, map[string]any{"letter_id": l1.ID}); code != http.StatusConflict {
		t.Fatalf("zweite Marke für denselben Brief: %d", code)
	}

	// PDF erzeugen: Marke in Originalgröße; das Herunterladen zählt als Ausgabe
	m := pdfFor(t, ts, l1.ID, map[string]any{"letter": json.RawMessage(raw), "mode": "flat"})
	if m.Code != http.StatusCreated || m.DLCode != 200 || !bytes.HasPrefix(m.File, []byte("%PDF-")) {
		t.Fatalf("PDF: %d %s", m.Code, m.Err)
	}
	pdf := m.File
	if !bytes.Contains(pdf, []byte("/Subtype /Image")) && !bytes.Contains(pdf, []byte("/Subtype/Image")) {
		t.Error("PDF enthält kein Bild der Marke")
	}
	id := m.ArchiveID
	var e store.ArchiveEntry
	call(t, ts, "GET", "/api/archive/"+id, nil, &e)
	if len(e.Stamps) != 1 || e.Stamps[0].VoucherID != "A006552000000001" || e.Stamps[0].PriceCents != 95 || len(e.Stamps[0].Prints) != 1 {
		t.Fatalf("Archiv-Marke: %+v", e.Stamps)
	}
	var snap letter.Letter
	json.Unmarshal(e.Letter, &snap)
	if snap.Postage == nil || snap.Postage.Image != "/assets/internetmarke.png" || math.Abs(snap.Postage.Width-76.2) > 0.01 || math.Abs(snap.Postage.Height-38.1) > 0.01 {
		t.Fatalf("Marke im Brief: %+v", snap.Postage)
	}

	// erneute Ausgabe: weiche Sperre (Einzeldatei und Herunterladen)
	fileURL := "/api/archive/" + id + "/files/" + itoa(e.Files[0].ID)
	for _, u := range []string{fileURL, "/api/archive/" + id + "/download"} {
		r2, _ := http.Get(ts.URL + u)
		b2, _ := io.ReadAll(r2.Body)
		r2.Body.Close()
		if r2.StatusCode != http.StatusConflict || !strings.Contains(string(b2), "reprint_required") {
			t.Fatalf("Nachdruck ohne Bestätigung (%s): %d %s", u, r2.StatusCode, b2)
		}
	}
	r2, _ := http.Get(ts.URL + fileURL + "?reprint=1&download=1")
	b2, _ := io.ReadAll(r2.Body)
	r2.Body.Close()
	if r2.StatusCode != 200 || !bytes.Equal(b2, pdf) || r2.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("Nachdruck: %d %q", r2.StatusCode, r2.Header.Get("Cache-Control"))
	}
	call(t, ts, "GET", "/api/archive/"+id, nil, &e)
	if p := e.Stamps[0].Prints; len(p) != 2 || p[0].Reprint || !p[1].Reprint {
		t.Fatalf("Druckvermerke: %+v", p)
	}
	if d := e.Downloads; len(d) != 2 || d[0].Reprint || !d[1].Reprint {
		t.Fatalf("Downloads: %+v", d)
	}
	// neue Fassung desselben Briefs: dieselbe Marke, Herunterladen ist ein Nachdruck
	res = post(t, ts, "/api/letters/"+itoa(l1.ID)+"/pdf", map[string]any{"letter": json.RawMessage(raw)})
	var v2 struct {
		ArchiveID int64 `json:"archive_id"`
	}
	json.NewDecoder(res.Body).Decode(&v2)
	if res.StatusCode != http.StatusCreated || fake.bought.Load() != 1 {
		t.Fatalf("zweite Fassung: %d", res.StatusCode)
	}
	if r3, _ := http.Get(ts.URL + "/api/archive/" + itoa(v2.ArchiveID) + "/download"); r3.StatusCode != http.StatusConflict {
		t.Fatalf("zweite Fassung ohne Rückfrage ausgegeben: %d", r3.StatusCode)
	}

	// Tageslimit 2,00 €: zweite Marke (ohne Brief) geht, dritte nicht
	call(t, ts, "GET", "/api/postage", nil, &info)
	if info["spent_today_cents"] != 95.0 {
		t.Fatalf("heute: %v", info)
	}
	code, st2, msg := buy(95, nil)
	if code != http.StatusCreated || st2.LetterID != nil || !bytes.Contains(st2.Contact, []byte("Mustermann")) {
		t.Fatalf("zweiter Kauf: %d %s", code, msg)
	}
	if code, _, body := buy(95, nil); code != http.StatusConflict || !strings.Contains(body, "Tageslimit") || fake.bought.Load() != 2 {
		t.Fatalf("Tageslimit: %d %s", code, body)
	}

	// Erstattung der ersten Marke; danach zählt sie nicht mehr zum Limit
	var ref map[string]any
	if st := call(t, ts, "POST", "/api/postage/stamps/"+itoa(st1.ID)+"/refund", nil, &ref); st != 200 || ref["refund_status"] != "refunded" {
		t.Fatalf("Erstattung: %d %v", st, ref)
	}
	if st := call(t, ts, "POST", "/api/postage/stamps/"+itoa(st1.ID)+"/refund", nil, nil); st != http.StatusConflict {
		t.Fatalf("doppelte Erstattung: %d", st)
	}
	call(t, ts, "GET", "/api/postage", nil, &info)
	if info["spent_today_cents"] != 95.0 {
		t.Fatalf("nach Erstattung: %v", info)
	}
	// erstattete Marke: keine neue Fassung mehr
	if m := pdfFor(t, ts, l1.ID, map[string]any{"letter": json.RawMessage(raw)}); m.Code != http.StatusConflict {
		t.Fatalf("Fassung mit erstatteter Marke: %d", m.Code)
	}
	var cc map[string]any
	call(t, ts, "GET", "/api/postage/country?name=POLEN", nil, &cc)
	if cc["code"] != "POL" {
		t.Fatalf("Land: %v", cc)
	}

	// freie Marke einem Brief mit anderem Empfänger zuordnen: Empfänger wird ersetzt
	l2 := newDraft(t, ts, map[string]any{"recipient": []string{"Jemand anderes"},
		"draft": json.RawMessage(`{"recipient":{"contact":{"last_name":"Anders"},"fromBook":false},"fields":{"subject":"x"}}`)})
	if code := call(t, ts, "PUT", "/api/letters/"+itoa(l2.ID)+"/stamp", map[string]any{"stamp_id": st2.ID}, &got); code != 200 {
		t.Fatalf("zuordnen: %d", code)
	}
	if got.Stamp == nil || got.Stamp.ID != st2.ID || !strings.HasPrefix(got.Recipient, "Muster GmbH") || bytes.Contains(got.Draft, []byte("Anders")) || !bytes.Contains(got.Draft, []byte(`"subject":"x"`)) {
		t.Fatalf("nach Zuordnen: %+v %s", got, got.Draft)
	}
	l3 := newDraft(t, ts, nil)
	if code := call(t, ts, "PUT", "/api/letters/"+itoa(l3.ID)+"/stamp", map[string]any{"stamp_id": st2.ID}, nil); code != http.StatusConflict {
		t.Fatalf("Marke eines anderen Briefs: %d", code)
	}
	if code := call(t, ts, "PUT", "/api/letters/"+itoa(l3.ID)+"/stamp", map[string]any{"stamp_id": st1.ID}, nil); code != http.StatusConflict {
		t.Fatalf("erstattete Marke zugeordnet: %d", code)
	}
	// noch nicht ausgegeben: lösen und woanders zuordnen geht
	var loose store.Letter
	call(t, ts, "DELETE", "/api/letters/"+itoa(l2.ID)+"/stamp", nil, &loose)
	if loose.Stamp != nil || loose.ID != l2.ID {
		t.Fatal("Marke nicht gelöst")
	}
	if code := call(t, ts, "PUT", "/api/letters/"+itoa(l3.ID)+"/stamp", map[string]any{"stamp_id": st2.ID}, nil); code != 200 {
		t.Fatalf("umhängen: %d", code)
	}
	if m := pdfFor(t, ts, l3.ID, map[string]any{"letter": json.RawMessage(raw)}); m.Code != 201 || m.DLCode != 200 {
		t.Fatalf("PDF mit umgehängter Marke: %d %s", m.Code, m.Err)
	}
	// ausgegeben: auch nach dem Löschen des Briefs nicht mehr verwendbar
	if code := call(t, ts, "DELETE", "/api/letters/"+itoa(l3.ID), nil, nil); code != http.StatusNoContent {
		t.Fatalf("Brief löschen: %d", code)
	}
	if code := call(t, ts, "PUT", "/api/letters/"+itoa(l2.ID)+"/stamp", map[string]any{"stamp_id": st2.ID}, nil); code != http.StatusConflict {
		t.Fatalf("ausgegebene Marke wiederverwendet: %d", code)
	}

	// alte Marke ohne Kontakt: Empfänger aus den Feldern der Post
	free := &store.Stamp{ShopOrderID: "1", VoucherID: "FREI", ProductCode: 1, ProductName: "Standardbrief", PriceCents: 95, PNG: fake.png,
		Receiver: store.PostalAddress{Name: "Jan Kowalski", Street: "ul. Marszałkowska 1", Postcode: "00-950", City: "Warszawa", Country: "POL"}}
	if err := srv.Store.AddStamp(t.Context(), free); err != nil {
		t.Fatal(err)
	}
	if code := call(t, ts, "PUT", "/api/letters/"+itoa(l2.ID)+"/stamp", map[string]any{"stamp_id": free.ID}, &got); code != 200 || !strings.Contains(got.Recipient, "Jan Kowalski") {
		t.Fatalf("alte Marke: %d %q", code, got.Recipient)
	}
	// Serienbrief bekommt keine Marke
	sd := newDraft(t, ts, map[string]any{"kind": "series"})
	if code, _, _ := buy(95, map[string]any{"letter_id": sd.ID}); code != http.StatusUnprocessableEntity {
		t.Fatalf("Serienbrief: %d", code)
	}
}

func TestPostageOff(t *testing.T) {
	ts := newTestServer(t)
	var info map[string]any
	call(t, ts, "GET", "/api/postage", nil, &info)
	if info["enabled"] != false {
		t.Fatal(info)
	}
	if code := call(t, ts, "POST", "/api/postage/stamps", map[string]any{"product_code": 1}, nil); code != http.StatusConflict {
		t.Fatalf("ohne Porto: %d", code)
	}
}

func TestPNGSize(t *testing.T) {
	w, h, err := pngSizeMM(testStampPNG(t))
	if err != nil || math.Abs(w-76.2) > 0.01 || math.Abs(h-38.1) > 0.01 {
		t.Fatal(w, h, err)
	}
	if _, _, err := pngSizeMM([]byte("kein png")); err == nil {
		t.Fatal("kein Fehler")
	}
}

func TestPostageCheck(t *testing.T) {
	ts := newTestServer(t)
	var out struct {
		Receiver store.PostalAddress
		Problems []string
	}
	call(t, ts, "POST", "/api/postage/check", map[string]any{
		"contact": map[string]any{"salutation": "herr", "title": "Dr.", "first_name": "Jan", "last_name": "Kowalski",
			"company": "Firma Testowa", "department": "Zakupy", "street": "ul. Marszałkowska 1", "address_extra": "lok. 5",
			"postcode": "00-950", "city": "Warszawa", "country": "POLEN"},
		"sender": map[string]any{"name": "Briefwerk", "street": "Teststraße 1", "postcode": "1011", "city": "Berlin"},
	}, &out)
	r := out.Receiver
	if r.Name != "Herr Dr. Jan Kowalski" || r.AdditionalName != "Firma Testowa, Zakupy" || r.Extra != "lok. 5" || r.Country != "POL" || r.Postcode != "00-950" {
		t.Fatalf("Empfänger: %+v", r)
	}
	var raw map[string]any
	call(t, ts, "POST", "/api/postage/check", map[string]any{"contact": map[string]any{"first_name": "Jan", "last_name": "K", "company": "F",
		"street": "S 1", "address_extra": "lok. 5", "postcode": "00-950", "city": "W", "country": "POLEN"}}, &raw)
	if raw["warnings"] == nil {
		t.Error("keine Warnung bei 6 Zeilen")
	}
	if len(out.Problems) != 1 || !strings.Contains(out.Problems[0], "Absender: deutsche Postleitzahl") {
		t.Fatalf("Probleme: %q", out.Problems)
	}
	call(t, ts, "POST", "/api/postage/check", map[string]any{
		"contact": map[string]any{"company": "Amt", "department": "Poststelle", "street": "Weg 1", "postcode": "12345", "city": "Ort", "country": "Atlantis"},
		"sender":  map[string]any{},
	}, &out)
	// Firma oben, Abteilung darunter
	if out.Receiver.Name != "Poststelle" || out.Receiver.AdditionalName != "Amt" || len(out.Problems) != 2 {
		t.Fatalf("Firma ohne Person: %+v %q", out.Receiver, out.Problems)
	}
}

func TestReceiverCompanyOnly(t *testing.T) {
	a, _ := receiverFromContact(contact.Contact{Company: "Bäckerei Krüger", Street: "Hauptstraße 18", Postcode: "60311", City: "Frankfurt am Main"})
	if a.Name != "Bäckerei Krüger" || a.AdditionalName != "" {
		t.Fatalf("nur Firma: %+v", a)
	}
}
