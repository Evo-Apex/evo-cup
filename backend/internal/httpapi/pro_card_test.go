package httpapi

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestProCardImage(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll("pro-match/portraits", 0755); err != nil {
		t.Fatal(err)
	}
	const image = "RIFF\x08\x00\x00\x00WEBPVP8 "
	for name, content := range map[string]string{
		"paris.webp": image, "portraits/12.webp": image, "portraits/8.webp": "bad image",
		"profiles.json": "private", "other.webp": image,
	} {
		if err := os.WriteFile("pro-match/"+name, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	router := gin.New()
	router.GET("/pro-cards/:image", proCardImage)
	for _, name := range []string{"paris.webp", "12.webp", "8.webp", "profiles.json", "other.webp", "13.webp", "portraits/12.webp", "0012.webp"} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/pro-cards/"+name, nil))
		if name == "12.webp" || name == "paris.webp" {
			if rec.Code != 200 || rec.Body.String() != image || rec.Header().Get("Content-Type") != "image/webp" {
				t.Errorf("%s: %d %q", name, rec.Code, rec.Body.String())
			}
		} else if rec.Code != 404 {
			t.Errorf("%s: want 404, got %d", name, rec.Code)
		}
	}
}
