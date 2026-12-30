package httpapi

// 波 P137：素材编进二进制后没有磁盘目录可造——测试用 fstest.MapFS 顶掉包级
// proCardFS，断言口径不变：三张城市图 + 编号展示图可取，profiles.json /
// 非 webp / 坏图一律 404。

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/gin-gonic/gin"
)

func TestProCardImage(t *testing.T) {
	const image = "RIFF\x08\x00\x00\x00WEBPVP8 "
	old := proCardFS
	proCardFS = fstest.MapFS{
		"paris.webp":          &fstest.MapFile{Data: []byte(image)},
		"portraits/12.webp":   &fstest.MapFile{Data: []byte(image)},
		"portraits/8.webp":    &fstest.MapFile{Data: []byte("bad image")},
		"profiles.json":       &fstest.MapFile{Data: []byte("private")},
		"other.webp":          &fstest.MapFile{Data: []byte(image)},
	}
	t.Cleanup(func() { proCardFS = old })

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