//go:build windows

package main

import (
	"os"
	"testing"
	"time"

	"download2/internal/zxingscan"
)

const zxLiveEnv = "DOWNLOAD2_SCAN_LIVE"

// TestZxingDecodesLiveScreen 是本机端到端：真抓屏 → 真 cgo → 真判决，中间没有假图。
// 只在设了 DOWNLOAD2_SCAN_LIVE 时跑，屏幕上有没有码都算过——它测的是「这条路走得通」。
func TestZxingDecodesLiveScreen(t *testing.T) {
	if !zxingscan.Available() {
		t.Skip("没开 zxingcpp 标签，原生库没链进来")
	}
	if os.Getenv(zxLiveEnv) == "" {
		t.Skip("设 " + zxLiveEnv + "=1 才跑：它要真的动一次抓屏")
	}
	img, err := captureVirtualDesktop()
	if err != nil {
		t.Fatalf("抓屏失败: %v", err)
	}
	started := time.Now()
	hits, err := zxingscan.Read(img, zxingscan.Options{MaxHits: scanMaxPasses, Denoise: true})
	if err != nil {
		t.Fatalf("原生解码失败: %v", err)
	}
	t.Logf("%dx%d 抓屏后原生解出 %d 个码，用时 %dms", img.Bounds().Dx(), img.Bounds().Dy(), len(hits), time.Since(started).Milliseconds())
	if len(hits) == 0 {
		t.Log("屏幕上一个码都没有：这一趟只证明了链路走得通")
	}
}
