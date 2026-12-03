package main

import (
	"net/url"
	"strings"
)

// 扫一扫的四种判决。值进 Result 信封也进前端选文案的 key，所以两边共用这几个词，
// 口径同 dropUp/dropDown：不在两处各翻译一次。
const (
	scanNone = "none" // 屏幕上一个二维码都没有
	scanURL  = "url"  // 恰好一个且是网页链接 → 交给缺省浏览器
	scanClip = "clip" // 其余（多个 / 单个非链接）→ 写剪贴板
	scanBusy = "busy" // 上一次还没跑完 → 什么都不做，也不 Toast
)

// scanMaxHits 是一次点按最多要认几个码。屏幕上并排放两三个已经是极限，
// 再多就是原生库在整帧上追噪声了。
const scanMaxHits = 4

// scanResult 是「扫一扫」的答复。opened/copied 失败只降级成布尔而不报 error：
// 用户仍然要知道屏幕上到底解出了几个码，那才是这一句中文要说的事。
//
// 译码文本一律不过 IPC —— 屏幕上的东西可能是 token 或私人链接，
// 而 toast 只有两行、裁到 60 格（见 TestScanToastCopyFitsTheToast），报数量比回显原文合适。
type scanResult struct {
	Kind   string `json:"kind"`
	Count  int    `json:"count"`
	Opened bool   `json:"opened"`
	Copied bool   `json:"copied"`
}

// qrHit 是一个解出来的码：文本加它在图里的外接框（像素，含头去尾）。
type qrHit struct {
	text   string
	x0, y0 int
	x1, y1 int
}

// isWebURL 判断这段文本是不是「能直接交给浏览器的网页地址」。
//
// 只认 http/https，而且主机名得有点样子：带点的名字或字面 IP。于是 weixin://、
// mailto:、裸文本、"http://"（没主机）、"https://x"（没域名后缀）全部落否，
// 落否的走剪贴板那条路 —— 一串扫码枪打出来的序号不该换来一次浏览器启动。
func isWebURL(s string) bool {
	if s == "" || strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	u, err := url.Parse(s)
	if err != nil || u.Opaque != "" {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
	default:
		return false
	}
	host := u.Hostname()
	if host == "" {
		return false
	}
	return strings.Contains(host, ".") || strings.Contains(host, ":")
}

// dedupTexts 精确去重并保持先后的顺序。屏幕上同一个码常常被两处同时显示
// （浏览器标签页 + 侧边栏预览），那种重复算一个，不该把用户引到「复制」那一档。
func dedupTexts(texts []string) []string {
	seen := make(map[string]bool, len(texts))
	out := make([]string, 0, len(texts))
	for _, t := range texts {
		if seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}

// classifyQRs 是「一个链接就开、其它都复制」这一条判决里纯函数的部分。
func classifyQRs(texts []string) (kind, urlText, clipText string) {
	uniq := dedupTexts(texts)
	switch {
	case len(uniq) == 0:
		return scanNone, "", ""
	case len(uniq) == 1 && isWebURL(uniq[0]):
		return scanURL, uniq[0], ""
	default:
		return scanClip, "", strings.Join(uniq, "\n")
	}
}

func overlapsAny(hits []qrHit, h qrHit) bool {
	for _, o := range hits {
		if h.x0 < o.x1 && o.x0 < h.x1 && h.y0 < o.y1 && o.y0 < h.y1 {
			return true
		}
	}
	return false
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
