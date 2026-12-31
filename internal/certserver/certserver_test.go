package certserver_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dmyle/openpair/internal/certserver"
)

func TestHandlerServesInstallPage(t *testing.T) {
	handler := certserver.Handler("http://192.0.2.10:8444/", []byte("CA-BYTES"), "AA:BB:CC")

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%q", rec.Code, http.StatusOK, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("Content-Type = %q, want text/html", ct)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"http://192.0.2.10:8444/",
		"AA:BB:CC",
		"openpair",
		"caddy-local-ca.crt",
		"Android install steps",
		"iPhone install steps",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("page missing %q; body:\n%s", want, body)
		}
	}
}

func TestHandlerServesCAFile(t *testing.T) {
	handler := certserver.Handler("http://example/", []byte("CA-BYTES"), "AA:BB:CC")

	req := httptest.NewRequest(http.MethodGet, "/caddy-local-ca.crt", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Body.String(); got != "CA-BYTES" {
		t.Fatalf("CA body = %q, want %q", got, "CA-BYTES")
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/x-x509-ca-cert" {
		t.Fatalf("CA Content-Type = %q", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "caddy-local-ca.crt") {
		t.Fatalf("CA Content-Disposition = %q", cd)
	}
}

func TestHandlerServesQR(t *testing.T) {
	handler := certserver.Handler("http://example/", []byte("CA-BYTES"), "AA:BB:CC")

	req := httptest.NewRequest(http.MethodGet, "/qr.png", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("QR Content-Type = %q", ct)
	}
	if !strings.HasPrefix(rec.Body.String(), "\x89PNG") {
		t.Fatal("QR response is not a PNG image")
	}
}

func TestHandlerRejectsUnknownPath(t *testing.T) {
	handler := certserver.Handler("http://example/", []byte("CA-BYTES"), "AA:BB:CC")

	req := httptest.NewRequest(http.MethodGet, "/not-a-path", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestPageIncludesURLAndFingerprint(t *testing.T) {
	page := certserver.Page("http://192.0.2.10:8444/", "AA:BB:CC")
	for _, want := range []string{"http://192.0.2.10:8444/", "AA:BB:CC", "caddy-local-ca.crt", "openpair"} {
		if !strings.Contains(page, want) {
			t.Fatalf("Page missing %q", want)
		}
	}
}
