package httpapi

import (
	"io"
	"net/http"
	"os"
	"regexp"

	"github.com/gin-gonic/gin"
)

var portraitName = regexp.MustCompile(`^[1-9][0-9]{0,8}\.webp$`)

// 不把整份职业库挂成静态目录。公开面只包含三张城市图和按编号取的展示图。
func proCardImage(c *gin.Context) {
	name := c.Param("image")
	switch name {
	case "sapporo.webp", "paris.webp", "vegas.webp":
	default:
		if !portraitName.MatchString(name) {
			c.Status(http.StatusNotFound)
			return
		}
		name = "portraits/" + name
	}
	file, err := os.OpenInRoot("pro-match", name)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		c.Status(http.StatusNotFound)
		return
	}
	var header [16]byte
	if _, err := io.ReadFull(file, header[:]); err != nil || http.DetectContentType(header[:]) != "image/webp" {
		c.Status(http.StatusNotFound)
		return
	}
	c.Header("Content-Type", "image/webp")
	c.Header("Cache-Control", "public, max-age=300")
	http.ServeContent(c.Writer, c.Request, name, info.ModTime(), file)
}
