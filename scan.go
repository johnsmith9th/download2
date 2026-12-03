package main

import (
	"image"
	"math"
	"net/url"
	"strings"
	"time"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
)

// 扫一扫的四种判决。值进 Result 信封也进前端选文案的 key，所以两边共用这几个词，
// 口径同 dropUp/dropDown：不在两处各翻译一次。
const (
	scanNone = "none" // 屏幕上一个二维码都没有
	scanURL  = "url"  // 恰好一个且是网页链接 → 交给缺省浏览器
	scanClip = "clip" // 其余（多个 / 单个非链接）→ 写剪贴板
	scanBusy = "busy" // 上一次还没跑完 → 什么都不做，也不 Toast
)

// 数码的轮数与总预算。gozxing 一次只吐一个码，所以「几个码」是把上一个抹掉再解、
// 一轮轮数出来的。预算只在两轮之间检查：单轮没有可中断点，最坏情况是多跑一轮再收手。
const (
	scanMaxPasses = 4
	scanBudget    = 3 * time.Second
)

// 外接框的三道尺寸：seedRatio 是先按定位点外扩的比例（只是个起点，真正的边缘靠量），
// growRatio 是允许往外推多远（相对框自身的边长），contrast 是「还算码的一部分」的门槛。
//
// 为什么不把外扩比例一步算到位：定位点的中心比码的身边缩进 3.5 个模块，而一个模块
// 有多大只有图里量得出来 —— 版本 1 的码缩进占掉边长近七成，版本 10 只占两成。
// 定死的比例要么盖不住小码（同一个码被解第二遍，用户看到「明明两个只报一个」），
// 要么把隔壁那个码一起抹了。
//
// contrast 取 48（八档灰）：屏幕上的抗锯齿边、投影都在它以下，码的黑白模块远在它以上。
const (
	scanSeedRatio = 0.25
	scanGrowRatio = 0.6
	scanContrast  = 48
)

// 救援趟：整帧双线性放大一档再数一遍。
//
// 为什么是 2 倍：gozxing 的 1:1:3:1:1 复核把每段长度跟 moduleSize/2 比，这套判据
// 默认「一个模块有好几个整数像素」。真机那颗 1.1cm 的发票码落在 4K/150% 上是
// 72 像素码身、33 模块，也就是 2.18 像素一个模块 —— 相邻模块的抗锯齿灰阶混成一档，
// 段长全在容差外。放大不增加任何信息，它做的是把「一个模块占 2.18 像素」变成
// 「占 4.36 像素」，于是整数舍入的相对影响摊薄一半，四道复核从掷硬币变回过得去。
//
// 为什么只有 2 这一档、不是一把梯子：真机实测（同一帧、同一颗码）整帧 1x 八格全 FAIL；
// 1x 按候选裁小框只在极少数对齐下解得出（81 档平移里 6 档，那是二值化块相位的骰子）；
// 2x 双线性整帧稳定解出（放大 251ms + 解码 157ms）；3x 反而全格挂 —— 放大后行距
// iSkip 变粗，且检测器把码估成 211 模块、按「太大」丢掉。所以 2 是量出来的一个点，
// 不是「越大越好」的第一档。
//
// scanRescueMaxPx 是给放大后的像素数设的闸：4K 帧放大到 2x 是 3300 万像素（33MB 灰度，
// 加二值化的临时拷贝一趟约 80MB）。再大的桌面（5K，或多屏并起来的超宽虚拟桌面）
// 宁可放弃救援，也不能让一次点按吃掉几百 MB。
const (
	scanRescueScale  = 2
	scanRescueMaxPx  = 40 << 20
	scanRescueEnable = true
)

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

// decodeQRs 先问 zxing-cpp（编进来才问），它一个都没捞到再走 gozxing 那条老路。
//
// 为什么留着老路：原生库要 cgo 才编得动，标签关着的构建里它根本不存在；开着标签时
// 万一某帧原生解不动，老路至少还是今天这个水平。
func decodeQRs(img *image.Gray) []qrHit {
	if zxingReady() {
		if hits := decodeQRsNative(img); len(hits) > 0 {
			return hits
		}
	}
	return decodeQRsGozxing(img)
}

// decodeQRsGozxing 把灰度图里解得动的二维码都解出来，最多 scanMaxPasses 个。
//
// 它只动副本：传进来的那张是抓屏的原图，调用方以后还要拿它做别的事。
//
// 极性只在第 0 轮两种都试。理由不是反色不重要，而是「屏幕上没有码」是这颗按钮
// 最常见的落点，每轮多试一极等于让那一次白等一倍的检测时间；捞到码之后沿用
// 捞到它的那一极 —— 一块屏幕上的码通常同一底色。
//
// 第一趟什么都没数到，才进救援趟（见 scanRescueScale 那段）。这一趟只在失败路径上花钱，
// 所以「最久三秒」那句对外承诺没动：屏幕上本来就没错的码时，多出来的是放大加四格解码。
func decodeQRsGozxing(img *image.Gray) []qrHit {
	deadline := time.Now().Add(scanBudget)
	hits := countQRs(img, deadline)
	if len(hits) > 0 || !scanRescueEnable || time.Now().After(deadline) {
		return hits
	}
	up := upscaleBilinear(img, scanRescueScale)
	if up == nil {
		return hits
	}
	for _, hit := range countQRs(up, deadline) {
		hits = append(hits, shrinkQRHit(hit, scanRescueScale))
	}
	return hits
}

// countQRs 是「一轮轮数出来」的那部分：解一个、抹一个、再解下一个。
// 拆出来是为了让救援趟能拿另一张图（放大过的那张）跑同一套规矩，而不是抄一份循环。
func countQRs(img *image.Gray, deadline time.Time) []qrHit {
	work := cloneGray(img)
	var hits []qrHit
	polarities := []bool{false, true}
	for pass := 0; pass < scanMaxPasses; pass++ {
		res, inverted := firstQR(work, polarities)
		if res == nil {
			break
		}
		hit := boxOf(res, work)
		if hit.text == "" || overlapsAny(hits, hit) {
			break // 抹过之后又捞出同一个框：再跑也只是烧 CPU
		}
		hits = append(hits, hit)
		polarities = []bool{inverted}
		mask(work, hit, backgroundGray(work, hit))
		if time.Now().After(deadline) {
			break
		}
	}
	return hits
}

// upscaleBilinear 把灰度图按「像素中心对齐」放大 k 倍；帧太大就交回 nil 表示不救。
//
// 为什么不用最近邻：最近邻只是把每个像素复制 k 份，模块之间的边界一条都没多出来 ——
// 真机上 3x 最近邻放大过的码身照样一格都没解出来。双线性在两个模块之间插出一段渐变，
// 量段长的那套复核才有「边界到底在哪」可量。
func upscaleBilinear(img *image.Gray, k int) *image.Gray {
	b := img.Bounds()
	if k < 2 || b.Dx()*b.Dy()*k*k > scanRescueMaxPx {
		return nil
	}
	out := image.NewGray(image.Rect(0, 0, b.Dx()*k, b.Dy()*k))
	at := func(x, y int) float64 {
		return float64(img.Pix[img.PixOffset(clampInt(x, b.Min.X, b.Max.X-1), clampInt(y, b.Min.Y, b.Max.Y-1))])
	}
	ob := out.Bounds()
	for oy := ob.Min.Y; oy < ob.Max.Y; oy++ {
		sy := (float64(oy-ob.Min.Y)+0.5)/float64(k) + float64(b.Min.Y) - 0.5
		y0 := int(math.Floor(sy))
		fy := sy - float64(y0)
		for ox := ob.Min.X; ox < ob.Max.X; ox++ {
			sx := (float64(ox-ob.Min.X)+0.5)/float64(k) + float64(b.Min.X) - 0.5
			x0 := int(math.Floor(sx))
			fx := sx - float64(x0)
			top := at(x0, y0)*(1-fx) + at(x0+1, y0)*fx
			bottom := at(x0, y0+1)*(1-fx) + at(x0+1, y0+1)*fx
			out.Pix[out.PixOffset(ox, oy)] = byte(top*(1-fy) + bottom*fy)
		}
	}
	return out
}

// shrinkQRHit 把放大图上的外接框换回原生坐标。除法会压掉一两个像素，
// 所以补一句「至少还有一格宽」：空框既抹不上也去不了重，等于把同一个码报两遍。
func shrinkQRHit(h qrHit, k int) qrHit {
	x0, y0 := h.x0/k, h.y0/k
	return qrHit{text: h.text, x0: x0, y0: y0, x1: max(h.x1/k, x0+1), y1: max(h.y1/k, y0+1)}
}

// firstQR 解一个码：按给定的极性顺序、每种极性再按「先不更用力、后更用力」试，
// 返回第一个捞到的结果和它是哪一极捞的。
//
// 不更用力排在前面不是为了省时间，是因为 TRY_HARDER 在满屏 4K 桌面上会反噬：
// 真机那张 3840×2160 的图里码就在中间，带这个 hint 的一趟报
// "module size is too different" 解不出来，去掉它 45ms 就解出来了 —— 检测器去追
// 界面上别的黑方块了。但小码只有带它才捞得到（TestDecodeQRsNeedsTryHarderForSmallCode），
// 所以两趟都留着，谁先成算谁。
func firstQR(img *image.Gray, polarities []bool) (*gozxing.Result, bool) {
	reader := qrcode.NewQRCodeReader()
	for _, inverted := range polarities {
		for _, harder := range []bool{false, true} {
			if res := decodeAt(reader, img, inverted, harder); res != nil {
				return res, inverted
			}
		}
	}
	return nil, false
}

// decodeAt 试一种「极性 × 是否更用力」的组合；解不出来就是 nil。
func decodeAt(reader gozxing.Reader, img *image.Gray, inverted, harder bool) *gozxing.Result {
	var src gozxing.LuminanceSource = gozxing.NewLuminanceSourceFromImage(img)
	if inverted {
		src = gozxing.NewInvertedLuminanceSource(src)
	}
	hints := map[gozxing.DecodeHintType]interface{}{
		gozxing.DecodeHintType_POSSIBLE_FORMATS: []gozxing.BarcodeFormat{gozxing.BarcodeFormat_QR_CODE},
	}
	if harder {
		hints[gozxing.DecodeHintType_TRY_HARDER] = true
	}
	// NewBinaryBitmap 会失败，而失败时位图是 nil，直接递给 Decode 就是 panic ——
	// 这个 panic 落在绑定方法里，前端只能收到「叫不动后端」那种笼统话，
	// 所以在这里就把它收成一次解不出来。
	bb, err := gozxing.NewBinaryBitmap(gozxing.NewHybridBinarizer(src))
	if err != nil {
		return nil
	}
	res, err := reader.Decode(bb, hints)
	if err != nil {
		return nil
	}
	return res
}

// boxOf 用结果里的定位点推外接框：先按定位点的最小外接矩形外扩一档当起点，
// 再往外推到「再推就全是背景」为止，最后夹进图里。
func boxOf(res *gozxing.Result, img *image.Gray) qrHit {
	pts := res.GetResultPoints()
	if len(pts) == 0 {
		return qrHit{}
	}
	x0, y0, x1, y1 := pts[0].GetX(), pts[0].GetY(), pts[0].GetX(), pts[0].GetY()
	for _, p := range pts[1:] {
		x0, y0 = min(x0, p.GetX()), min(y0, p.GetY())
		x1, y1 = max(x1, p.GetX()), max(y1, p.GetY())
	}
	b := img.Bounds()
	padX, padY := scanPad(x1-x0), scanPad(y1-y0)
	seed := qrHit{
		text: res.GetText(),
		x0:   clampInt(int(x0)-padX, b.Min.X, b.Max.X-1),
		y0:   clampInt(int(y0)-padY, b.Min.Y, b.Max.Y-1),
		x1:   clampInt(int(x1)+padX, b.Min.X+1, b.Max.X),
		y1:   clampInt(int(y1)+padY, b.Min.Y+1, b.Max.Y),
	}
	roomX, roomY := scanRoom(seed.x1-seed.x0), scanRoom(seed.y1-seed.y0)
	limit := qrHit{
		x0: clampInt(seed.x0-roomX, b.Min.X, b.Max.X),
		y0: clampInt(seed.y0-roomY, b.Min.Y, b.Max.Y),
		x1: clampInt(seed.x1+roomX, b.Min.X, b.Max.X),
		y1: clampInt(seed.y1+roomY, b.Min.Y, b.Max.Y),
	}
	return growToContrast(img, seed, limit, backgroundGray(img, seed))
}

// scanPad 是起点外扩（按定位点之间的跨度的一档）。
func scanPad(span float64) int { return max(int(span*scanSeedRatio), 8) }

// scanRoom 是往外推的最远距离（按起点框自身边长的一档）。
func scanRoom(span int) int { return int(float64(span) * scanGrowRatio) }

// growToContrast 四条边各自往外推，直到那一圈带子里再没有一个「不像背景」的像素。
// 码与码之间那道留白（规范要求的 quiet zone）正是它停下来的地方。
func growToContrast(img *image.Gray, box, limit qrHit, bg byte) qrHit {
	step := max(max(box.x1-box.x0, box.y1-box.y0)/16, 2)
	for {
		next := box
		if y := max(box.y0-step, limit.y0); hasContrast(img, box.x0, y, box.x1, box.y0, bg) {
			next.y0 = y
		}
		if y := min(box.y1+step, limit.y1); hasContrast(img, box.x0, box.y1, box.x1, y, bg) {
			next.y1 = y
		}
		// 左右两条带子只量框外侧那一窄条：把范围一路拉到对边就等于把框里的码
		// 又数了一遍，于是每一轮都「还有对比」，框一直顶到上限，把邻居抹掉。
		if x := max(box.x0-step, limit.x0); hasContrast(img, x, box.y0, box.x0, box.y1, bg) {
			next.x0 = x
		}
		if x := min(box.x1+step, limit.x1); hasContrast(img, box.x1, box.y0, x, box.y1, bg) {
			next.x1 = x
		}
		if next == box {
			return box
		}
		box = next
	}
}

// hasContrast 看这条带子里有没有一个像素离背景色够远。
func hasContrast(img *image.Gray, x0, y0, x1, y1 int, bg byte) bool {
	b := img.Bounds()
	x0, y0 = clampInt(x0, b.Min.X, b.Max.X), clampInt(y0, b.Min.Y, b.Max.Y)
	x1, y1 = clampInt(x1, b.Min.X, b.Max.X), clampInt(y1, b.Min.Y, b.Max.Y)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if absDiff(int(img.Pix[img.PixOffset(x, y)]), int(bg)) > scanContrast {
				return true
			}
		}
	}
	return false
}

// backgroundGray 取框外一圈的均值当背景色。
//
// 抹掉一个码用的是它**外面**那个颜色，不是白色：正常码抹成白当然没问题，
// 但深色主题那种「白模块压在深底上」的码抹成白等于给它又添了一大块码身，下一轮照旧解出来。
func backgroundGray(img *image.Gray, box qrHit) byte {
	b := img.Bounds()
	pad := max((box.x1-box.x0)/8, 4)
	x0 := clampInt(box.x0-pad, b.Min.X, b.Max.X)
	y0 := clampInt(box.y0-pad, b.Min.Y, b.Max.Y)
	x1 := clampInt(box.x1+pad, b.Min.X, b.Max.X)
	y1 := clampInt(box.y1+pad, b.Min.Y, b.Max.Y)
	var sum, n uint64
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if x >= box.x0 && x < box.x1 && y >= box.y0 && y < box.y1 {
				continue // 框里那些正是码自己的像素，不算背景
			}
			// 每四个像素抽一个：这是一圈均值，不是逐像素判定，抽稀够用。
			if (x+y)&3 != 0 {
				continue
			}
			sum += uint64(img.Pix[img.PixOffset(x, y)])
			n++
		}
	}
	if n == 0 {
		return 255
	}
	return byte(sum / n)
}

// mask 把整个框填成背景色：下一轮就再也看不见这个码了。
func mask(img *image.Gray, hit qrHit, value byte) {
	for y := hit.y0; y < hit.y1; y++ {
		for x := hit.x0; x < hit.x1; x++ {
			img.Pix[img.PixOffset(x, y)] = value
		}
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

func cloneGray(img *image.Gray) *image.Gray {
	out := image.NewGray(img.Bounds())
	copy(out.Pix, img.Pix)
	out.Stride = img.Stride
	return out
}

func absDiff(a, b int) int {
	if a < b {
		return b - a
	}
	return a - b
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
