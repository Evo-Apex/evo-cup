package main

import (
	"bytes"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"

	_ "golang.org/x/image/webp"
	_ "image/jpeg"
	_ "image/png"
)

var _ = 0

func main() {
	dir := os.Args[1]
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	bad := map[string]int{}
	ex := map[string]string{}
	n := 0
	for _, p := range files {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		n++
		_, fn, derr := image.Decode(bytes.NewReader(raw))
		if derr != nil {
			fcc := ""
			if len(raw) > 16 {
				fcc = string(raw[12:16])
			}
			key := fn + "/" + fcc + "/" + derr.Error()
			bad[key]++
			ex[key] = filepath.Base(p)
		}
	}
	fmt.Printf("扫了 %d 张，解不出来 %d 张\n", n, len(bad))
	for k, v := range bad {
		fmt.Printf("  %-46s x%-4d 例: %s\n", k, v, ex[k])
	}
	_ = strings.TrimSpace
}
