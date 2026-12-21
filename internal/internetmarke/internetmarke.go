// Package internetmarke kauft Briefmarken über die INTERNETMARKE REST-API der
// Deutschen Post (v1.30) und liest Produkte und Preise aus der Products API.
//
// Alle Abläufe und Feldnamen sind gegen die Spezifikation, die Doku im DHL
// Developer Portal und Testkäufe mit der Entwickler-Portokasse geprüft
// (Prüfliste internetmarke-pruefliste.md):
//   - Anmeldung: POST /user (form-urlencoded, grant_type=client_credentials,
//     client_id = API Key, client_secret = API Secret, username/password der
//     Portokasse). Antwort access_token, walletBalance (Cent), expires_in (s).
//   - Kauf: POST /app/shoppingcart → shopOrderId, dann POST
//     /app/shoppingcart/png mit dpi DPI300 und voucherLayout ADDRESS_ZONE.
//     Antwort link, shoppingCart.voucherList[].voucherId, walletBallance (sic).
//   - Erstattung: POST /app/retoure, Status GET /app/retoure?shopRetoureId=.
//   - Products API: GET …/products?profile=IM-PARTNER&shortVersion=true mit
//     Header dhl-api-key, optional &date=JJJJ-MM-TT.
//
// Bei nationalen Sendungen ist die voucherId die Sendungsnummer (Auskunft
// des Post-Supports); trackId ist nur bei internationalen Einschreiben gefüllt.
package internetmarke

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	DefaultBaseURL     = "https://api-eu.dhl.com/post/de/shipping/im/v1"
	DefaultProductsURL = "https://api-eu.dhl.com/post/de/information/products/v1/products"
)

// Config enthält die Zugangsdaten. Sie kommen nur aus der Umgebung und werden
// nie gespeichert, protokolliert oder ausgegeben.
type Config struct {
	ClientID     string // API Key der App im DHL Developer Portal
	ClientSecret string // API Secret der App
	Username     string // E-Mail der Portokasse
	Password     string // Passwort der Portokasse (höchstens 22 Zeichen)
	BaseURL      string // leer = DefaultBaseURL
	ProductsURL  string // leer = DefaultProductsURL
	HTTP         *http.Client
}

// Client spricht die API an. Er ist für gleichzeitige Aufrufe geeignet.
type Client struct {
	cfg Config

	mu       sync.Mutex
	token    string
	tokenExp time.Time
	balance  int // Cent, Stand der letzten Antwort
	products map[string]cachedProducts
}

type cachedProducts struct {
	at   time.Time
	list []Product
}

// New prüft die Zugangsdaten auf Vollständigkeit.
func New(cfg Config) (*Client, error) {
	var miss []string
	for _, f := range []struct{ v, name string }{
		{cfg.ClientID, "API Key"}, {cfg.ClientSecret, "API Secret"},
		{cfg.Username, "Portokasse-Benutzer"}, {cfg.Password, "Portokasse-Passwort"},
	} {
		if strings.TrimSpace(f.v) == "" {
			miss = append(miss, f.name)
		}
	}
	if len(miss) > 0 {
		return nil, fmt.Errorf("Internetmarke: es fehlt %s", strings.Join(miss, ", "))
	}
	if len(cfg.Password) > 22 {
		return nil, errors.New("Internetmarke: das Passwort der Portokasse darf höchstens 22 Zeichen haben")
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	if cfg.ProductsURL == "" {
		cfg.ProductsURL = DefaultProductsURL
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	if cfg.HTTP == nil {
		cfg.HTTP = &http.Client{Timeout: 60 * time.Second}
	}
	return &Client{cfg: cfg, products: map[string]cachedProducts{}}, nil
}

// APIError ist eine Fehlerantwort der Post (statusCode, title, detail).
type APIError struct {
	Status int
	Title  string
	Detail string

	// keyOnly: Anfrage nur mit dem API Key (Products API), ohne Portokasse.
	keyOnly bool
}

func (e *APIError) Error() string {
	msg := "Deutsche Post antwortet mit HTTP " + strconv.Itoa(e.Status)
	switch {
	case e.Status == http.StatusUnauthorized && e.keyOnly:
		msg += " (API Key abgelehnt: den API Key der App „Briefwerk“ aus dem DHL Developer Portal prüfen; die Portokasse ist hier nicht beteiligt)"
	case e.Status == http.StatusUnauthorized:
		msg += " (Anmeldung abgelehnt: API Key, API Secret und Portokasse-Zugang prüfen und die App „Briefwerk“ in der Portokasse unter „Meine Daten → Geschäftsanwendungen“ freigeben)"
	case e.Status == http.StatusTooManyRequests:
		msg += " (zu viele Anfragen, bitte später erneut versuchen)"
	}
	if e.Title != "" {
		msg += ": " + e.Title
	}
	if e.Detail != "" {
		msg += " – " + e.Detail
	}
	return msg
}

func apiError(status int, body []byte) error {
	e := &APIError{Status: status}
	var j struct {
		Title, Detail, Message string
		// Die Anmeldung liefert ggf. OAuth-Felder
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	if json.Unmarshal(body, &j) == nil {
		e.Title = firstOf(j.Title, j.Error)
		e.Detail = firstOf(j.Detail, j.ErrorDescription, j.Message)
	}
	if e.Title == "" && e.Detail == "" {
		e.Detail = strings.TrimSpace(string(body[:min(len(body), 300)]))
	}
	return e
}

func firstOf(s ...string) string {
	for _, v := range s {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// do schickt eine Anfrage; body wird als JSON gesendet (nil = kein Inhalt).
func (c *Client) do(ctx context.Context, method, url string, header http.Header, body []byte, contentType string) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return 0, nil, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := c.cfg.HTTP.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("Deutsche Post nicht erreichbar: %w", err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 32<<20))
	return res.StatusCode, data, err
}

// Health prüft GET / (ohne Anmeldung).
func (c *Client) Health(ctx context.Context) error {
	st, body, err := c.do(ctx, http.MethodGet, c.cfg.BaseURL+"/", nil, nil, "")
	if err != nil {
		return err
	}
	if st != http.StatusOK {
		return apiError(st, body)
	}
	return nil
}

// login holt einen neuen Token und das Guthaben.
func (c *Client) login(ctx context.Context) error {
	form := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {c.cfg.ClientID},
		"client_secret": {c.cfg.ClientSecret},
		"username":      {c.cfg.Username},
		"password":      {c.cfg.Password},
	}
	st, body, err := c.do(ctx, http.MethodPost, c.cfg.BaseURL+"/user", nil, []byte(form.Encode()), "application/x-www-form-urlencoded")
	if err != nil {
		return err
	}
	if st != http.StatusOK {
		return apiError(st, body)
	}
	var r struct {
		AccessToken   string `json:"access_token"`
		WalletBalance *int   `json:"walletBalance"`
		ExpiresIn     int    `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &r); err != nil || r.AccessToken == "" {
		return errors.New("Deutsche Post: Anmeldung ohne Token beantwortet")
	}
	if r.ExpiresIn <= 0 {
		r.ExpiresIn = 3000
	}
	c.token = r.AccessToken
	// fünf Minuten Puffer vor dem Ablauf
	c.tokenExp = time.Now().Add(time.Duration(r.ExpiresIn)*time.Second - 5*time.Minute)
	if r.WalletBalance != nil {
		c.balance = *r.WalletBalance
	}
	return nil
}

// authed führt eine angemeldete Anfrage aus; bei 401 einmal neu anmelden.
func (c *Client) authed(ctx context.Context, method, path string, body []byte) (int, []byte, error) {
	for attempt := 0; ; attempt++ {
		if c.token == "" || time.Now().After(c.tokenExp) {
			if err := c.login(ctx); err != nil {
				return 0, nil, err
			}
		}
		h := http.Header{"Authorization": {"Bearer " + c.token}}
		st, data, err := c.do(ctx, method, c.cfg.BaseURL+path, h, body, "application/json")
		if err == nil && st == http.StatusUnauthorized && attempt == 0 {
			c.token = ""
			continue
		}
		return st, data, err
	}
}

// Balance meldet sich neu an und liefert das aktuelle Guthaben in Cent.
func (c *Client) Balance(ctx context.Context) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.login(ctx); err != nil {
		return 0, err
	}
	return c.balance, nil
}

// Address ist eine Anschrift im Format der API (Grenzen siehe Validate).
type Address struct {
	Name           string `json:"name"`
	AdditionalName string `json:"additionalName,omitempty"`
	AddressLine1   string `json:"addressLine1"`
	AddressLine2   string `json:"addressLine2,omitempty"`
	PostalCode     string `json:"postalCode"`
	City           string `json:"city"`
	Country        string `json:"country"` // ISO-3, z. B. DEU
}

// Validate prüft die Grenzen der Spezifikation. Die PLZ wird laut Post-Support
// nur bei deutschen Adressen fünfstellig geprüft.
func (a Address) Validate(role string) error {
	var errs []error
	check := func(v, name string, max int, required bool) {
		n := len([]rune(v))
		if required && n == 0 {
			errs = append(errs, fmt.Errorf("%s: %s fehlt", role, name))
		} else if n > max {
			errs = append(errs, fmt.Errorf("%s: %s ist %d Zeichen lang, erlaubt sind %d", role, name, n, max))
		}
	}
	check(a.Name, "Name", 50, true)
	check(a.AdditionalName, "Firma/Zusatz", 40, false)
	check(a.AddressLine1, "Straße", 50, true)
	check(a.AddressLine2, "Adresszusatz", 60, false)
	check(a.City, "Ort", 40, true)
	if len(a.Country) != 3 {
		errs = append(errs, fmt.Errorf("%s: Land %q ist kein ISO-3-Code", role, a.Country))
	}
	if a.Country == "DEU" {
		if len(a.PostalCode) != 5 || strings.Trim(a.PostalCode, "0123456789") != "" {
			errs = append(errs, fmt.Errorf("%s: deutsche Postleitzahl muss 5 Ziffern haben", role))
		}
	} else if strings.TrimSpace(a.PostalCode) == "" {
		errs = append(errs, fmt.Errorf("%s: Postleitzahl fehlt", role))
	}
	return errors.Join(errs...)
}

// Stamp ist eine gekaufte Marke.
type Stamp struct {
	ShopOrderID string
	VoucherID   string // national zugleich die Sendungsnummer
	TrackID     string // nur bei internationalen Einschreiben
	PNG         []byte // 300 dpi
	Balance     int    // Guthaben danach in Cent
}

// BuyPNG kauft eine Marke mit Anschrift (ADDRESS_ZONE) als PNG mit 300 dpi.
// priceCents muss dem aktuellen Preis entsprechen (Pflichtfeld total).
func (c *Client) BuyPNG(ctx context.Context, productCode, priceCents int, sender, receiver Address) (*Stamp, error) {
	if err := errors.Join(sender.Validate("Absender"), receiver.Validate("Empfänger")); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	st, body, err := c.authed(ctx, http.MethodPost, "/app/shoppingcart", nil)
	if err != nil {
		return nil, err
	}
	if st != http.StatusOK {
		return nil, apiError(st, body)
	}
	var cart struct {
		ShopOrderID string `json:"shopOrderId"`
	}
	if json.Unmarshal(body, &cart) != nil || cart.ShopOrderID == "" {
		return nil, errors.New("Deutsche Post: Warenkorb ohne shopOrderId")
	}

	type address struct {
		Sender   Address `json:"sender"`
		Receiver Address `json:"receiver"`
	}
	type position struct {
		PositionType  string  `json:"positionType"`
		ProductCode   int     `json:"productCode"`
		VoucherLayout string  `json:"voucherLayout"`
		Address       address `json:"address"`
	}
	order, _ := json.Marshal(struct {
		Type        string     `json:"type"`
		ShopOrderID string     `json:"shopOrderId"`
		Total       int        `json:"total"`
		DPI         string     `json:"dpi"`
		Positions   []position `json:"positions"`
	}{"AppShoppingCartPNGRequest", cart.ShopOrderID, priceCents, "DPI300", []position{{
		PositionType: "AppShoppingCartPosition", ProductCode: productCode, VoucherLayout: "ADDRESS_ZONE",
		Address: address{sender, receiver},
	}}})
	st, body, err = c.authed(ctx, http.MethodPost, "/app/shoppingcart/png", order)
	if err != nil {
		return nil, err
	}
	if st != http.StatusOK {
		return nil, apiError(st, body)
	}
	var r struct {
		Link         string `json:"link"`
		ShoppingCart struct {
			ShopOrderID string `json:"shopOrderId"`
			VoucherList []struct {
				VoucherID string  `json:"voucherId"`
				TrackID   *string `json:"trackId"`
			} `json:"voucherList"`
		} `json:"shoppingCart"`
		WalletBallance *int `json:"walletBallance"`
	}
	if err := json.Unmarshal(body, &r); err != nil || len(r.ShoppingCart.VoucherList) != 1 || r.Link == "" {
		return nil, fmt.Errorf("Deutsche Post: unerwartete Kaufantwort (Bestellung %s, bitte in der Portokasse prüfen)", cart.ShopOrderID)
	}
	s := &Stamp{ShopOrderID: cart.ShopOrderID, VoucherID: r.ShoppingCart.VoucherList[0].VoucherID}
	if t := r.ShoppingCart.VoucherList[0].TrackID; t != nil {
		s.TrackID = *t
	}
	if r.WalletBallance != nil {
		c.balance = *r.WalletBallance
		s.Balance = *r.WalletBallance
	}
	// Der Link ist ohne Anmeldung abrufbar (Testkauf T13).
	st, data, err := c.do(ctx, http.MethodGet, r.Link, nil, nil, "")
	if err != nil || st != http.StatusOK {
		if err == nil {
			err = fmt.Errorf("HTTP %d", st)
		}
		return s, fmt.Errorf("Marke gekauft (Bestellung %s, Marke %s), Download fehlgeschlagen: %w", s.ShopOrderID, s.VoucherID, err)
	}
	png, err := extractPNG(data)
	if err != nil {
		return s, fmt.Errorf("Marke gekauft (Bestellung %s, Marke %s), aber %w", s.ShopOrderID, s.VoucherID, err)
	}
	s.PNG = png
	return s, nil
}

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

// extractPNG nimmt eine PNG direkt oder die einzige PNG aus einem ZIP.
func extractPNG(data []byte) ([]byte, error) {
	if bytes.HasPrefix(data, pngMagic) {
		return data, nil
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errors.New("die Datei der Post ist weder PNG noch ZIP")
	}
	var found []byte
	for _, f := range zr.File {
		if !strings.EqualFold(f.Name[max(0, len(f.Name)-4):], ".png") {
			continue
		}
		if found != nil {
			return nil, errors.New("das ZIP der Post enthält mehrere PNG")
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		found, err = io.ReadAll(io.LimitReader(rc, 16<<20))
		rc.Close()
		if err != nil {
			return nil, err
		}
	}
	if !bytes.HasPrefix(found, pngMagic) {
		return nil, errors.New("das ZIP der Post enthält keine PNG")
	}
	return found, nil
}

// Refund beantragt die Erstattung einer Marke.
func (c *Client) Refund(ctx context.Context, shopOrderID, voucherID string) (shopRetoureID string, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	req, _ := json.Marshal(map[string]any{"shoppingCart": map[string]any{
		"shopOrderId": shopOrderID,
		"voucherList": []map[string]string{{"voucherId": voucherID}},
	}})
	st, body, err := c.authed(ctx, http.MethodPost, "/app/retoure", req)
	if err != nil {
		return "", err
	}
	if st != http.StatusOK {
		return "", apiError(st, body)
	}
	var r struct {
		ShopRetoureID string `json:"shopRetoureId"`
	}
	if json.Unmarshal(body, &r) != nil || r.ShopRetoureID == "" {
		return "", errors.New("Deutsche Post: Erstattung ohne shopRetoureId beantwortet")
	}
	return r.ShopRetoureID, nil
}

// RefundState ist der Stand einer Erstattung.
type RefundState struct {
	StillOpen int      // countStillOpen
	Refunded  []string // voucherIds
	Rejected  []string // voucherIds (notRefundedVouchers)
	Cents     int      // retourePrice
}

// RefundStatus fragt GET /app/retoure?shopRetoureId= ab.
func (c *Client) RefundStatus(ctx context.Context, shopRetoureID string) (*RefundState, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	st, body, err := c.authed(ctx, http.MethodGet, "/app/retoure?shopRetoureId="+url.QueryEscape(shopRetoureID), nil)
	if err != nil {
		return nil, err
	}
	if st != http.StatusOK {
		return nil, apiError(st, body)
	}
	type voucher struct {
		VoucherID string `json:"voucherId"`
	}
	var r struct {
		List []struct {
			CountStillOpen      int       `json:"countStillOpen"`
			RetourePrice        int       `json:"retourePrice"`
			RefundedVouchers    []voucher `json:"refundedVouchers"`
			NotRefundedVouchers []voucher `json:"notRefundedVouchers"`
		} `json:"RetrieveRetoureStateResponse"`
	}
	if err := json.Unmarshal(body, &r); err != nil || len(r.List) == 0 {
		return nil, errors.New("Deutsche Post: unerwartete Antwort zum Erstattungsstatus")
	}
	s := &RefundState{StillOpen: r.List[0].CountStillOpen, Cents: r.List[0].RetourePrice}
	for _, v := range r.List[0].RefundedVouchers {
		s.Refunded = append(s.Refunded, v.VoucherID)
	}
	for _, v := range r.List[0].NotRefundedVouchers {
		s.Rejected = append(s.Rejected, v.VoucherID)
	}
	return s, nil
}

// Product ist ein Eintrag der Products API. Maße in mm, Gewicht in g
// (abgeglichen mit deutschepost.de, Prüfliste T7); fehlende Angaben sind 0.
type Product struct {
	Code       int    `json:"code"`
	Name       string `json:"name"`
	Transport  string `json:"transport"` // national | international
	PriceCents int    `json:"price_cents"`
	StartDate  string `json:"start_date"`
	EndDate    string `json:"end_date,omitempty"`
	MaxLength  int    `json:"max_length"`
	MaxWidth   int    `json:"max_width"`
	MaxHeight  int    `json:"max_height"`
	MaxWeight  int    `json:"max_weight"`
}

// Products liefert die Produkte am Stichtag (leer = heute), eine Stunde zwischengespeichert.
func (c *Client) Products(ctx context.Context, date string) ([]Product, error) {
	c.mu.Lock()
	if p, ok := c.products[date]; ok && time.Since(p.at) < time.Hour {
		c.mu.Unlock()
		return p.list, nil
	}
	c.mu.Unlock()

	u := c.cfg.ProductsURL + "?profile=IM-PARTNER&shortVersion=true"
	if date != "" {
		u += "&date=" + url.QueryEscape(date)
	}
	st, body, err := c.do(ctx, http.MethodGet, u, http.Header{"Dhl-Api-Key": {c.cfg.ClientID}}, nil, "")
	if err != nil {
		return nil, err
	}
	if st != http.StatusOK {
		err := apiError(st, body)
		var ae *APIError
		if errors.As(err, &ae) {
			ae.keyOnly = true
		}
		return nil, err
	}
	var r struct {
		List []struct {
			ExtProductID   string   `json:"extProductid"`
			ExtProductName string   `json:"extProductname"`
			Transport      string   `json:"transport"`
			GrossPrice     float64  `json:"grossprice"`
			StartDate      string   `json:"startDate"`
			EndDate        string   `json:"endDate"`
			MaxLength      *float64 `json:"maxLength"`
			MaxWidth       *float64 `json:"maxWidth"`
			MaxHeight      *float64 `json:"maxHeight"`
			MaxWeight      *float64 `json:"maxWeight"`
		} `json:"shortSalesProducts"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("Products API: unerwartete Antwort: %w", err)
	}
	num := func(p *float64) int {
		if p == nil {
			return 0
		}
		return int(*p + 0.5)
	}
	list := make([]Product, 0, len(r.List))
	for _, p := range r.List {
		code, err := strconv.Atoi(p.ExtProductID)
		if err != nil {
			continue
		}
		list = append(list, Product{
			Code: code, Name: p.ExtProductName, Transport: p.Transport,
			PriceCents: int(p.GrossPrice*100 + 0.5), StartDate: p.StartDate, EndDate: p.EndDate,
			MaxLength: num(p.MaxLength), MaxWidth: num(p.MaxWidth), MaxHeight: num(p.MaxHeight), MaxWeight: num(p.MaxWeight),
		})
	}
	c.mu.Lock()
	c.products[date] = cachedProducts{time.Now(), list}
	c.mu.Unlock()
	return list, nil
}

// IsLetterProduct: Briefe und Postkarten (ohne Waren-, Dialog-, Streifband- und Kilosendungen).
// Die Products API liefert im Profil IM-PARTNER auch diese (Prüfliste T5).
func IsLetterProduct(p Product) bool {
	n := strings.ToLower(p.Name)
	for _, x := range []string{"warensendung", "dialogpost", "streifband", "kilotarif", "bücher"} {
		if strings.Contains(n, x) {
			return false
		}
	}
	return true
}
