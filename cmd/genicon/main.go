// Command genicon 从 SVG 源生成构建用的 PNG 图标。
//
// 图标源是 SVG（可版本控制、可手改），产物是 PNG：NSGo 的构建只吃 PNG。
// 改了 SVG 后运行 `go generate .` 重新生成。
package main

import (
	"errors"
	"image/png"
	"log"
	"os"

	"github.com/nsgo-dev/nsgo/image/svg"
)

// target 是一个 SVG 源到 PNG 产物的映射。
var targets = []struct {
	src  string
	dst  string
	size int
}{
	{"assets/logo.svg", "assets/Icon.png", 1024},
	{"assets/logo-foreground.svg", "assets/IconForeground.png", 432},
	{"assets/logo-monochrome.svg", "assets/IconMonochrome.png", 432},
}

func main() {
	for _, t := range targets {
		src, err := os.ReadFile(t.src)
		if err != nil {
			log.Fatal(err)
		}
		img, err := svg.Rasterize(src, t.size, t.size)
		if err != nil {
			log.Fatalf("%s: %v", t.src, err)
		}
		f, err := os.Create(t.dst)
		if err != nil {
			log.Fatal(err)
		}
		if err := errors.Join(png.Encode(f, img), f.Close()); err != nil {
			log.Fatalf("%s: %v", t.dst, err)
		}
	}
}
