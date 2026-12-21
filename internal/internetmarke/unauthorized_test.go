package internetmarke

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Die Produktliste braucht nur den API Key; ihr 401 darf nicht auf die
// Freigabe in der Portokasse verweisen.
func TestUnauthorizedMessages(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	c, err := New(Config{BaseURL: srv.URL, ProductsURL: srv.URL + "/products", ClientID: "k", ClientSecret: "s", Username: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Products(context.Background(), "")
	if err == nil || !strings.Contains(err.Error(), "API Key abgelehnt") || strings.Contains(err.Error(), "Geschäftsanwendungen") {
		t.Errorf("Produkte: %v", err)
	}
	_, err = c.Balance(context.Background())
	if err == nil || !strings.Contains(err.Error(), "Geschäftsanwendungen") {
		t.Errorf("Guthaben: %v", err)
	}
}
