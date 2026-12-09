package web

import (
	_ "embed"
	"net/http"
)

//go:embed push-sw.js
var pushWorker []byte

//go:embed push.webmanifest
var pushManifest []byte

//go:embed push-icon-192.png
var pushIcon192 []byte

//go:embed push-icon-512.png
var pushIcon512 []byte

func PushWorker(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Service-Worker-Allowed", "/")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(pushWorker)
}
func PushManifest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(pushManifest)
}
func PushIcon192(w http.ResponseWriter, r *http.Request) { serveAsset(pushIcon192, "image/png")(w, r) }
func PushIcon512(w http.ResponseWriter, r *http.Request) { serveAsset(pushIcon512, "image/png")(w, r) }
