package web

import (
	_ "embed"
	"net/http"
)

//go:embed qr-sign.css
var qrSignStyles []byte

func QRSignStyles(w http.ResponseWriter, r *http.Request) {
	serveAsset(qrSignStyles, "text/css; charset=utf-8")(w, r)
}
