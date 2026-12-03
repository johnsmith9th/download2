package main

import (
	"image"

	"download2/internal/zxingscan"
)

// decodeQRs 把一帧里解得动的二维码都交出来，最多 scanMaxHits 个。
//
// 一次原生调用就够：zxing-cpp 自己会在一趟里返回多个码，不必「解一个抹一个」，
// 所以也不必动传进来的那张图（抓屏原图后面还有用）。
//
// 传回的 error 只有一种来路：这个二进制没链上原生库（zxingscan.ErrNoNative）。
// 纯 Go 的老引擎已经删了 —— 照片级糊码它一个都捞不到，留着只会让没开 -Zxing 的
// 自建版本看起来「扫描正常、只是没码」。
func decodeQRs(img *image.Gray) ([]qrHit, error) {
	b := img.Bounds()
	hits, err := zxingscan.Read(img, zxingscan.Options{MaxHits: scanMaxHits, Denoise: true})
	if err != nil {
		return nil, err
	}
	var out []qrHit
	for _, h := range hits {
		box, ok := h.Bounds(b.Dx(), b.Dy())
		if !ok {
			continue
		}
		hit := qrHit{text: box.Text, x0: box.X0, y0: box.Y0, x1: box.X1, y1: box.Y1}
		if overlapsAny(out, hit) {
			continue // 同一颗码被报了两遍：框压在一起就是它
		}
		out = append(out, hit)
	}
	return out, nil
}

// zxingReady 只进日志：同一句判决，得能看出是哪一个引擎给的。
func zxingReady() bool { return zxingscan.Available() }
