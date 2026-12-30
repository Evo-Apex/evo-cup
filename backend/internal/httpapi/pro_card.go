package httpapi

// 波 P137（组织 PR #10 合并）：选手资料的职业小卡图。公开面只包含三张城市图
// 和按编号取的展示图——不把整份职业库挂成静态目录。素材随仓库编进二进制
// （service.ProCardFS），不挂宿主目录；测试用 fstest.MapFS 顶掉。

import (
	"io"
	"io/fs"
	"net/http"
	"regexp"

	"github.com/gin-gonic/gin"
	"github.com/YtMour/ApexNexus/backend/internal/service"
)

var portraitName = regexp.MustCompile(`^[1-9][0-9]{0,8}\.webp$`)

// proCardFS 是包级可替换的素材根——pro_card_test 用 MapFS 顶掉它。
var proCardFS fs.FS = service.ProCardFS()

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
	if proCardFS == nil {
		c.Status(http.StatusNotFound)
		return
	}
	file, err := proCardFS.Open(name)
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
	http.ServeContent(c.Writer, c.Request, name, info.ModTime(), file.(io.ReadSeeker))
}