package main

import (
	"image"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"testing"
	"time"

	"download2/internal/zxingscan"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
)

// 这一族测的是「照片级糊码」：屏幕上的发票码是斜着拍下来的，带透视、糊、噪点。
// gozxing 的 1:1:3:1:1 复核在这种图上一个都捞不到，zxing-cpp 一次就解出来。
// 图是当场合成的，所以测试里没有真发票，也没有会泄密的像素。
const (
	zxTestText  = "https://scan-selftest.example/h5/?p=0123456789ABCDEF&v=01&type=jyewm&s=DEADBEEF"
	zxTestW     = 260
	zxTestH     = 300
	zxQuietZone = 4
	zxProbeEnv  = "DOWNLOAD2_SCAN_PROBE_IMAGE"
)

type zxPt struct{ x, y float64 }

// hardQR：6 像素一格排好码 → 透视铺到纸上 → 糊 → 压对比 → 加噪。
func hardQR(t *testing.T) (*image.Gray, string) {
	t.Helper()
	clean, modules := qrGray(t, zxTestText, 6)
	if modules < 29 {
		t.Fatalf("合成码只有 %d 模块，太小了", modules)
	}
	dst := image.NewGray(image.Rect(0, 0, zxTestW, zxTestH))
	for y := range dst.Pix {
		dst.Pix[y] = 236
	}
	warpToQuad(t, clean, dst, [4]zxPt{{46, 34}, {206, 26}, {224, 262}, {30, 274}})
	blurGray(dst)
	pressContrast(dst, 0.58, 132)
	addNoise(dst, 26)
	return dst, zxTestText
}

// TestGozxingMissesPhotographedCode 是这个 PR 的理由：老引擎在这颗码上就是零收获。
func TestGozxingMissesPhotographedCode(t *testing.T) {
	img, _ := hardQR(t)
	if got := decodeQRsGozxing(img); len(got) != 0 {
		t.Fatalf("gozxing 捞到 %d 个：合成图不够像照片，测不出差别", len(got))
	}
}

// TestZxingReadsPhotographedCode 证明 cgo 这条路真的把那颗码读出来了。
func TestZxingReadsPhotographedCode(t *testing.T) {
	if !zxingscan.Available() {
		t.Skip("没开 zxingcpp 标签，原生库没链进来")
	}
	img, want := hardQR(t)
	started := time.Now()
	hits, err := zxingscan.Read(img, zxingscan.Options{MaxHits: scanMaxPasses, Denoise: true})
	if err != nil {
		t.Fatalf("原生解码失败: %v", err)
	}
	if len(hits) != 1 || hits[0].Text != want {
		t.Fatalf("捞出 %d 个 %q，要 1 个 %q", len(hits), hitTexts(hits), want)
	}
	t.Logf("zxing-cpp 解 %dx%d 用了 %dms", zxTestW, zxTestH, time.Since(started).Milliseconds())
}

// TestDecodeQRsUsesZxingFirst 测的是接线：同一张图，整条管线现在该报 1 个。
func TestDecodeQRsUsesZxingFirst(t *testing.T) {
	if !zxingscan.Available() {
		t.Skip("没开 zxingcpp 标签，原生库没链进来")
	}
	img, want := hardQR(t)
	hits := decodeQRs(img)
	if len(hits) != 1 || hits[0].text != want {
		t.Fatalf("decodeQRs 给出 %d 个 %q，要 1 个", len(hits), hitTextsQR(hits))
	}
}

// TestZxingReadsLocalProbeFrame 只在本机跑：屏幕上那一帧是带 token 的发票链接，不进仓库。
func TestZxingReadsLocalProbeFrame(t *testing.T) {
	if !zxingscan.Available() {
		t.Skip("没开 zxingcpp 标签，原生库没链进来")
	}
	src := os.Getenv(zxProbeEnv)
	if src == "" {
		t.Skip("设 " + zxProbeEnv + " 指向一张抓屏图再跑")
	}
	img := loadGray(t, src)
	started := time.Now()
	hits, err := zxingscan.Read(img, zxingscan.Options{MaxHits: scanMaxPasses, Denoise: true})
	if err != nil {
		t.Fatalf("原生解码失败: %v", err)
	}
	if len(hits) == 0 {
		t.Fatal("真机那一帧一个码都没捞到")
	}
	t.Logf("zxing-cpp 解 %dx%d 用了 %dms", img.Bounds().Dx(), img.Bounds().Dy(), time.Since(started).Milliseconds())
}

func hitTexts(hits []zxingscan.Hit) []string {
	out := make([]string, 0, len(hits))
	for _, h := range hits {
		out = append(out, h.Text)
	}
	return out
}

func hitTextsQR(hits []qrHit) []string {
	out := make([]string, 0, len(hits))
	for _, h := range hits {
		out = append(out, h.text)
	}
	return out
}

// qrGray 用 gozxing 自带的编码器排一颗码，返回图和模块数。
func qrGray(t *testing.T, text string, side int) (*image.Gray, int) {
	t.Helper()
	mx, err := qrcode.NewQRCodeWriter().Encode(text, gozxing.BarcodeFormat_QR_CODE, 0, 0, nil)
	if err != nil {
		t.Fatalf("排码失败: %v", err)
	}
	mw, mh := mx.GetWidth(), mx.GetHeight()
	img := image.NewGray(image.Rect(0, 0, (mw+2*zxQuietZone)*side, (mh+2*zxQuietZone)*side))
	for y := range img.Pix {
		img.Pix[y] = 255
	}
	for y := 0; y < mh; y++ {
		for x := 0; x < mw; x++ {
			if !mx.Get(x, y) {
				continue
			}
			for dy := 0; dy < side; dy++ {
				for dx := 0; dx < side; dx++ {
					img.Pix[img.PixOffset((x+zxQuietZone)*side+dx, (y+zxQuietZone)*side+dy)] = 0
				}
			}
		}
	}
	return img, mw
}

// warpToQuad 把 src 铺进 dst 上的四边形：每个目标像素反算回 src 再双线性取值。
// 反算靠单应矩阵求逆，四角先送回单位方自检一遍，免得矩阵写错了还测得“很干净”。
func warpToQuad(t *testing.T, src *image.Gray, dst *image.Gray, quad [4]zxPt) {
	t.Helper()
	inv := inv3(unitToQuad(quad))
	for i, p := range quad {
		u, v := mapBack(inv, p.x, p.y)
		if du, dv := math.Abs(u-zxUnit[i][0])*float64(src.Bounds().Dx()), math.Abs(v-zxUnit[i][1])*float64(src.Bounds().Dy()); du > 1 || dv > 1 {
			t.Fatalf("第 %d 角回到单位方是 (%.3f,%.3f)，要 (%.3f,%.3f)", i, u, v, zxUnit[i][0], zxUnit[i][1])
		}
	}
	sb := src.Bounds()
	for y := dst.Bounds().Min.Y; y < dst.Bounds().Max.Y; y++ {
		for x := dst.Bounds().Min.X; x < dst.Bounds().Max.X; x++ {
			u, v := mapBack(inv, float64(x), float64(y))
			sx, sy := u*float64(sb.Dx()-1), v*float64(sb.Dy()-1)
			if sx < 0 || sy < 0 || sx > float64(sb.Dx()-1) || sy > float64(sb.Dy()-1) {
				continue // 四边形之外：留纸色
			}
			dst.Pix[dst.PixOffset(x, y)] = sampleGray(src, sx, sy)
		}
	}
}

// zxUnit 是 quad 四角的先后顺序对应的单位方坐标：左上、右上、右下、左下。
var zxUnit = [4][2]float64{{0, 0}, {1, 0}, {1, 1}, {0, 1}}

// unitToQuad 解「单位方 → 四边形」的单应矩阵，8 个未知数、8 条方程。
func unitToQuad(q [4]zxPt) [8]float64 {
	var a [8][9]float64
	for i, uv := range zxUnit {
		u, v, X, Y := uv[0], uv[1], q[i].x, q[i].y
		a[2*i] = [9]float64{u, v, 1, 0, 0, 0, -X * u, -X * v, X}
		a[2*i+1] = [9]float64{0, 0, 0, u, v, 1, -Y * u, -Y * v, Y}
	}
	return solve8(a)
}

func solve8(a [8][9]float64) [8]float64 {
	for col := 0; col < 8; col++ {
		piv := col
		for r := col + 1; r < 8; r++ {
			if math.Abs(a[r][col]) > math.Abs(a[piv][col]) {
				piv = r
			}
		}
		a[col], a[piv] = a[piv], a[col]
		for c := 9 - 1; c >= col; c-- {
			a[col][c] /= a[col][col]
		}
		for r := 0; r < 8; r++ {
			if r == col || a[r][col] == 0 {
				continue
			}
			f := a[r][col]
			for c := 9 - 1; c >= col; c-- {
				a[r][c] -= f * a[col][c]
			}
		}
	}
	var out [8]float64
	for i := range out {
		out[i] = a[i][8]
	}
	return out
}

// inv3 求 [m0 m1 m2; m3 m4 m5; m6 m7 1] 的逆。
func inv3(m [8]float64) [9]float64 {
	a := [3][3]float64{{m[0], m[1], m[2]}, {m[3], m[4], m[5]}, {m[6], m[7], 1}}
	det := a[0][0]*(a[1][1]*a[2][2]-a[1][2]*a[2][1]) - a[0][1]*(a[1][0]*a[2][2]-a[1][2]*a[2][0]) + a[0][2]*(a[1][0]*a[2][1]-a[1][1]*a[2][0])
	var out [9]float64
	if det == 0 {
		return out
	}
	out[0] = (a[1][1]*a[2][2] - a[1][2]*a[2][1]) / det
	out[1] = (a[0][2]*a[2][1] - a[0][1]*a[2][2]) / det
	out[2] = (a[0][1]*a[1][2] - a[0][2]*a[1][1]) / det
	out[3] = (a[1][2]*a[2][0] - a[1][0]*a[2][2]) / det
	out[4] = (a[0][0]*a[2][2] - a[0][2]*a[2][0]) / det
	out[5] = (a[0][2]*a[1][0] - a[0][0]*a[1][2]) / det
	out[6] = (a[1][0]*a[2][1] - a[1][1]*a[2][0]) / det
	out[7] = (a[0][1]*a[2][0] - a[0][0]*a[2][1]) / det
	out[8] = (a[0][0]*a[1][1] - a[0][1]*a[1][0]) / det
	return out
}

func mapBack(inv [9]float64, x, y float64) (float64, float64) {
	w := inv[6]*x + inv[7]*y + inv[8]
	if w == 0 {
		return -1, -1
	}
	return (inv[0]*x + inv[1]*y + inv[2]) / w, (inv[3]*x + inv[4]*y + inv[5]) / w
}

func sampleGray(img *image.Gray, x, y float64) byte {
	b := img.Bounds()
	x0 := int(math.Floor(x))
	y0 := int(math.Floor(y))
	fx, fy := x-float64(x0), y-float64(y0)
	at := func(px, py int) float64 {
		return float64(img.Pix[img.PixOffset(clampInt(px, b.Min.X, b.Max.X-1), clampInt(py, b.Min.Y, b.Max.Y-1))])
	}
	top := at(x0, y0)*(1-fx) + at(x0+1, y0)*fx
	bottom := at(x0, y0+1)*(1-fx) + at(x0+1, y0+1)*fx
	return byte(top*(1-fy) + bottom*fy)
}

// blurGray 是 [1 2 1]/4 的两趟可分离模糊。
func blurGray(img *image.Gray) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	off := func(x, y int) int { return img.PixOffset(b.Min.X+x, b.Min.Y+y) }
	tmp := make([]byte, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			sum := int(img.Pix[off(max(x-1, 0), y)]) + 2*int(img.Pix[off(x, y)]) + int(img.Pix[off(min(x+1, w-1), y)])
			tmp[y*w+x] = byte((sum + 2) / 4)
		}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			sum := int(tmp[max(y-1, 0)*w+x]) + 2*int(tmp[y*w+x]) + int(tmp[min(y+1, h-1)*w+x])
			img.Pix[off(x, y)] = byte((sum + 2) / 4)
		}
	}
}

func pressContrast(img *image.Gray, k, mid float64) {
	for i := range img.Pix {
		v := mid + (float64(img.Pix[i])-mid)*k
		img.Pix[i] = byte(clampInt(int(math.Round(v)), 0, 255))
	}
}

// addNoise 用固定种子的同余发生器，保证 CI 每次合成出的都是同一张图。
func addNoise(img *image.Gray, amp int) {
	seed := uint64(20261203)
	for i := range img.Pix {
		seed = seed*6364136223846793005 + 1442695040888963407
		n := int((seed>>33)%uint64(2*amp+1)) - amp
		img.Pix[i] = byte(clampInt(int(img.Pix[i])+n, 0, 255))
	}
}

// loadGray 按魔数认 PNG/JPEG，别的直接失败。
func loadGray(t *testing.T, path string) *image.Gray {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("打不开探针图: %v", err)
	}
	defer f.Close()
	head := make([]byte, 8)
	if _, err := f.Read(head); err != nil {
		t.Fatalf("探针图读不了: %v", err)
	}
	if _, err := f.Seek(0, 0); err != nil {
		t.Fatalf("探针图倒不回去: %v", err)
	}
	var img image.Image
	if head[1] == 'P' && head[2] == 'N' {
		img, err = png.Decode(f)
	} else if head[0] == 0xff && head[1] == 0xd8 {
		img, err = jpeg.Decode(f)
	} else {
		t.Fatalf("探针图不是 PNG 也不是 JPEG")
	}
	if err != nil {
		t.Fatalf("探针图解不开: %v", err)
	}
	src := img.Bounds()
	out := image.NewGray(image.Rect(0, 0, src.Dx(), src.Dy()))
	for y := 0; y < src.Dy(); y++ {
		for x := 0; x < src.Dx(); x++ {
			r, g, bl, _ := img.At(src.Min.X+x, src.Min.Y+y).RGBA()
			out.Pix[out.PixOffset(x, y)] = byte((r + 2*g + bl) >> 10)
		}
	}
	return out
}
