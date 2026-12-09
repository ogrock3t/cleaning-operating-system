package web

import (
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"os"
)

//go:embed qr.html qr.css
var assets embed.FS

var qrPage = template.Must(template.New("qr.html").Funcs(template.FuncMap{
	"json": func(value any) (string, error) {
		data, err := json.Marshal(value)
		return string(data), err
	},
}).ParseFS(assets, "qr.html"))

func RenderQR(w io.Writer, data any) error {
	return qrPage.Execute(w, data)
}

func QRStyles() http.HandlerFunc {
	data, err := assets.ReadFile("qr.css")
	if err != nil {
		panic(err)
	}
	return serveAsset(data, "text/css; charset=utf-8")
}

func LoadQRScript() (http.HandlerFunc, error) {
	data, err := os.ReadFile("frontend/dist/qr.js")
	if err != nil {
		return nil, fmt.Errorf("load React QR bundle (run make frontend): %w", err)
	}
	return serveAsset(data, "text/javascript; charset=utf-8"), nil
}

func serveAsset(data []byte, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(data)
	}
}
