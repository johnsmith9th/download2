// Package zxingscan 是 zxing-cpp 的 cgo 门面：编到库就用它，编不到就说「不可用」。
//
// 为什么要单独一个包：cgo 要头文件和静态库，主包直接依赖的话，没装 MinGW/CMake 的人
// 连 go build 都跑不起来。拆出来以后，标签关着拿到的是 read_stub.go 的 ErrNoNative。
package zxingscan

import (
	"errors"
	"image"
)

// ErrNoNative 表示这个二进制里没有 zxing-cpp（构建时没开 zxingcpp 标签，或 CGO_ENABLED=0）。
var ErrNoNative = errors.New("zxingscan: 原生库未链接，需要 -tags zxingcpp 构建")

// Hit 是一个解出来的码：内容 + 四角的外接框（像素，含头去尾）。
type Hit struct {
	Text string
	X0   int
	Y0   int
	X1   int
	Y1   int
}

// Options 是解一帧时要的几个开关。零值即用。
type Options struct {
	MaxHits int  // 最多要几个码
	Denoise bool // 先做一次形态学闭运算（照片糊了才需要，代价是时间）
}

// Bounds 把外接框夹进图里，返回 false 表示这个框不可用。
func (h Hit) Bounds(w, hh int) (Hit, bool) {
	x0, y0 := clampHit(h.X0, 0, w-1), clampHit(h.Y0, 0, hh-1)
	x1, y1 := clampHit(h.X1, x0+1, w), clampHit(h.Y1, y0+1, hh)
	return Hit{Text: h.Text, X0: x0, Y0: y0, X1: x1, Y1: y1}, h.Text != ""
}

func clampHit(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Gray 取出灰度图的有效像素区（跳过 Bounds.Min 之前的空白）。
func Gray(img *image.Gray) []byte {
	b := img.Bounds()
	return img.Pix[img.PixOffset(b.Min.X, b.Min.Y):]
}
