package main

import (
	"image"
	"math"
	"testing"
	"time"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
)

// 救援趟的回归测试。它钉的是真机上那件事：一颗模块宽不到 2.2 像素的码，第一趟解不动，
// 整帧双线性放大一档之后解得动 —— 而放大不增加任何信息，只是把整数舍入的相对影响摊薄。

// resampleGray 用「像素中心对齐」的双线性把 src 重采样到 w×h，放大缩小都走这一条。
//
// 为什么测试要自己写一个，而不是直接用 grayQR 编一颗 72 像素的码：gozxing 的编码器只按
// 整数倍模块渲染，要的「72 像素」实际会给成 84 像素（模块宽 2 或 3 的整数倍），
// 黑白干净得跟真机完全不像。真机那颗是被浏览器缩小过位图，模块边界全落在非整数像素上、
// 混成灰阶 —— 只有重采样能造出那种码。
func resampleGray(t *testing.T, src *image.Gray, w, h int) *image.Gray {
	t.Helper()
	b := src.Bounds()
	out := image.NewGray(image.Rect(0, 0, w, h))
	at := func(x, y int) float64 {
		return float64(src.Pix[src.PixOffset(clampInt(x, b.Min.X, b.Max.X-1), clampInt(y, b.Min.Y, b.Max.Y-1))])
	}
	kx, ky := float64(b.Dx())/float64(w), float64(b.Dy())/float64(h)
	for oy := 0; oy < h; oy++ {
		sy := (float64(oy)+0.5)*ky + float64(b.Min.Y) - 0.5
		y0 := int(math.Floor(sy))
		fy := sy - float64(y0)
		for ox := 0; ox < w; ox++ {
			sx := (float64(ox)+0.5)*kx + float64(b.Min.X) - 0.5
			x0 := int(math.Floor(sx))
			fx := sx - float64(x0)
			top := at(x0, y0)*(1-fx) + at(x0+1, y0)*fx
			bottom := at(x0, y0+1)*(1-fx) + at(x0+1, y0+1)*fx
			out.Pix[out.PixOffset(ox, oy)] = byte(top*(1-fy) + bottom*fy)
		}
	}
	return out
}

// blurryQR 造一颗「像真机那样被缩小糊过」的码：先按 8 像素一个模块编清晰的，
// 再双线性降到 size 像素（size 含规范要求的 4 格留白）。
func blurryQR(t *testing.T, text string, size int) *image.Gray {
	t.Helper()
	const perModule = 8
	// 要 1×1 就是「一个模块一个像素」：编码器只会在比码身还大的请求上做整数倍放大。
	bm, err := qrcode.NewQRCodeWriter().Encode(text, gozxing.BarcodeFormat_QR_CODE, 1, 1, nil)
	if err != nil {
		t.Fatalf("造码失败 %q: %v", text, err)
	}
	dim := bm.GetWidth()
	crisp := imageGraySolid(dim*perModule, dim*perModule, 255)
	for y := 0; y < dim; y++ {
		for x := 0; x < dim; x++ {
			if !bm.Get(x, y) {
				continue
			}
			for dy := 0; dy < perModule; dy++ {
				for dx := 0; dx < perModule; dx++ {
					crisp.Pix[crisp.PixOffset(x*perModule+dx, y*perModule+dy)] = 0
				}
			}
		}
	}
	return resampleGray(t, crisp, size, size)
}

// far 是给 countQRs 的一个「不会被判定超时」的截止时间：这一条测的是解得动解不动，
// 不是墙钟，所以它绝不许碰 decodeQRs 里那份 3 秒预算。
func far() time.Time { return time.Now().Add(time.Minute) }

// TestDecodeQRsRescuesCodeBelowModuleFloor 是这次交付的主干：真机尺寸的那颗码，
// 第一趟（含 TRY_HARDER、含反色四种组合）一颗都捞不到，走救援趟才捞得到。
//
// 为什么还要单独断言第一趟是 0 个：只断言 decodeQRs 最后有 1 个，那么将来有人把放大挪进
// 第一趟、或者把这颗码测大了，这条测试照样绿 —— 它就不再钉住「靠救援趟」这件事了。
func TestDecodeQRsRescuesCodeBelowModuleFloor(t *testing.T) {
	const text = "https://dppt.hubei.chinatax.gov.cn:8443/v/2_26422000003540028741_2026100717511490N171914"

	frame := imageGraySolid(360, 360, 245)
	pasteGray(t, frame, blurryQR(t, text, 88), image.Pt(136, 136))

	if got := countQRs(frame, far()); len(got) != 0 {
		t.Fatalf("第一趟解出了 %d 个：这颗码没小到需要救援，本条测试的钉法失效了", len(got))
	}
	hits := decodeQRs(frame)
	if len(hits) != 1 || hits[0].text != text {
		t.Fatalf("救援趟没把码捞回来：%#v", hits)
	}
	// 框必须回到原生坐标：直接把放大图上的数报回来，界面会把框画到别处去。
	code := darkExtent(frame)
	if h := hits[0]; h.x0 > code.Min.X || h.y0 > code.Min.Y || h.x1 < code.Max.X || h.y1 < code.Max.Y {
		t.Errorf("外接框 [%d,%d,%d,%d] 没罩住码身 %v（坐标没缩回原生？）", h.x0, h.y0, h.x1, h.y1, code)
	}
}

// TestCountQRsOnUpscaledFrameCountsBothCodes 钉的是「救援趟跑的就是原来那套解一个抹一个」：
// 两颗糊码在放大图上得数出两个，而不是数到第一个就收手，且每个框都落回自己那颗码。
//
// 为什么绕开 decodeQRs 直接问 countQRs：一颗码要不要救援，取决于二值化那 8×8 块跟码身
// 对不对齐（真机实测 81 档平移里只有 6 档解得出），把断言写成「第一趟必须是 0 个」等于
// 把测试钉在一枚骰子上。要不要救由上面那条端到端的测试钉，这里只钉数得清几个。
func TestCountQRsOnUpscaledFrameCountsBothCodes(t *testing.T) {
	const (
		textA = "https://a.example/v/2_26422000003540028741_2026100717511490N171914"
		textB = "https://b.example/v/2_26422000003540028741_2026100717511490N171915"
	)
	codeA, codeB := blurryQR(t, textA, 88), blurryQR(t, textB, 88)
	atA, atB := image.Pt(60, 76), image.Pt(272, 76)
	frame := imageGraySolid(420, 240, 245)
	pasteGray(t, frame, codeA, atA)
	pasteGray(t, frame, codeB, atB)

	up := upscaleBilinear(frame, scanRescueScale)
	if up == nil {
		t.Fatal("420×240 放大 2 倍不该被尺寸闸拦下")
	}
	hits := countQRs(up, far())
	if len(hits) != 2 {
		t.Fatalf("放大图上数出 %d 个码，想要 2 个", len(hits))
	}
	// 框在放大图上是放大过的坐标，报回界面之前必须缩回原生。
	want := map[string]qrHit{}
	for _, h := range hits {
		want[h.text] = shrinkQRHit(h, scanRescueScale)
	}
	if len(want) != 2 {
		t.Fatalf("两个码解出同一个文本：拿到的框 %#v", hits)
	}
	assertCovers(t, want[textA], offsetExtent(codeA, atA))
	assertCovers(t, want[textB], offsetExtent(codeB, atB))
	both := []qrHit{want[textA], want[textB]}
	if overlapsAny(both[:1], both[1]) {
		t.Errorf("两个框压在一起：%#v / %#v —— 缩回原生时串了位", both[0], both[1])
	}
}

// offsetExtent 把「这颗糊码自己的黑像素外接矩形」平移到它贴在原图上的位置。
func offsetExtent(code *image.Gray, at image.Point) image.Rectangle {
	e := darkExtent(code)
	return image.Rect(at.X+e.Min.X, at.Y+e.Min.Y, at.X+e.Max.X, at.Y+e.Max.Y)
}

// TestDecodeQRsRescueDoesNotMutateInput 是 cloneGray 那条合同在放大之后还成立：
// 原图是抓屏那一帧，调用方以后还要拿它做别的事。
func TestDecodeQRsRescueDoesNotMutateInput(t *testing.T) {
	const text = "https://dppt.hubei.chinatax.gov.cn:8443/v/2_26422000003540028741_2026100717511490N171914"
	frame := imageGraySolid(360, 360, 245)
	pasteGray(t, frame, blurryQR(t, text, 88), image.Pt(136, 136))
	before := append([]byte(nil), frame.Pix...)
	decodeQRs(frame)
	if string(before) != string(frame.Pix) {
		t.Error("传进来的图被抹过：救援趟也得在副本上干这事")
	}
}

func TestUpscaleBilinearSizesUniformAndBails(t *testing.T) {
	if got := upscaleBilinear(imageGraySolid(10, 8, 128), 1); got != nil {
		t.Errorf("k=1 不是放大，想要 nil，拿到 %v", got.Bounds().Size())
	}
	// 帧太大就撒手：一次点按不能吃下几百 MB，宁可放弃救援。
	if got := upscaleBilinear(imageGraySolid(7000, 3000, 128), scanRescueScale); got != nil {
		t.Errorf("超过 scanRescueMaxPx 还去放大，想要 nil，拿到 %v", got.Bounds().Size())
	}
	up := upscaleBilinear(imageGraySolid(10, 8, 128), 2)
	if up == nil {
		t.Fatal("10×8 放大 2 倍不该被尺寸闸拦下")
	}
	if s := up.Bounds().Size(); s.X != 20 || s.Y != 16 {
		t.Errorf("放大后 %v，想要 20×16", s)
	}
	for y := 0; y < up.Bounds().Dy(); y++ {
		for x := 0; x < up.Bounds().Dx(); x++ {
			if v := up.Pix[up.PixOffset(x, y)]; v != 128 {
				t.Fatalf("纯色放大后变了：(%d,%d)=%d，想要 128", x, y, v)
			}
		}
	}
}

// TestUpscaleBilinearCenterAligned 钉住坐标口径：放大图的每个像素中心对回原图的
// (i+0.5)/k-0.5，也就是「整幅图对齐」而不是「左上角那格复制 k 份」。
// 差半格意味着边界会被插到隔壁模块里去，四道复核量的段长当场偏一格。
func TestUpscaleBilinearCenterAligned(t *testing.T) {
	src := imageGraySolid(2, 1, 0)
	src.Pix[src.PixOffset(1, 0)] = 255
	up := upscaleBilinear(src, 2)
	if up == nil {
		t.Fatal("2×1 放大 2 倍不该被尺寸闸拦下")
	}
	got := []int{
		int(up.Pix[up.PixOffset(0, 0)]), int(up.Pix[up.PixOffset(1, 0)]),
		int(up.Pix[up.PixOffset(2, 0)]), int(up.Pix[up.PixOffset(3, 0)]),
	}
	if got[0] != 0 || got[3] != 255 {
		t.Errorf("放大图的两端 %v，想要两头各是原图那一列的原值", got)
	}
	// 中心对齐的分界正好落在输出格 1 与 2 之间，所以这两格是关于 128 对称的一对。
	// 坐标口径若错成 ox/k，整串会往左滑半格，得到 [0 128 255 255] 这种不对称的。
	if diff := absDiff(got[1]+got[2], 255); diff > 2 {
		t.Errorf("分界两侧不对称：%v（%d+%d 离 255 差 %d），想要关于中间灰对称", got, got[1], got[2], diff)
	}
	if got[1] >= got[2] {
		t.Errorf("放大图不是单调的：%v", got)
	}
}

// TestShrinkQRHitKeepsBoxNonEmpty：空框既抹不上也去不了重，等于把同一个码报两遍。
func TestShrinkQRHitKeepsBoxNonEmpty(t *testing.T) {
	cases := []struct {
		in   qrHit
		k    int
		want qrHit
	}{
		{qrHit{text: "x", x0: 100, y0: 100, x1: 110, y1: 110}, 2, qrHit{text: "x", x0: 50, y0: 50, x1: 55, y1: 55}},
		{qrHit{text: "y", x0: 1, y0: 1, x1: 2, y1: 2}, 4, qrHit{text: "y", x0: 0, y0: 0, x1: 1, y1: 1}},
		{qrHit{text: "z", x0: 0, y0: 0, x1: 1, y1: 1}, 2, qrHit{text: "z", x0: 0, y0: 0, x1: 1, y1: 1}},
	}
	for _, c := range cases {
		if got := shrinkQRHit(c.in, c.k); got != c.want {
			t.Errorf("shrinkQRHit(%#v, %d) = %#v，想要 %#v", c.in, c.k, got, c.want)
		}
	}
}
