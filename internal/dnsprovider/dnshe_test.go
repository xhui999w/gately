package dnsprovider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDNSHEACMERecords(t *testing.T) {
	const owner = "_acme-challenge.sky.example.com"
	records := []dnsheRecord{
		{ID: 41, Name: owner, Type: "TXT", Content: "another-challenge", Status: "active"},
		{ID: 42, Name: "unrelated.sky.example.com", Type: "TXT", Content: "this-challenge"},
		{ID: 43, Name: owner, Type: "CAA", Content: "this-challenge"},
	}
	created, deleted := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "test-key" || r.Header.Get("X-API-Secret") != "test-secret" {
			t.Error("missing credential headers")
		}
		w.Header().Set("Content-Type", "application/json")
		q := r.URL.Query()
		if q.Get("m") != "domain_hub" {
			t.Error("missing module")
		}
		switch q.Get("endpoint") + "/" + q.Get("action") {
		case "subdomains/list":
			if r.Method != http.MethodGet {
				t.Error("expected GET")
			}
			if q.Get("page") == "1" {
				fmt.Fprint(w, `{"success":true,"subdomains":[{"id":17,"full_domain":"example.com"}],"pagination":{"has_more":true}}`)
			} else {
				fmt.Fprint(w, `{"success":true,"subdomains":[{"id":18,"full_domain":"SKY.example.com."}]}`)
			}
		case "dns_records/list":
			if q.Get("subdomain_id") != "18" {
				t.Error("did not select the closest registered domain")
			}
			_ = json.NewEncoder(w).Encode(dnsheResponse{Success: true, Records: records})
		case "dns_records/create":
			created++
			var payload struct {
				SubdomainID int64  `json:"subdomain_id"`
				Name        string `json:"name"`
				Type        string `json:"type"`
				Content     string `json:"content"`
				TTL         int    `json:"ttl"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			if r.Method != http.MethodPost || payload.SubdomainID != 18 || payload.Name != "_acme-challenge" || payload.Type != "TXT" || payload.Content != "this-challenge" || payload.TTL != txtTTL {
				t.Errorf("unexpected challenge record: %+v", payload)
			}
			records = append(records, dnsheRecord{ID: 44, Name: "_acme-challenge", Type: "TXT", Content: `"this-challenge"`, Status: "active"})
			// A failed response can arrive after the DNS record was written.
			w.WriteHeader(http.StatusBadGateway)
			fmt.Fprint(w, `{"success":false,"error":"upstream timeout"}`)
		case "dns_records/delete":
			deleted++
			var payload struct {
				ID int64 `json:"id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			if payload.ID != 44 || r.Method != http.MethodPost {
				t.Errorf("unexpected deletion: %+v", payload)
			} else {
				records = records[:3]
			}
			fmt.Fprint(w, `{"success":true}`)
		default:
			t.Errorf("unexpected DNSHE request: %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p, err := New("dnshe", Credentials{ID: "test-key", Secret: "test-secret"}, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	provider := p.(*dnshe)
	provider.endpoint = srv.URL
	if !SupportsTXT("dnshe") {
		t.Fatal("DNSHE is missing from the ACME providers")
	}
	ctx := context.Background()
	for range 2 {
		if err := provider.AddTXT(ctx, "example.com", "_acme-challenge.sky", "this-challenge"); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := provider.DeleteTXT(ctx, "example.com", "_acme-challenge.sky", "this-challenge"); err != nil {
			t.Fatal(err)
		}
	}
	if created != 1 || deleted != 1 || len(records) != 3 {
		t.Errorf("created=%d deleted=%d remaining=%d", created, deleted, len(records))
	}
}

func TestDNSHEKeepsCredentialsOutOfErrorsAndRedirects(t *testing.T) {
	redirected := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirected = true
		fmt.Fprint(w, `{"success":false}`)
	}))
	defer target.Close()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", target.URL)
		w.WriteHeader(http.StatusTemporaryRedirect)
		fmt.Fprint(w, `{"success":false,"error":"test-key test-secret"}`)
	}))
	defer api.Close()
	p, err := New("dnshe", Credentials{ID: "test-key", Secret: "test-secret"}, api.Client())
	if err != nil {
		t.Fatal(err)
	}
	d := p.(*dnshe)
	d.endpoint = api.URL
	err = d.AddTXT(context.Background(), "example.com", "_acme-challenge", "challenge")
	switch {
	case err == nil:
		t.Error("expected a redirect error")
	case strings.Contains(err.Error(), "test-key") || strings.Contains(err.Error(), "test-secret"):
		t.Error("DNSHE error leaked a credential")
	}
	if redirected {
		t.Error("DNSHE followed a redirect")
	}
}
