package internetmarke

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// fakePNG ist ein gültiger PNG-Anfang (für extractPNG genügt die Signatur).
var fakePNG = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...)

type fake struct {
	t       *testing.T
	logins  atomic.Int32
	order   map[string]any
	retoure map[string]any
	zip     bool
	srv     *httptest.Server
}

func newFake(t *testing.T) *fake {
	f := &fake{t: t}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /im/{$}", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"amp":{"name":"pcf-1click-internetmarke"}}`)
	})
	mux.HandleFunc("POST /im/user", func(w http.ResponseWriter, r *http.Request) {
		if ct := r.Header.Get("Content-Type"); ct != "application/x-www-form-urlencoded" {
			t.Errorf("Login Content-Type %q", ct)
		}
		r.ParseForm()
		if r.Form.Get("grant_type") != "client_credentials" || r.Form.Get("client_id") != "key" ||
			r.Form.Get("client_secret") != "secret" || r.Form.Get("username") != "u@example.org" || r.Form.Get("password") != "pw" {
			w.WriteHeader(401)
			io.WriteString(w, `{"statusCode":401,"title":"Unauthorized","detail":"falsch"}`)
			return
		}
		f.logins.Add(1)
		io.WriteString(w, `{"access_token":"tok","walletBalance":5000,"expires_in":86400,"token_type":"BearerToken"}`)
	})
	auth := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return false
		}
		return true
	}
	mux.HandleFunc("POST /im/app/shoppingcart", func(w http.ResponseWriter, r *http.Request) {
		if auth(w, r) {
			io.WriteString(w, `{"shopOrderId":"1258875302"}`)
		}
	})
	mux.HandleFunc("POST /im/app/shoppingcart/png", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		json.NewDecoder(r.Body).Decode(&f.order)
		io.WriteString(w, `{"link":"`+f.srv.URL+`/dl/marke","shoppingCart":{"shopOrderId":"1258875302","voucherList":[{"voucherId":"A006552C600000000017","trackId":null}]},"walletBallance":4905}`)
	})
	mux.HandleFunc("GET /dl/marke", func(w http.ResponseWriter, r *http.Request) {
		if !f.zip {
			w.Write(fakePNG)
			return
		}
		zw := zip.NewWriter(w)
		fw, _ := zw.Create("0.png")
		fw.Write(fakePNG)
		zw.Close()
	})
	mux.HandleFunc("POST /im/app/retoure", func(w http.ResponseWriter, r *http.Request) {
		if auth(w, r) {
			json.NewDecoder(r.Body).Decode(&f.retoure)
			io.WriteString(w, `{"shopRetoureId":"17943156","retoureTransactionId":4711}`)
		}
	})
	mux.HandleFunc("GET /im/app/retoure", func(w http.ResponseWriter, r *http.Request) {
		if auth(w, r) && r.URL.Query().Get("shopRetoureId") == "17943156" {
			io.WriteString(w, `{"RetrieveRetoureStateResponse":[{"shopRetoureId":"17943156","totalCount":1,"countStillOpen":0,"retourePrice":95,"refundedVouchers":[{"voucherId":"A006552C600000000017"}],"notRefundedVouchers":[]}]}`)
		}
	})
	mux.HandleFunc("GET /products", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("dhl-api-key") != "key" {
			w.WriteHeader(401)
			return
		}
		q := r.URL.Query()
		if q.Get("profile") != "IM-PARTNER" || q.Get("shortVersion") != "true" {
			t.Errorf("Products-Parameter %v", q)
		}
		price := "0.95"
		if q.Get("date") == "2027-01-01" {
			price = "1.00"
		}
		io.WriteString(w, `{"shortSalesProducts":[
		 {"extProductid":"1","extProductname":"Standardbrief","transport":"national","grossprice":`+price+`,"startDate":"2025-01-01T00:00:00","endDate":"2026-12-31T23:59:59","maxLength":235,"maxWidth":125,"maxHeight":5,"maxWeight":20},
		 {"extProductid":"290","extProductname":"Warensendung","transport":"national","grossprice":2.7},
		 {"extProductid":"10001","extProductname":"Standardbrief Intern. GK","transport":"international","grossprice":1.25}]}`)
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fake) client(t *testing.T) *Client {
	c, err := New(Config{ClientID: "key", ClientSecret: "secret", Username: "u@example.org", Password: "pw",
		BaseURL: f.srv.URL + "/im", ProductsURL: f.srv.URL + "/products"})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

var (
	sender   = Address{Name: "Briefwerk Test", AddressLine1: "Teststraße 1", PostalCode: "10115", City: "Berlin", Country: "DEU"}
	receiver = Address{Name: "Jan Kowalski", AddressLine1: "ul. Marszałkowska 1", PostalCode: "00-950", City: "Warszawa", Country: "POL"}
)

func TestNewMissing(t *testing.T) {
	_, err := New(Config{ClientID: "k"})
	if err == nil || !strings.Contains(err.Error(), "API Secret") || !strings.Contains(err.Error(), "Portokasse-Passwort") {
		t.Fatalf("err = %v", err)
	}
	if _, err := New(Config{ClientID: "k", ClientSecret: "s", Username: "u", Password: strings.Repeat("x", 23)}); err == nil {
		t.Fatal("zu langes Passwort angenommen")
	}
}

func TestBuyAndRefund(t *testing.T) {
	for _, zipped := range []bool{false, true} {
		f := newFake(t)
		f.zip = zipped
		c := f.client(t)
		ctx := context.Background()
		if err := c.Health(ctx); err != nil {
			t.Fatal(err)
		}
		s, err := c.BuyPNG(ctx, 10001, 125, sender, receiver)
		if err != nil {
			t.Fatal(err)
		}
		if s.ShopOrderID != "1258875302" || s.VoucherID != "A006552C600000000017" || s.TrackID != "" || s.Balance != 4905 || !bytes.Equal(s.PNG, fakePNG) {
			t.Fatalf("stamp = %+v", s)
		}
		if f.order["type"] != "AppShoppingCartPNGRequest" || f.order["dpi"] != "DPI300" || f.order["total"] != 125.0 || f.order["shopOrderId"] != "1258875302" {
			t.Fatalf("order = %v", f.order)
		}
		pos := f.order["positions"].([]any)[0].(map[string]any)
		if pos["positionType"] != "AppShoppingCartPosition" || pos["voucherLayout"] != "ADDRESS_ZONE" || pos["productCode"] != 10001.0 {
			t.Fatalf("position = %v", pos)
		}
		rcv := pos["address"].(map[string]any)["receiver"].(map[string]any)
		if rcv["postalCode"] != "00-950" || rcv["country"] != "POL" {
			t.Fatalf("receiver = %v", rcv)
		}
		if _, ok := rcv["additionalName"]; ok {
			t.Fatal("leeres additionalName gesendet")
		}
		id, err := c.Refund(ctx, s.ShopOrderID, s.VoucherID)
		if err != nil || id != "17943156" {
			t.Fatal(id, err)
		}
		st, err := c.RefundStatus(ctx, id)
		if err != nil || st.StillOpen != 0 || len(st.Refunded) != 1 || st.Cents != 95 {
			t.Fatalf("%+v %v", st, err)
		}
		if n := f.logins.Load(); n != 1 {
			t.Fatalf("%d Anmeldungen, erwartet 1 (Token wiederverwenden)", n)
		}
	}
}

func TestLoginRejected(t *testing.T) {
	f := newFake(t)
	c, _ := New(Config{ClientID: "key", ClientSecret: "falsch", Username: "u@example.org", Password: "pw", BaseURL: f.srv.URL + "/im"})
	_, err := c.Balance(context.Background())
	var ae *APIError
	if !errorsAs(err, &ae) || ae.Status != 401 || !strings.Contains(err.Error(), "Geschäftsanwendungen") || !strings.Contains(err.Error(), "falsch") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatal("Fehlermeldung enthält Zugangsdaten")
	}
}

func TestValidate(t *testing.T) {
	bad := Address{Name: "A", AddressLine1: "B", PostalCode: "1234", City: "C", Country: "DEU"}
	if err := bad.Validate("Empfänger"); err == nil || !strings.Contains(err.Error(), "5 Ziffern") {
		t.Fatalf("err = %v", err)
	}
	if err := receiver.Validate("Empfänger"); err != nil {
		t.Fatal(err)
	}
	long := sender
	long.Name = strings.Repeat("ä", 51)
	if err := long.Validate("Absender"); err == nil || !strings.Contains(err.Error(), "51 Zeichen") {
		t.Fatalf("err = %v", err)
	}
}

func TestProducts(t *testing.T) {
	f := newFake(t)
	c := f.client(t)
	ps, err := c.Products(context.Background(), "")
	if err != nil || len(ps) != 3 {
		t.Fatal(ps, err)
	}
	if p := ps[0]; p.Code != 1 || p.PriceCents != 95 || p.MaxWeight != 20 || p.MaxLength != 235 || p.Transport != "national" || p.EndDate == "" {
		t.Fatalf("%+v", p)
	}
	if IsLetterProduct(ps[1]) || !IsLetterProduct(ps[2]) {
		t.Fatal("Filter Briefprodukte")
	}
	ps, _ = c.Products(context.Background(), "2027-01-01")
	if ps[0].PriceCents != 100 {
		t.Fatalf("2027: %+v", ps[0])
	}
}

func TestExtractPNG(t *testing.T) {
	if _, err := extractPNG([]byte("%PDF-1.4")); err == nil {
		t.Fatal("PDF als PNG angenommen")
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, n := range []string{"a.png", "b.png"} {
		w, _ := zw.Create(n)
		w.Write(fakePNG)
	}
	zw.Close()
	if _, err := extractPNG(buf.Bytes()); err == nil {
		t.Fatal("ZIP mit zwei PNG angenommen")
	}
}

func errorsAs(err error, target **APIError) bool { return errors.As(err, target) }

func TestCountryCode(t *testing.T) {
	for in, want := range map[string]string{"": "DEU", "POLEN": "POL", "Österreich": "AUT", "schweiz": "CHE", "pol": "POL", "Färöer (DK)": "FRO"} {
		if got, ok := CountryCode(in); !ok || got != want {
			t.Errorf("CountryCode(%q) = %q, %v; erwartet %q", in, got, ok, want)
		}
	}
	if _, ok := CountryCode("Atlantis"); ok {
		t.Error("Atlantis gefunden")
	}
}
