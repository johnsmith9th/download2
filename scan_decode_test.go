package main

import (
	"errors"
	"image"
	"testing"

	"download2/internal/zxingscan"
)

// 这几条测的是判决之外的地基：能不能解出来、框给得对不对、原图动不动。
// 码是当场画的（见 scan_qr_test.go），不碰屏幕也不碰真文件，所以 CI 上跑得过，
// 也不需要谁手攒一张二维码 png 摆在仓库里。

// mustDecode 是这一族测试共用的入口：没链上原生库就跳过，链上了还报错就是缺陷。
func mustDecode(t *testing.T, img *image.Gray) []qrHit {
	t.Helper()
	if !zxingReady() {
		t.Skip("没开 zxingcpp 标签，原生库没链进来")
	}
	hits, err := decodeQRs(img)
	if err != nil {
		t.Fatalf("解码报错: %v", err)
	}
	return hits
}

// 没链上原生库的构建必须明确报错，而不是回一个空列表：那会让「扫描用不了」
// 看起来像「屏幕上没码」。这一条只在标签关着时有意义。
func TestDecodeQRsReportsMissingNativeLib(t *testing.T) {
	if zxingReady() {
		t.Skip("原生库在，这一条测的是它不在")
	}
	if _, err := decodeQRs(imageGraySolid(64, 64, 255)); !errors.Is(err, zxingscan.ErrNoNative) {
		t.Fatalf("报的是 %v，想要 ErrNoNative", err)
	}
}

// imageGraySolid 造一张纯色灰度图。
func imageGraySolid(w, h int, v byte) *image.Gray {
	img := image.NewGray(image.Rect(0, 0, w, h))
	for y := range img.Pix {
		img.Pix[y] = v
	}
	return img
}

// pasteGray 把 src 贴进 dst 的 at 处：屏幕上两个码是两张分开的图，测试也照这么摆。
func pasteGray(t *testing.T, dst, src *image.Gray, at image.Point) {
	t.Helper()
	b := src.Bounds()
	if image.Rect(at.X, at.Y, at.X+b.Dx(), at.Y+b.Dy()).Dx() > dst.Bounds().Dx() ||
		image.Rect(at.X, at.Y, at.X+b.Dx(), at.Y+b.Dy()).Dy() > dst.Bounds().Dy() {
		t.Fatalf("贴不下：%v 处放 %v", at, b)
	}
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			dst.SetGray(at.X+x, at.Y+y, src.GrayAt(b.Min.X+x, b.Min.Y+y))
		}
	}
}

// darkExtent 是图里那些「够黑的像素」的最小外接矩形：码身的真实位置，
// 测试拿它来问外接框盖没盖住，而不是靠人记一组数字。
func darkExtent(img *image.Gray) image.Rectangle {
	b := img.Bounds()
	x0, y0, x1, y1 := b.Max.X, b.Max.Y, b.Min.X, b.Min.Y
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if img.Pix[img.PixOffset(x, y)] >= 128 {
				continue
			}
			x0, y0 = min(x0, x), min(y0, y)
			x1, y1 = max(x1, x), max(y1, y)
		}
	}
	if x1 < x0 {
		return image.Rectangle{}
	}
	return image.Rect(x0, y0, x1+1, y1+1)
}

// assertCovers 钉的是这一条：外接框必须把码身整个罩住。少罩一圈，界面上那个
// 「扫到了」的高亮框就会切掉码的一角，用户也就说不清自己扫的到底是哪一块。
func assertCovers(t *testing.T, hit qrHit, want image.Rectangle) {
	t.Helper()
	if hit.x0 > want.Min.X || hit.y0 > want.Min.Y || hit.x1 < want.Max.X || hit.y1 < want.Max.Y {
		t.Errorf("外接框 [%d,%d,%d,%d] 没罩住码身 %v", hit.x0, hit.y0, hit.x1, hit.y1, want)
	}
}

func TestDecodeQRsFindsOneCode(t *testing.T) {
	img := imageGraySolid(500, 500, 255)
	pasteGray(t, img, grayQR(t, "https://example.com/a", 220), image.Pt(140, 140))
	code := darkExtent(img)

	hits := mustDecode(t, img)
	if len(hits) != 1 {
		t.Fatalf("解出 %d 个码, 想要 1 个: %#v", len(hits), hits)
	}
	if hits[0].text != "https://example.com/a" {
		t.Errorf("解出来是 %q, 想要 %q", hits[0].text, "https://example.com/a")
	}
	assertCovers(t, hits[0], code)
	// 也别推过头：把邻居那颗一起圈进来，两个码就会被去重成一个。
	if got := (hits[0].x1 - hits[0].x0) - code.Dx(); got > code.Dx()/4 {
		t.Errorf("外接框比码身宽出 %d 像素（码身宽 %d），外扩太狠会吃掉旁边的码", got, code.Dx())
	}
}

// 屏幕上并排两颗码是常事（两张发票、支付页加预览）。这一条挂掉的表现正是用户
// 最难受的那种：界面上明明两张码，回复却说「已打开链接」。
func TestDecodeQRsFindsTwoCodes(t *testing.T) {
	img := imageGraySolid(500, 300, 255)
	pasteGray(t, img, grayQR(t, "https://a.example/x", 140), image.Pt(20, 80))
	pasteGray(t, img, grayQR(t, "https://b.example/y", 140), image.Pt(340, 80))

	hits := mustDecode(t, img)
	if len(hits) != 2 {
		t.Fatalf("解出 %d 个码, 想要 2 个: %#v", len(hits), hits)
	}
	got := map[string]bool{}
	for _, h := range hits {
		got[h.text] = true
	}
	for _, want := range []string{"https://a.example/x", "https://b.example/y"} {
		if !got[want] {
			t.Errorf("两个里少了 %q, 拿到 %v", want, got)
		}
	}
	for _, h := range hits {
		if h.x1 <= h.x0 || h.y1 <= h.y0 {
			t.Errorf("外接框是空的：%#v", h)
		}
	}
	if overlapsAny(hits[:1], hits[1]) {
		t.Errorf("两个框压在一起了（%#v / %#v）：那说明外扩太狠，会吃掉旁边的码", hits[0], hits[1])
	}
}

func TestDecodeQRsOnBlankImage(t *testing.T) {
	if hits := mustDecode(t, imageGraySolid(300, 200, 255)); len(hits) != 0 {
		t.Errorf("一张白纸上解出了东西：%#v", hits)
	}
}

// 深色主题是反色码：白模块压在深底上，二值化那边正好整个反过来。
func TestDecodeQRsOnInvertedCode(t *testing.T) {
	img := imageGraySolid(400, 400, 20)
	pasteGray(t, img, grayQR(t, "https://dark.example", 180), image.Pt(110, 110))
	if hits := mustDecode(t, img); len(hits) != 1 || hits[0].text != "https://dark.example" {
		t.Errorf("反色码没解出来：%#v", hits)
	}
}

// 传进来的那张是抓屏原图，调用方以后还要拿它做别的事，被悄悄改过就说不清了。
func TestDecodeQRsDoesNotMutateInput(t *testing.T) {
	img := imageGraySolid(400, 400, 255)
	pasteGray(t, img, grayQR(t, "https://example.com", 180), image.Pt(110, 110))
	before := append([]byte(nil), img.Pix...)
	mustDecode(t, img)
	if string(before) != string(img.Pix) {
		t.Error("传进来的图被动过：解码得在副本上干这事")
	}
}

// 聊天窗口缩略图那么大的码（4K 帧上一个 120 像素的方块）也在承诺范围内：
// 整帧解码不能只顾着大码，把小的当成噪声跳过。
func TestDecodeQRsFindsSmallCodeOnHugeFrame(t *testing.T) {
	const text = "https://scan-selftest.example/v/2_26422000003540028741_2026100717511490N171914"
	img := imageGraySolid(3840, 2160, 245)
	pasteGray(t, img, grayQR(t, text, 120), image.Pt(1920, 1080))

	hits := mustDecode(t, img)
	if len(hits) != 1 || hits[0].text != text {
		t.Fatalf("4K 图上的小码丢了：%#v", hits)
	}
}
