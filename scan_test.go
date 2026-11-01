package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestIsWebURL(t *testing.T) {
	for _, c := range []struct {
		in   string
		want bool
	}{
		{"https://example.com", true},
		{"http://example.com/a?b=1&c=2", true},
		{"HTTPS://EXAMPLE.com/A", true},
		{"http://127.0.0.1:8080/x", true},
		{"https://[::1]:8443/", true},
		{"", false},
		{"http://", false},                   // 没主机
		{"https://x", false},                 // 域名后缀都没有，多半不是地址
		{"weixin://dl/business/?t=1", false}, // 别的程序自己认领的 scheme
		{"mailto:someone@example.com", false},
		{"example.com/a", false},   // 没 scheme：交给浏览器就是搜一个怪词
		{"1234567890", false},      // 一串序号
		{"https://a.com b", false}, // 空格之后还有话：这不是一个地址
		{"https://a.com\nB", false},
	} {
		if got := isWebURL(c.in); got != c.want {
			t.Errorf("isWebURL(%q) = %v, 想要 %v", c.in, got, c.want)
		}
	}
}

func TestClassifyQRs(t *testing.T) {
	for _, c := range []struct {
		name         string
		texts        []string
		wantKind     string
		wantURL      string
		wantClip     string
		wantDistinct int
	}{
		{"没找到", nil, scanNone, "", "", 0},
		{"一个链接", []string{"https://example.com"}, scanURL, "https://example.com", "", 1},
		{"一个非链接", []string{"WIFI:T:WPA;S:网;P:123;;"}, scanClip, "", "WIFI:T:WPA;S:网;P:123;;", 1},
		{"两个码", []string{"https://a.com", "纯文本"}, scanClip, "", "https://a.com\n纯文本", 2},
		{"两个都是链接也照复制", []string{"https://a.com", "https://b.com"}, scanClip, "", "https://a.com\nhttps://b.com", 2},
		// 屏幕上同一个码常被两个窗口同时摆出来，那算一个：去重后就落回「一个链接就开」。
		{"同一个码两次", []string{"https://a.com", "https://a.com"}, scanURL, "https://a.com", "", 1},
		{"重复的三个", []string{"甲", "乙", "甲"}, scanClip, "", "甲\n乙", 2},
	} {
		kind, link, clip := classifyQRs(c.texts)
		if kind != c.wantKind || link != c.wantURL || clip != c.wantClip {
			t.Errorf("%s: 判决是 (%s,%q,%q), 想要 (%s,%q,%q)", c.name, kind, link, clip, c.wantKind, c.wantURL, c.wantClip)
		}
		if got := len(dedupTexts(c.texts)); got != c.wantDistinct {
			t.Errorf("%s: 去重后是 %d 个, 想要 %d 个", c.name, got, c.wantDistinct)
		}
	}
}

// 复制那一档走的是换行：多条文本粘进输入框时要一行一条，
// 用空格或分号拼起来会把「两行各自的地址」毁成一行读不通的东西。
func TestClassifyQRsJoinsWithNewline(t *testing.T) {
	_, _, clip := classifyQRs([]string{"甲", "乙"})
	if strings.Contains(clip, " ") || !strings.Contains(clip, "\n") {
		t.Errorf("多条该用换行拼，拿到 %q", clip)
	}
}

func TestDedupTextsKeepsFirstOrder(t *testing.T) {
	got := dedupTexts([]string{"丙", "甲", "丙", "乙", "甲"})
	want := []string{"丙", "甲", "乙"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("去重后是 %v, 想要 %v", got, want)
	}
}

func TestOverlapsAny(t *testing.T) {
	hits := []qrHit{{text: "甲", x0: 0, y0: 0, x1: 100, y1: 100}}
	for _, c := range []struct {
		name string
		hit  qrHit
		want bool
	}{
		{"离开的", qrHit{x0: 200, y0: 0, x1: 300, y1: 100}, false},
		{"压住的", qrHit{x0: 90, y0: 90, x1: 190, y1: 190}, true},
		{"边对边", qrHit{x0: 100, y0: 0, x1: 200, y1: 100}, false},
	} {
		if got := overlapsAny(hits, c.hit); got != c.want {
			t.Errorf("%s: 重叠判成 %v, 想要 %v", c.name, got, c.want)
		}
	}
}

func TestMaskPaintsOnlyTheBox(t *testing.T) {
	img := imageGraySolid(40, 40, 0)
	mask(img, qrHit{x0: 10, y0: 10, x1: 20, y1: 20}, 255)
	if img.Pix[img.PixOffset(15, 15)] != 255 {
		t.Error("框里没被抹掉：下一轮还会解出同一个码")
	}
	if img.Pix[img.PixOffset(9, 15)] != 0 || img.Pix[img.PixOffset(20, 20)] != 0 {
		t.Error("抹到框外面去了：旁边的码会被一起抹掉")
	}
}

// 扫一扫的那几句中文是前端字典里的，不经过 Go，所以 Go 侧唯一能钉的是「两行装不装得下」。
// 这里直接读那份 JS：抄一份字符串进测试只会钉住抄件，字典改了测试还绿着。
func TestScanToastCopyFitsTheToast(t *testing.T) {
	raw, err := os.ReadFile("frontend/js/i18n.js")
	if err != nil {
		t.Skipf("读不到前端字典：%v", err)
	}
	one := regexp.MustCompile(`"(toast\.scan\.\w+|btn\.scan|pill\.scanning)": "((?:[^"\\]|\\.)*)"`)
	seen := map[string]int{}
	for _, m := range one.FindAllStringSubmatch(string(raw), -1) {
		text := strings.ReplaceAll(m[2], "{n}", "9")
		seen[m[1]]++
		// zh 与 en 各一次，两处都得塞进那两行。
		if c := toastCells(text); c > toastCellsMax {
			t.Errorf("%s 那句要 %d 个半角位，两行只放得下 %d 个：%s", m[1], c, toastCellsMax, text)
		}
	}
	for _, key := range []string{"btn.scan", "pill.scanning", "toast.scan.opened", "toast.scan.openFail",
		"toast.scan.copied", "toast.scan.clipFail", "toast.scan.none"} {
		if seen[key] != 2 {
			t.Errorf("%s 在字典里出现 %d 次，zh 与 en 应当各一次", key, seen[key])
		}
	}
}
