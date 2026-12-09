package admin

import (
	"bytes"
	"html/template"
	"strings"
	"testing"
)

func TestPrintableSignEscapesRoomAndPreservesQR(t *testing.T) {
	var output bytes.Buffer
	data := struct {
		Building, Floor, Room, URL string
		Image                      template.URL
	}{`Корпус <script>alert(1)</script>`, "1", `Туалет <img src=x onerror=alert(1)>`, "https://cleanops.example/q/example", template.URL("data:image/png;base64,test")}
	if err := signPage.Execute(&output, data); err != nil {
		t.Fatal(err)
	}
	html := output.String()
	for _, want := range []string{"Нужна уборка?", "Сканируй QR и нажми", "«Отправить»", "data:image/png;base64,test", "&lt;script&gt;", "&lt;img"} {
		if !strings.Contains(html, want) {
			t.Fatalf("missing sign element %q", want)
		}
	}
	if strings.Contains(html, "<script>") || strings.Contains(html, "<img src=x") {
		t.Fatal("room content was rendered as markup")
	}
}
