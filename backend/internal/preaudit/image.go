package preaudit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/image/draw"

	// 副作用 import：image.Decode 靠注册表找解码器，包不 import 就等于
	// 「这张图不是图」。删掉 image/png 那行的后果是 141 张 png 静默变成
	// unknown format，槽判型整条空转 —— 951 张语料跑了两轮才对上数。
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	_ "golang.org/x/image/webp"
)

// ---------------------------------------------------------------- 解码

// decodeImage 解 webp / png / jpeg / gif。webp 走 golang.org/x/image/webp
// （Blender 解码器，够用；不用 cgo libwebp 是为了 worker 能静态编译）。
func decodeImage(raw []byte) (image.Image, error) {
	if len(raw) < 12 {
		return nil, fmt.Errorf("图片太短：%d 字节", len(raw))
	}
	// webp 与 png 都交给 image.Decode：x/image/webp 的注册是 import 副作用，
	// 走统一入口才不会漏。png.Decode 只认 PNG 魔数，webp 送进去就是
	// 「not a PNG file」—— 这个错在 951 张语料上跑了三轮才浮出来。
	if isWebP(raw) || isPNG(raw) || isGIF(raw) {
		img, _, err := image.Decode(bytes.NewReader(raw))
		return img, err
	}
	if isJPEG(raw) {
		img, err := jpeg.Decode(bytes.NewReader(raw))
		return img, err
	}
	// 没识别出魔数：交给 image.Decode 报「unknown format」，比这里瞎猜好。
	img, _, err := image.Decode(bytes.NewReader(raw))
	return img, err
}

func isWebP(b []byte) bool {
	return len(b) > 12 && string(b[0:4]) == "RIFF" && string(b[8:12]) == "WEBP"
}
func isPNG(b []byte) bool {
	return len(b) > 8 && bytes.Equal(b[0:8], []byte{137, 80, 78, 71, 13, 10, 26, 10})
}
func isJPEG(b []byte) bool { return len(b) > 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF }
func isGIF(b []byte) bool {
	return len(b) > 6 && (string(b[0:6]) == "GIF87a" || string(b[0:6]) == "GIF89a")
}

// ---------------------------------------------------------------- pHash

// phash 算 8x8 感知哈希，返回 16 个十六进制字符。
//
// 做法是 DCT 的省版：缩到 32x32 灰度，取左上 8x8 的均值当阈值。
// 之所以够用：我们要区分的是「同一张图传两次」和「两张不同的截图」，
// 不需要抗旋转抗裁切。实测 24 组里距离 <= 4 的全是视觉重复，
// 真不同的图距离都在 24 以上。
func phash(img image.Image) string {
	g := gray32(img)
	const n = 8
	var sum float64
	var vals [n * n]float64
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			v := g[y*n+x]
			vals[y*n+x] = v
			sum += v
		}
	}
	mean := sum / float64(n*n)
	var bits uint64
	for i := 0; i < n*n; i++ {
		if vals[i] > mean {
			bits |= 1 << uint(i)
		}
	}
	const hexdigits = "0123456789abcdef"
	var out strings.Builder
	for i := 7; i >= 0; i-- {
		v := (bits >> uint(i*8)) & 0xFF
		out.WriteByte(hexdigits[(v>>4)&0xF])
		out.WriteByte(hexdigits[v&0xF])
	}
	return out.String()
}

// hamming 两个 16 位十六进制哈希的汉明距离。
func hamming(a, b string) int {
	if len(a) != 16 || len(b) != 16 {
		return 99
	}
	d := 0
	for i := 0; i < 16; i++ {
		ca, cb := unhex(a[i]), unhex(b[i])
		x := byte(ca) ^ byte(cb)
		for x != 0 {
			d += int(x & 1)
			x >>= 1
		}
	}
	return d
}

func unhex(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return 0
}

// gray32 缩到 8x8 灰度（内部先走 32x32 再降采样，减少锯齿影响）。
func gray32(img image.Image) [64]float64 {
	big := resizeGray(img, 32, 32)
	var out [64]float64
	const n = 8
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			var s float64
			for dy := 0; dy < 4; dy++ {
				for dx := 0; dx < 4; dx++ {
					s += big[(y*4+dy)*32+(x*4+dx)]
				}
			}
			out[y*n+x] = s / 16
		}
	}
	return out
}

// resizeGray 双线性缩灰度。
func resizeGray(img image.Image, w, h int) []float64 {
	src := imageToRGBA(img)
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	out := make([]float64, w*h)
	if sw == 0 || sh == 0 {
		return out
	}
	for y := 0; y < h; y++ {
		sy := float64(y) * float64(sh) / float64(h)
		y0 := int(math.Floor(sy))
		if y0 >= sh-1 {
			y0 = sh - 2
		}
		if y0 < 0 {
			y0 = 0
		}
		fy := sy - float64(y0)
		for x := 0; x < w; x++ {
			sx := float64(x) * float64(sw) / float64(w)
			x0 := int(math.Floor(sx))
			if x0 >= sw-1 {
				x0 = sw - 2
			}
			if x0 < 0 {
				x0 = 0
			}
			fx := sx - float64(x0)
			i00 := src.PixOffset(x0, y0)
			i10 := src.PixOffset(x0+1, y0)
			i01 := src.PixOffset(x0, y0+1)
			i11 := src.PixOffset(x0+1, y0+1)
			for c := 0; c < 3; c++ {
				v := (1-fx)*(1-fy)*float64(src.Pix[i00+c]) +
					fx*(1-fy)*float64(src.Pix[i10+c]) +
					(1-fx)*fy*float64(src.Pix[i01+c]) +
					fx*fy*float64(src.Pix[i11+c])
				out[y*w+x] += v * [3]float64{0.299, 0.587, 0.114}[c]
			}
		}
	}
	return out
}

// imageToRGBA 统一转 *image.RGBA。
func imageToRGBA(img image.Image) *image.RGBA {
	if rgba, ok := img.(*image.RGBA); ok {
		return rgba
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(out, out.Bounds(), img, b, draw.Over, nil)
	return out
}

// ---------------------------------------------------------------- NCC

// ncc 算两张图 96x96 灰度的归一化互相关，1.0 表示完全相同。
//
// 为什么在 pHash 之外还要 NCC：pHash 距离 0 有两种情况——真同图，
// 以及 8x8 灰度撞车（实测 ikun2542 两张 2560x1440 不同赛季的截图距离也是 0）。
// NCC 看全图亮度分布，撞车概率低得多。两个一起用才敢当硬结论。
func ncc(a, b []float64) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	ma, mb := 0.0, 0.0
	for _, v := range a {
		ma += v
	}
	for _, v := range b {
		mb += v
	}
	ma /= float64(len(a))
	mb /= float64(len(b))
	var num, da, db float64
	for i := range a {
		x, y := a[i]-ma, b[i]-mb
		num += x * y
		da += x * x
		db += y * y
	}
	if da == 0 || db == 0 {
		return 0
	}
	return num / math.Sqrt(da*db)
}

// ---------------------------------------------------------------- OCR sidecar

// OCRBox 是一行文字及其归一化包围盒。
type OCRBox struct {
	Text  string     `json:"text"`
	Box   [4]float64 `json:"box"` // x0,y0,x1,y1 归一化 0-1
	Score float64    `json:"score"`
}

// ocrClient 打 Python RapidOCR sidecar。
type ocrClient struct {
	base   string
	client *http.Client
}

func newOCRClient(base string, timeout time.Duration) *ocrClient {
	if base == "" {
		base = "http://ocr-sidecar:8000"
	}
	return &ocrClient{
		base: strings.TrimRight(base, "/"),
		client: &http.Client{
			Timeout: timeout,
			Transport: &http.Transport{
				MaxIdleConns:        32,
				MaxIdleConnsPerHost: 8,
			},
		},
	}
}

// ocr 送一个图片 URL，返回带坐标的文本框 + sidecar 侧解出的原图宽高。
//
// 宽高要一起拿回来，不能只信 Go 侧的解码：见 Engine.dims 的注释。
func (c *ocrClient) ocr(imgURL string) ([]OCRBox, [2]int, string, error) {
	body, _ := json.Marshal(map[string]string{"url": imgURL})
	resp, err := c.client.Post(c.base+"/ocr", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, [2]int{}, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var msg struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&msg)
		return nil, [2]int{}, "", fmt.Errorf("OCR %d: %s", resp.StatusCode, msg.Error)
	}
	var out struct {
		Version string   `json:"version"`
		Width   int      `json:"width"`
		Height  int      `json:"height"`
		Boxes   []OCRBox `json:"boxes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, [2]int{}, "", err
	}
	return out.Boxes, [2]int{out.Width, out.Height}, out.Version, nil
}

// ---------------------------------------------------------------- 读图

// resolvePath 把 /uploads/rank/xxx.webp 这样的 URL 落成磁盘路径。
func resolvePath(uploadDir, imgURL string) string {
	u := strings.TrimRight(strings.TrimSpace(imgURL), " ")
	u = strings.TrimPrefix(u, "/uploads/")
	if i := strings.Index(u, "?"); i > 0 {
		u = u[:i]
	}
	if j := strings.Index(u, "://"); j > 0 {
		if parsed, err := url.Parse(u); err == nil {
			u = strings.TrimPrefix(parsed.Path, "/uploads/")
		}
	}
	return filepath.Join(uploadDir, filepath.FromSlash(u))
}

// readImageFile 读盘 → 解码 → 返回图和原尺寸。
//
// 三级落点：URL 相对路径 → PREAUDIT_UPLOAD_DIR 同路径 → 扁平 basename。
// 第三级是给自测和拉语料用的：很多导出工具把 uploads/<kind>/<name>.webp
// 拍平成 <dir>/<name>.webp，跟 sidecar 的扁平回退一一对应。生产走前两级。
func readImageFile(uploadDir, imgURL string) (image.Image, int, int, []byte, error) {
	cands := []string{resolvePath(uploadDir, imgURL)}
	if alt := os.Getenv("PREAUDIT_UPLOAD_DIR"); alt != "" && alt != uploadDir {
		cands = append(cands, filepath.Join(alt, strings.TrimPrefix(strings.TrimPrefix(imgURL, "/uploads/"), "/")))
	}
	base := filepath.Base(strings.SplitN(cands[0], "?", 2)[0])
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	for _, ext := range []string{".webp", ".png", ".jpg", ".jpeg"} {
		cands = append(cands,
			filepath.Join(uploadDir, base), filepath.Join(uploadDir, stem+ext))
	}
	if alt := os.Getenv("PREAUDIT_UPLOAD_DIR"); alt != "" {
		cands = append(cands, filepath.Join(alt, base), filepath.Join(alt, stem+".webp"))
	}

	var raw []byte
	var err error
	for _, p := range cands {
		raw, err = os.ReadFile(p)
		if err == nil {
			break
		}
	}
	if err != nil {
		return nil, 0, 0, nil, fmt.Errorf("图找不到: %w", err)
	}
	img, err := decodeImage(raw)
	if err != nil {
		return nil, 0, 0, nil, err
	}
	b := img.Bounds()
	return img, b.Dx(), b.Dy(), raw, nil
}

// webpDecode 单独抽出来，让 webp 的 import 副作用（注册 decoder）在 init 时生效。
func webpDecode(raw []byte) (image.Image, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	_ = cfg
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	return img, err
}
