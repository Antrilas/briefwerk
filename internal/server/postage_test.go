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

	sender := store.PostalAddress{Name: "Briefwerk Test", Street: "Teststraße 1", Postcode: "10115", City: "Berlin", Country: "DEU"}
	receiver := store.PostalAddress{Name: "Erika Mustermann", AdditionalName: "Muster GmbH", Street: "Heidestraße 17", Postcode: "51147", City: "Köln", Country: "deu"}
	order := func(price int) map[string]any {
		return map[string]any{"letter": json.RawMessage(raw), "mode": "flat",
			"postage": map[string]any{"product_code": 1, "price_cents": price, "sender": sender, "receiver": receiver}}
	}

	// falscher Preis: kein Kauf
	res = post(t, ts, "/api/letters", order(90))
	body, _ = io.ReadAll(res.Body)
	if res.StatusCode != http.StatusConflict || !strings.Contains(string(body), "0,95 €") || fake.bought.Load() != 0 {
		t.Fatalf("Preisprüfung: %d %s", res.StatusCode, body)
	}
	// Auslandsprodukt für Inlandsempfänger
	bad := order(125)
	bad["postage"].(map[string]any)["product_code"] = 10001
	res = post(t, ts, "/api/letters", bad)
	body, _ = io.ReadAll(res.Body)
	if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "Auslandsprodukt") {
		t.Fatalf("Inland/Ausland: %d %s", res.StatusCode, body)
	}

	// Kauf
	res = post(t, ts, "/api/letters", order(95))
	pdf, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || !bytes.HasPrefix(pdf, []byte("%PDF-")) || fake.bought.Load() != 1 {
		t.Fatalf("Kauf: %d %s", res.StatusCode, pdf[:min(len(pdf), 300)])
	}
	if !bytes.Contains(pdf, []byte("/Subtype /Image")) && !bytes.Contains(pdf, []byte("/Subtype/Image")) {
		t.Error("PDF enthält kein Bild der Marke")
	}
	pos := fake.lastPos.Load().(map[string]any)
	rcv := pos["address"].(map[string]any)["receiver"].(map[string]any)
	if pos["voucherLayout"] != "ADDRESS_ZONE" || rcv["additionalName"] != "Muster GmbH" || rcv["addressLine1"] != "Heidestraße 17" || rcv["country"] != "DEU" {
		t.Fatalf("an die Post gesendet: %v", pos)
	}
	id := res.Header.Get("X-Briefwerk-Archive-Id")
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

	// erneute Ausgabe: weiche Sperre
	fileURL := "/api/archive/" + id + "/files/" + itoa(e.Files[0].ID)
	r2, _ := http.Get(ts.URL + fileURL)
	b2, _ := io.ReadAll(r2.Body)
	r2.Body.Close()
	if r2.StatusCode != http.StatusConflict || !strings.Contains(string(b2), "reprint_required") {
		t.Fatalf("Nachdruck ohne Bestätigung: %d %s", r2.StatusCode, b2)
	}
	r2, _ = http.Get(ts.URL + fileURL + "?reprint=1")
	b2, _ = io.ReadAll(r2.Body)
	r2.Body.Close()
	if r2.StatusCode != 200 || !bytes.Equal(b2, pdf) || r2.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("Nachdruck: %d %q", r2.StatusCode, r2.Header.Get("Cache-Control"))
	}
	call(t, ts, "GET", "/api/archive/"+id, nil, &e)
	if p := e.Stamps[0].Prints; len(p) != 2 || p[0].Reprint || !p[1].Reprint {
		t.Fatalf("Druckvermerke: %+v", p)
	}

	// Tageslimit 2,00 €: zweite Marke (1,90 €) geht, dritte nicht
	call(t, ts, "GET", "/api/postage", nil, &info)
	if info["spent_today_cents"] != 95.0 {
		t.Fatalf("heute: %v", info)
	}
	if res = post(t, ts, "/api/letters", order(95)); res.StatusCode != 200 {
		t.Fatalf("zweiter Kauf: %d", res.StatusCode)
	}
	res = post(t, ts, "/api/letters", order(95))
	body, _ = io.ReadAll(res.Body)
	if res.StatusCode != http.StatusConflict || !strings.Contains(string(body), "Tageslimit") || fake.bought.Load() != 2 {
		t.Fatalf("Tageslimit: %d %s", res.StatusCode, body)
	}

	// Erstattung der ersten Marke; danach zählt sie nicht mehr zum Limit
	var ref map[string]any
	if st := call(t, ts, "POST", "/api/postage/stamps/"+itoa(e.Stamps[0].ID)+"/refund", nil, &ref); st != 200 || ref["refund_status"] != "refunded" {
		t.Fatalf("Erstattung: %d %v", st, ref)
	}
	if st := call(t, ts, "POST", "/api/postage/stamps/"+itoa(e.Stamps[0].ID)+"/refund", nil, nil); st != http.StatusConflict {
		t.Fatalf("doppelte Erstattung: %d", st)
	}
	call(t, ts, "GET", "/api/postage", nil, &info)
	if info["spent_today_cents"] != 95.0 {
		t.Fatalf("nach Erstattung: %v", info)
	}
	var cc map[string]any
	call(t, ts, "GET", "/api/postage/country?name=POLEN", nil, &cc)
	if cc["code"] != "POL" {
		t.Fatalf("Land: %v", cc)
	}

	// Marke schon gekauft, aber noch keinem Brief zugeordnet: wiederverwenden
	free := &store.Stamp{ShopOrderID: "1", VoucherID: "FREI", ProductCode: 1, ProductName: "Standardbrief", PriceCents: 95, PNG: fake.png}
	if err := srv.Store.AddStamp(t.Context(), free); err != nil {
		t.Fatal(err)
	}
	reuse := order(0)
	reuse["postage"].(map[string]any)["stamp_id"] = free.ID
	res = post(t, ts, "/api/letters", reuse)
	if res.StatusCode != 200 || fake.bought.Load() != 2 {
		t.Fatalf("Wiederverwendung: %d, %d Käufe", res.StatusCode, fake.bought.Load())
	}
	if res = post(t, ts, "/api/letters", reuse); res.StatusCode != http.StatusConflict {
		t.Fatalf("zweite Verwendung derselben Marke: %d", res.StatusCode)
	}
	// gedruckt, Archiveintrag gelöscht: trotzdem nicht wiederverwendbar
	var all struct{ Stamps []store.Stamp }
	call(t, ts, "GET", "/api/postage/stamps", nil, &all)
	for _, s := range all.Stamps {
		if s.VoucherID == "FREI" && s.ArchiveID != nil {
			call(t, ts, "DELETE", "/api/archive/"+itoa(*s.ArchiveID), nil, nil)
		}
	}
	if res = post(t, ts, "/api/letters", reuse); res.StatusCode != http.StatusConflict {
		t.Fatalf("Marke eines gelöschten Archiveintrags wiederverwendet: %d", res.StatusCode)
	}
}

func TestPostageOff(t *testing.T) {
	ts := newTestServer(t)
	var info map[string]any
	call(t, ts, "GET", "/api/postage", nil, &info)
	if info["enabled"] != false {
		t.Fatal(info)
	}
	l := letter.Sample()
	raw, _ := json.Marshal(l)
	res := post(t, ts, "/api/letters", map[string]any{"letter": json.RawMessage(raw), "postage": map[string]any{"product_code": 1}})
	if !hasTypst() {
		return
	}
	if res.StatusCode != http.StatusConflict {
		t.Fatalf("ohne Porto: %d", res.StatusCode)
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
	if out.Receiver.Name != "Amt" || out.Receiver.AdditionalName != "Poststelle" || len(out.Problems) != 2 {
		t.Fatalf("Firma ohne Person: %+v %q", out.Receiver, out.Problems)
	}
}
