package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestValidateURL(t *testing.T) {
	for _, tc := range []struct {
		value string
		valid bool
	}{{"https://example.com", true}, {"http://localhost:8080/health", true}, {"ftp://example.com", false}, {"example.com", false}} {
		if err := validateURL(tc.value); (err == nil) != tc.valid {
			t.Fatalf("validateURL(%q) error = %v", tc.value, err)
		}
	}
}

func TestCreateListDeleteMonitor(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "data.json"))
	app := &App{store: store, client: &http.Client{Timeout: time.Second}}
	server := httptest.NewServer(app.routes())
	defer server.Close()
	resp, err := http.Post(server.URL+"/api/monitors", "application/json", strings.NewReader(`{"name":"Example","url":"https://example.com","intervalSeconds":60}`))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("create status = %v, error = %v", resp.StatusCode, err)
	}
	resp.Body.Close()
	resp, err = http.Get(server.URL + "/api/monitors")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("list status = %v, error = %v", resp.StatusCode, err)
	}
	resp.Body.Close()
	req, _ := http.NewRequest(http.MethodDelete, server.URL+"/api/monitors/1", nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete status = %v, error = %v", resp.StatusCode, err)
	}
	resp.Body.Close()
}
