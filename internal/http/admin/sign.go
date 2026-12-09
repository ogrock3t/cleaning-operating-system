package admin

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"html/template"
	"net/http"

	"github.com/ogrock3t/cleaning-operating-system/internal/http/session"
	qrcode "github.com/skip2/go-qrcode"
)

//go:embed sign.html
var signTemplate string
var signPage = template.Must(template.New("qr-sign").Parse(signTemplate))

func (m *Management) Sign(w http.ResponseWriter, r *http.Request) {
	id, err := entityID(r)
	if err != nil {
		respondAdmin(w, r, nil, err)
		return
	}
	room, err := m.service.Sign(r.Context(), session.Current(r).User, id)
	if err != nil {
		respondAdmin(w, r, nil, err)
		return
	}
	png, err := qrcode.Encode(room.QRURL, qrcode.Medium, 768)
	if err != nil {
		respondAdmin(w, r, nil, err)
		return
	}
	var output bytes.Buffer
	data := struct {
		Building, Floor, Room, URL string
		Image                      template.URL
	}{room.Address.BuildingName, room.Address.Floor, room.Address.Room, room.QRURL, template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(png))}
	if err = signPage.Execute(&output, data); err != nil {
		respondAdmin(w, r, nil, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src data:; base-uri 'none'; frame-ancestors 'none'")
	w.Write(output.Bytes())
}
