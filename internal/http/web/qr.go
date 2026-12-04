package web

import (
	"embed"
	"html/template"
	"io"
	"net/http"
)

//go:embed qr.html qr.css qr.js
var assets embed.FS

var qrPage = template.Must(template.ParseFS(assets, "qr.html"))

func RenderQR(w io.Writer, data any) error {
	return qrPage.Execute(w, data)
}

func QRAsset(name, contentType string) http.HandlerFunc {
	data, err := assets.ReadFile(name)
	if err != nil {
		panic(err)
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(data)
	}
}
