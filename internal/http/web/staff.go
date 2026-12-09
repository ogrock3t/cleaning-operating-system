package web

import (
	_ "embed"
	"fmt"
	"net/http"
	"os"
)

//go:embed staff.html
var staffPage []byte

type StaffAssets struct {
	Script http.HandlerFunc
	Styles http.HandlerFunc
}

func LoadStaffAssets() (StaffAssets, error) {
	script, err := os.ReadFile("frontend/dist/staff.js")
	if err != nil {
		return StaffAssets{}, fmt.Errorf("load staff JavaScript (run make frontend): %w", err)
	}
	styles, err := os.ReadFile("frontend/dist/staff.css")
	if err != nil {
		return StaffAssets{}, fmt.Errorf("load staff styles (run make frontend): %w", err)
	}
	return StaffAssets{serveAsset(script, "text/javascript; charset=utf-8"), serveAsset(styles, "text/css; charset=utf-8")}, nil
}

func StaffPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; worker-src 'self'; manifest-src 'self'; img-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(staffPage)
}
