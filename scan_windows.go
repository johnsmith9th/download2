//go:build windows

package main

import (
	"errors"
	"fmt"
	"image"
	"os/exec"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/w32"

	"download2/internal/apperr"
)

// captureVirtualDesktop 把整个虚拟桌面（所有显示器并起来的矩形）抓成一张灰度图。
//
// 为什么抓虚拟桌面而不是本窗口那一屏：屏幕上那个码不一定长在药丸所在的那块屏上，
// 而「扫一眼屏幕」这句话里的屏幕从来包括旁边那一块。显示器之间的空隙会抓成纯色，
// 不影响解码，因为纯色里没有码。
//
// 为什么用 GDI 的 BitBlt 而不是 PrintWindow：PrintWindow 逐窗口问它自己画，
// 抓的是「这一个窗口」；这里要的是一整块屏幕的合成结果。代价是硬件叠加层里的画面
// （部分播放器、DRM、游戏内 HUD）不在这条路上，那种码只能报「没找到」。
//
// DPI 不在这里管：Wails 在建窗之前就把进程设成 PER_MONITOR_AWARE_V2，
// 所以 GetSystemMetrics 给的已经是物理像素（本机 150% 缩放实测如此）。
// 这里再调一次 SetProcessDpiAwarenessContext 只会换来 ACCESS_DENIED。
func captureVirtualDesktop() (*image.Gray, error) {
	// 抓屏这一路的 DC 与位图全在一个线程上出生和收摊，跨线程用 DC 是未定义行为。
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	// 原点可能为负（副屏挂在主屏左边），所以 vx/vy 只当 BitBlt 的源偏移，不进图像坐标。
	vx := w32.GetSystemMetrics(w32.SM_XVIRTUALSCREEN)
	vy := w32.GetSystemMetrics(w32.SM_YVIRTUALSCREEN)
	w := w32.GetSystemMetrics(w32.SM_CXVIRTUALSCREEN)
	h := w32.GetSystemMetrics(w32.SM_CYVIRTUALSCREEN)
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("虚拟桌面量出来是 %dx%d（原点 %d,%d）", w, h, vx, vy)
	}

	desk := w32.GetDC(w32.GetDesktopWindow())
	if desk == 0 {
		return nil, errors.New("拿不到桌面 DC")
	}
	defer w32.ReleaseDC(w32.GetDesktopWindow(), desk)

	mem := w32.CreateCompatibleDC(desk)
	if mem == 0 {
		return nil, errors.New("拿不到兼容内存 DC")
	}
	defer w32.DeleteDC(mem)

	bmi := w32.BITMAPINFO{BmiHeader: w32.BITMAPINFOHEADER{
		BiSize:        uint32(unsafe.Sizeof(w32.BITMAPINFOHEADER{})),
		BiWidth:       int32(w),
		BiHeight:      -int32(h), // 负数＝自上而下，省掉一次翻转
		BiPlanes:      1,
		BiBitCount:    32,
		BiCompression: w32.BI_RGB,
		BiSizeImage:   uint32(w * h * 4),
	}}
	var bits unsafe.Pointer
	bmp := w32.CreateDIBSection(desk, &bmi, w32.DIB_RGB_COLORS, &bits, 0, 0)
	if bmp == 0 || bits == nil {
		return nil, syscall.GetLastError()
	}
	defer w32.DeleteObject(w32.HGDIOBJ(bmp))
	old := w32.SelectObject(mem, w32.HGDIOBJ(bmp))
	defer w32.SelectObject(mem, old)

	w32.BitBlt(mem, 0, 0, w, h, desk, vx, vy, w32.SRCCOPY|w32.CAPTUREBLT)

	return grayFromBGRA(unsafe.Slice((*byte)(bits), w*h*4), w, h)
}

// grayFromBGRA 把 DIB 里的小端 BGRA 收成灰度。
//
// 亮度取 (r+2g+b)/4：二值化只看相对高低，权重用哪一档都不改结果，而这一档省掉了乘法。
//
// 顺带查一次「画面是死的」：整屏逐像素同一个值时不当成「没找到二维码」，
// 当成抓屏没拿到东西 —— 锁屏与某些 RDP 会话给的就是一张纯色，
// 那句「没找到」在那种场合是假话。
func grayFromBGRA(src []byte, w, h int) (*image.Gray, error) {
	out := image.NewGray(image.Rect(0, 0, w, h))
	var base byte
	seen, uniform := false, true
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := (y*w + x) * 4
			b := byte((uint32(src[i+2]) + 2*uint32(src[i+1]) + uint32(src[i])) >> 2)
			out.Pix[out.PixOffset(x, y)] = b
			switch {
			case !seen:
				base, seen = b, true
			case b != base:
				uniform = false
			}
		}
	}
	if seen && uniform {
		return nil, fmt.Errorf("整屏是同一个灰度值 %d，当作没抓到画面", base)
	}
	return out, nil
}

// openInBrowser 把链接交给缺省浏览器。
//
// 用 rundll32 的 FileProtocolHandler 而不是 `cmd /c start`：后者把 URL 交给
// shell 解析，里面的 & 和 ^ 会被当成命令分隔符（扫码扫出来的 URL 常带查询串，
// 这不是假设）。参数表直接交给 exec，不经过 shell，所以也不用自己加引号。
// 不等退出：rundll32 活着的时候浏览器还没起来呢，等它就等于把一次「打开」报成挂住。
func openInBrowser(link string) error {
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", link)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// Scan 抓一次屏幕、解一遍二维码，然后按「一个链接就开、其它都复制」那条规矩办事。
//
// 跑在自己的 goroutine 上（v3 每条 window message 一次 go handleWindowMessage），
// 所以这一两秒里药丸照常拖、照常画，不需要在这里让路。
func (u *UI) Scan() Result {
	if !u.scanning.CompareAndSwap(false, true) {
		return okResult(scanResult{Kind: scanBusy})
	}
	defer u.scanning.Store(false)

	started := time.Now()
	img, err := captureVirtualDesktop()
	if err != nil {
		u.log.Error("扫一扫抓屏", "err", err)
		return errResult(apperr.Wrap(apperr.EScanFailed, "抓不到屏幕，扫一扫没法开始。", err))
	}

	hits, err := decodeQRs(img)
	if err != nil {
		// 「这个版本没有识别能力」和「屏幕上没码」得分开说：后者重按一次也许就有，
		// 前者按一万次也一样 —— 它只出现在自建时加了 -NoZxing 的那份二进制里。
		u.log.Error("扫一扫解码", "err", err, "zxing", zxingReady())
		return errResult(apperr.Wrap(apperr.EScanFailed, "这个版本没带二维码识别库，扫描用不了。", err))
	}
	var texts []string
	for _, hit := range hits {
		texts = append(texts, hit.text)
	}
	kind, link, clip := classifyQRs(texts)
	res := scanResult{Kind: kind, Count: len(dedupTexts(texts))}

	// 打开与复制失败都只把布尔位翻成 false：用户要知道的是「解出了几个、动没动东西」，
	// 而那一句中文前端说得出，不必升级成一次故障。
	switch kind {
	case scanURL:
		if err := openInBrowser(link); err != nil {
			u.log.Error("扫一扫开浏览器", "err", err)
		} else {
			res.Opened = true
		}
	case scanClip:
		if err := w32.SetClipboardText(clip); err != nil {
			u.log.Error("扫一扫写剪贴板", "err", err)
		} else {
			res.Copied = true
		}
	}

	// 只记判决和耗时，不记译出来的文本：屏幕上那串东西可能是 token。
	// zxing 这一位是「这一版二进制有没有链上原生库」，排查解不动时先看它。
	u.log.Info("扫一扫", "kind", kind, "count", res.Count, "ms", time.Since(started).Milliseconds(), "zxing", zxingReady())
	return okResult(res)
}
