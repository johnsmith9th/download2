package main

import (
	"image"
	"image/color"
	"testing"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
)

// 这几条用 gozxing 自己的编码器现场合成图，不碰屏幕也不碰真文件，
// 所以 CI 上跑得过，也不需要谁手攒一张二维码 png 摆在仓库里。

// imageGraySolid 造一张纯色灰度图。
func imageGraySolid(w, h int, v byte) *image.Gray {
	img := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetGray(x, y, color.Gray{Y: v})
		}
	}
	return img
}

// grayQR 把一句内容画成白底黑码的 size×size 灰度图。
func grayQR(t *testing.T, content string, size int) *image.Gray {
	t.Helper()
	bm, err := qrcode.NewQRCodeWriter().Encode(content, gozxing.BarcodeFormat_QR_CODE, size, size, nil)
	if err != nil {
		t.Fatalf("造码失败 %q: %v", content, err)
	}
	img := imageGraySolid(size, size, 255)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			if bm.Get(x, y) {
				img.SetGray(x, y, color.Gray{Y: 0})
			}
		}
	}
	return img
}

// pasteGray 把 src 贴进 dst 的 at 处：屏幕上两个码是两张分开的图，测试也照这么摆。
func pasteGray(t *testing.T, dst, src *image.Gray, at image.Point) {
	t.Helper()
	b := src.Bounds()
	if image.Rect(at.X, at.Y, at.X+b.Dx(), at.Y+b.Dy()).Dx() > dst.Bounds().Dx() {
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
			x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
		}
	}
	if x1 < x0 {
		return image.Rectangle{}
	}
	return image.Rect(x0, y0, x1+1, y1+1)
}

// assertCovers 钉的是这一条：外接框必须把码身整个罩住。少罩一圈，下一轮就把
// 同一个码再解一遍，两个码的屏幕会被报成一个。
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

	hits := decodeQRs(img)
	if len(hits) != 1 {
		t.Fatalf("解出 %d 个码, 想要 1 个: %#v", len(hits), hits)
	}
	if hits[0].text != "https://example.com/a" {
		t.Errorf("解出来是 %q, 想要 %q", hits[0].text, "https://example.com/a")
	}
	assertCovers(t, hits[0], code)
	// 也别推过头：把码身以外两个模块宽的留白之外全圈进去，邻居就没了。
	if got := (hits[0].x1 - hits[0].x0) - (code.Dx()); got > code.Dx()/4 {
		t.Errorf("外接框比码身宽出 %d 像素（码身宽 %d），外扩太狠会吃掉旁边的码", got, code.Dx())
	}
}

// 掩码循环的回归测试：gozxing 一次只吐一个码，「几个」是靠把上一个涂白再解数出来的。
// 这一条挂掉的表现正是用户最难受的那种：屏幕上明明两张码，界面上说「已打开链接」。
func TestDecodeQRsFindsTwoCodes(t *testing.T) {
	img := imageGraySolid(500, 300, 255)
	pasteGray(t, img, grayQR(t, "https://a.example/x", 140), image.Pt(20, 80))
	pasteGray(t, img, grayQR(t, "https://b.example/y", 140), image.Pt(340, 80))

	hits := decodeQRs(img)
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
	if hits := decodeQRs(imageGraySolid(300, 200, 255)); len(hits) != 0 {
		t.Errorf("一张白纸上解出了东西：%#v", hits)
	}
}

// 深色主题是反色码：白模块压在深底上，二值化那边正好整个反过来。
func TestDecodeQRsOnInvertedCode(t *testing.T) {
	img := imageGraySolid(400, 400, 20)
	pasteGray(t, img, grayQR(t, "https://dark.example", 180), image.Pt(110, 110))
	if hits := decodeQRs(img); len(hits) != 1 || hits[0].text != "https://dark.example" {
		t.Errorf("反色码没解出来：%#v", hits)
	}
}

// decodeQRs 要往图上抹码，所以它必须动副本而不是动进来那张：
// 调用方拿着原图还有别的用处（比如以后要标框），被悄悄改过就说不清了。
func TestDecodeQRsDoesNotMutateInput(t *testing.T) {
	img := imageGraySolid(400, 400, 255)
	pasteGray(t, img, grayQR(t, "https://example.com", 180), image.Pt(110, 110))
	before := append([]byte(nil), img.Pix...)
	decodeQRs(img)
	if string(before) != string(img.Pix) {
		t.Error("传进来的图被抹过：decodeQRs 得在副本上干这事")
	}
}

// 小码只有带 TRY_HARDER 的那一趟捞得到：4K 桌面上一个 120 像素的码（聊天窗口里
// 缩略图那么大），不带这个 hint 时检测器根本扫不到它。
// 这一条钉的是「不更用力先来」不能把后一趟省掉 —— 两趟是各管一段的。
func TestDecodeQRsNeedsTryHarderForSmallCode(t *testing.T) {
	const text = "https://dppt.hubei.chinatax.gov.cn:8443/v/2_26422000003540028741_2026100717511490N171914"
	img := imageGraySolid(3840, 2160, 245)
	pasteGray(t, img, grayQR(t, text, 120), image.Pt(1920, 1080))

	hits := decodeQRs(img)
	if len(hits) != 1 || hits[0].text != text {
		t.Fatalf("4K 图上的小码丢了：%#v", hits)
	}
}
