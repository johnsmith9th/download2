//go:build windows

package main

import (
	"testing"
)

// 连点挡在 Go 这一位上，而不只挡在前端：前端的标志位要等 IPC 一个来回才落下，
// 而那一个来回里第二次点击完全可能已经进去了。
func TestScanDoesNotStartASecondCapture(t *testing.T) {
	u, _, _ := newTestUI(t)
	u.scanning.Store(true)
	t.Cleanup(func() { u.scanning.Store(false) })

	got := u.Scan()
	if !got.OK {
		t.Fatalf("重入那一次不该报错，应当回一个「什么都没做」的判决：%+v", got)
	}
	res, ok := got.Data.(scanResult)
	if !ok {
		t.Fatalf("答复的形状不对：%#v", got.Data)
	}
	if res.Kind != scanBusy {
		t.Errorf("判决是 %q, 想要 %q", res.Kind, scanBusy)
	}
	if !u.scanning.Load() {
		t.Error("重入那次把别人那一格忙碌标记清了：上一次跑完就再没人挡连点")
	}
}

// 锁屏与某些远程会话给出来的就是一张纯色。那种场合说「没找到二维码」是假话 ——
// 它连画面都没拿到，所以这里要的是错误，不是一个空的判决。
func TestGrayFromBGRARefusesASolidFrame(t *testing.T) {
	w, h := 8, 4
	frame := make([]byte, w*h*4)
	if _, err := grayFromBGRA(frame, w, h); err == nil {
		t.Error("整屏同一个值却当成抓到了画面")
	}
	frame[len(frame)-4] = 200 // 最后一个像素的蓝通道：有一个不一样就是有内容
	img, err := grayFromBGRA(frame, w, h)
	if err != nil {
		t.Fatalf("有一处不同就不该算纯色：%v", err)
	}
	if got := img.Bounds().Dx() * img.Bounds().Dy(); got != w*h {
		t.Errorf("图是 %d 个像素, 想要 %d", got, w*h)
	}
}

// 灰度这一档不用准，只要单调：二值化看的是相对高低。收的是 1:2:1（绿占两位），
// 所以纯红与纯蓝在这里同为 63 —— 换成 ITU-R 那套权重就会把这两个拆开，那是个行为改动。
func TestGrayFromBGRWeightsGreenDouble(t *testing.T) {
	frame := []byte{
		0, 0, 255, 255, // 纯红（BGRA：第三个字节才是 R）
		0, 255, 0, 255, // 纯绿
		255, 0, 0, 255, // 纯蓝
	}
	img, err := grayFromBGRA(frame, 3, 1)
	if err != nil {
		t.Fatalf("%v", err)
	}
	red, green, blue := img.Pix[0], img.Pix[1], img.Pix[2]
	if green <= red || red != blue {
		t.Errorf("灰度是 红%d 绿%d 蓝%d, 想要绿最高、红与蓝相等", red, green, blue)
	}
}
