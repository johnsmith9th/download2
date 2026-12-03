package main

import (
	"image"

	"download2/internal/zxingscan"
)

// decodeQRsNative 走 zxing-cpp：一次调用就能拿回多个码，所以不需要「解一个抹一个」。
//
// 原生调用的错误只当「这一帧没解出来」：紧接着还有 gozxing 那条路，用户看到的
// 行为不会比今天差，而一次点按也不值得为它升级成一次故障。
func decodeQRsNative(img *image.Gray) []qrHit {
	b := img.Bounds()
	hits, err := zxingscan.Read(img, zxingscan.Options{MaxHits: scanMaxPasses, Denoise: true})
	if err != nil {
		return nil
	}
	var out []qrHit
	for _, h := range hits {
		box, ok := h.Bounds(b.Dx(), b.Dy())
		if !ok {
			continue
		}
		hit := qrHit{text: box.Text, x0: box.X0, y0: box.Y0, x1: box.X1, y1: box.Y1}
		if overlapsAny(out, hit) {
			continue
		}
		out = append(out, hit)
	}
	return out
}

// zxingReady 只进日志：同一句判决，得能看出是哪一个引擎给的。
func zxingReady() bool { return zxingscan.Available() }
