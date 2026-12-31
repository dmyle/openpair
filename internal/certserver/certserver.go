// Package certserver serves the Caddy local-CA install page.
package certserver

import (
	_ "embed"
	"html/template"
	"net/http"
	"strings"

	qrcode "github.com/skip2/go-qrcode"
)

//go:embed cert.html
var certPageTemplate string

func qrcodeEncode(text string) ([]byte, error) {
	return qrcode.Encode(text, qrcode.Medium, 256)
}

// Handler returns the local CA download page.
func Handler(pageURL string, certData []byte, fingerprint string) http.Handler {
	qrPNG, qrErr := qrcodeEncode(pageURL)
	page := Page(pageURL, fingerprint)
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(page))
	})
	mux.HandleFunc("/caddy-local-ca.crt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-x509-ca-cert")
		w.Header().Set("Content-Disposition", "attachment; filename=\"caddy-local-ca.crt\"")
		_, _ = w.Write(certData)
	})
	mux.HandleFunc("/qr.png", func(w http.ResponseWriter, r *http.Request) {
		if qrErr != nil {
			http.Error(w, "qr unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(qrPNG)
	})
	return mux
}

// Page renders the install page HTML.
func Page(pageURL, fingerprint string) string {
	data := struct {
		URL         string
		Fingerprint string
	}{URL: pageURL, Fingerprint: fingerprint}
	t, err := template.New("cert").Parse(certPageTemplate)
	if err != nil {
		return "<html><body><h1>openpair</h1><p><a href=\"/caddy-local-ca.crt\">Download CA certificate</a></p><p>" +
			template.HTMLEscapeString(fingerprint) + "</p></body></html>"
	}
	var b strings.Builder
	if err := t.Execute(&b, data); err != nil {
		return "<html><body><h1>openpair</h1><p><a href=\"/caddy-local-ca.crt\">Download CA certificate</a></p></body></html>"
	}
	return b.String()
}
