package main

import (
	"fmt"
	"image"
	"testing"
)

// 测试自带的极简 QR 编码器：只认字节模式 + 纠错等级 L + 版本 1–6 + 固定掩码 0。
//
// 为什么自己写而不借库、也不调 zxing-cpp 的写码口：那个口要求把库重新配成
// -DZXING_WRITERS=OLD，实测 release exe 因此从 14,151,680 涨到 14,567,936 字节 ——
// 顺带把 Aztec、DataMatrix、PDF417、一维码整套编码器都链了进来。产品里只有「读」，
// 没有「写」，这点活儿留在测试文件里最划算；画错了就直接解不出来，测的还是同一件事。

// qrVersion 是一颗码的骨架：数据码字数、每块纠错码字数、分块数、定位图形中心坐标。
type qrVersion struct {
	dataCW int
	ecCW   int
	blocks int
	align  []int
}

// 版本 1–6 在 ECC L 下的参数（ISO/IEC 18004 表 1），分块都是等长的，省掉不等长的麻烦。
var qrVersions = [...]qrVersion{
	{19, 7, 1, nil},
	{34, 10, 1, []int{6, 18}},
	{55, 15, 1, []int{6, 22}},
	{80, 20, 1, []int{6, 26}},
	{108, 26, 1, []int{6, 30}},
	{136, 18, 2, []int{6, 34}},
}

const (
	qrECCLevelL = 0b01 // format info 里那两位：L=01、M=00、Q=11、H=10
	qrECCMask   = 0    // 固定掩码：解码头看 format info 认掩码，不必挑惩罚分最低的那个
)

// qrGrid 是一颗还没放大的码：mod 是黑格，fn 标出功能图形（数据位不落在这上面）。
type qrGrid struct {
	n   int
	mod []bool
	fn  []bool
}

func (g *qrGrid) at(x, y int) bool { return g.mod[y*g.n+x] }

func (g *qrGrid) set(x, y int, dark bool) {
	g.mod[y*g.n+x] = dark
	g.fn[y*g.n+x] = true
}

func (g *qrGrid) mark(x, y int) { g.fn[y*g.n+x] = true }

// qrBuild 造出矩阵，顺带报模块数。
func qrBuild(text string) (*qrGrid, int, error) {
	need := 4 + 8 + 8*len(text) // 模式 4 位 + 字节数 8 位（版本 1–9）+ 正文
	vi := -1
	for i, v := range qrVersions {
		if need <= v.dataCW*8 {
			vi = i
			break
		}
	}
	if vi < 0 {
		return nil, 0, fmt.Errorf("内容 %d 字节，版本 6 的 ECC L 也装不下", len(text))
	}
	v := qrVersions[vi]
	n := 4*(vi+1) + 17
	g := &qrGrid{n: n, mod: make([]bool, n*n), fn: make([]bool, n*n)}
	g.drawFunction(v.align)
	g.placeData(qrCodewords(text, v))
	g.applyMask(qrECCMask)
	g.drawFormat()
	return g, n, nil
}

// drawFunction 画定时线 → 三个定位图形 → 校正图形，再把 format 区圈起来。
// 顺序要紧：定位图形要盖在定时线之上（第 6 行/列两头都归它），校正图形再盖住空地。
func (g *qrGrid) drawFunction(align []int) {
	n := g.n
	for i := 0; i < n; i++ {
		g.set(6, i, i%2 == 0)
		g.set(i, 6, i%2 == 0)
	}
	for _, c := range [3][2]int{{3, 3}, {n - 4, 3}, {3, n - 4}} {
		g.drawFinder(c[0], c[1])
	}
	last := len(align) - 1
	for i, ax := range align {
		for j, ay := range align {
			if (i == 0 && j == 0) || (i == 0 && j == last) || (i == last && j == 0) {
				continue // 这三处是定位图形的位置，规范里版本 2 也只有一个校正图形
			}
			g.drawAlign(ax, ay)
		}
	}
	// format info 占的那两条带子（外加那个恒黑的暗模块）：数据位不许落进来。
	for i := 0; i < 9; i++ {
		g.mark(8, i)
		g.mark(i, 8)
	}
	g.mark(8, n-8)
	for i := 0; i < 8; i++ {
		g.mark(8, n-1-i)
	}
	for i := 0; i < 8; i++ {
		g.mark(n-1-i, 8) // 拷贝二的 8 格在 y=8 这一行，x=n-9 那格是数据位
	}
}

// drawFinder 以 (cx,cy) 为中心画 7×7 定位图形，外圈再留一格宽的隔离带。
func (g *qrGrid) drawFinder(cx, cy int) {
	for dy := -4; dy <= 4; dy++ {
		for dx := -4; dx <= 4; dx++ {
			x, y := cx+dx, cy+dy
			if x < 0 || y < 0 || x >= g.n || y >= g.n {
				continue
			}
			dist := max(abs(dx), abs(dy))
			g.set(x, y, dist != 2 && dist != 4)
		}
	}
}

func (g *qrGrid) drawAlign(cx, cy int) {
	for dy := -2; dy <= 2; dy++ {
		for dx := -2; dx <= 2; dx++ {
			dist := max(abs(dx), abs(dy))
			g.set(cx+dx, cy+dy, dist != 1)
		}
	}
}

// placeData 按「两列一组、蛇形上下」铺码字。跳过功能图形时不消耗比特，
// 铺不满的那些格子留 0 —— 它们是不进码字的余位，掩码照盖。
func (g *qrGrid) placeData(cw []byte) {
	bit := 0
	total := len(cw) * 8
	for right := g.n - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5 // 定时线那一列整列跳过
		}
		for vert := 0; vert < g.n; vert++ {
			for j := 0; j < 2; j++ {
				x := right - j
				upward := ((right + 1) & 2) == 0
				y := vert
				if upward {
					y = g.n - 1 - vert
				}
				if g.fn[y*g.n+x] || bit >= total {
					continue
				}
				g.mod[y*g.n+x] = cw[bit>>3]&(1<<(7-bit&7)) != 0
				bit++
			}
		}
	}
}

func (g *qrGrid) applyMask(mask int) {
	for y := 0; y < g.n; y++ {
		for x := 0; x < g.n; x++ {
			if g.fn[y*g.n+x] {
				continue
			}
			if (x+y)%2 == 0 {
				g.mod[y*g.n+x] = !g.mod[y*g.n+x]
			}
		}
	}
}

// drawFormat 写两份 format info：15 位 = 5 位数据（等级+掩码）+ 10 位 BCH，再整体 XOR 掩码。
func (g *qrGrid) drawFormat() {
	data := qrECCLevelL<<3 | qrECCMask
	rem := data
	for i := 0; i < 10; i++ {
		rem = (rem << 1) ^ ((rem >> 9) * 0x537)
	}
	bits := (data<<10 | rem) ^ 0x5412
	bit := func(i int) bool { return bits&(1<<i) != 0 }
	n := g.n
	for i := 0; i <= 5; i++ {
		g.set(8, i, bit(i))
	}
	g.set(8, 7, bit(6))
	g.set(8, 8, bit(7))
	g.set(7, 8, bit(8))
	for i := 9; i < 15; i++ {
		g.set(14-i, 8, bit(i))
	}
	for i := 0; i < 8; i++ {
		g.set(n-1-i, 8, bit(i))
	}
	for i := 8; i < 15; i++ {
		g.set(8, n-15+i, bit(i))
	}
	g.set(8, n-8, true)
}

// qrCodewords 排数据码字并按块补纠错码字，最后交织成铺设用的那一串。
func qrCodewords(text string, v qrVersion) []byte {
	bits := make([]bool, 0, v.dataCW*8)
	put := func(val, width int) {
		for i := width - 1; i >= 0; i-- {
			bits = append(bits, val&(1<<i) != 0)
		}
	}
	put(4, 4) // 0100：字节模式
	put(len(text), 8)
	for i := 0; i < len(text); i++ {
		put(int(text[i]), 8)
	}
	capBits := v.dataCW * 8
	for i := 0; i < 4 && len(bits) < capBits; i++ {
		put(0, 1) // 结束符
	}
	for len(bits)%8 != 0 {
		put(0, 1) // 补齐到整字节
	}
	data := make([]byte, 0, v.dataCW)
	for i := 0; i+8 <= len(bits); i += 8 {
		var b byte
		for j := 0; j < 8; j++ {
			if bits[i+j] {
				b |= 1 << (7 - j)
			}
		}
		data = append(data, b)
	}
	for pad := 0; len(data) < v.dataCW; pad++ {
		// 填充字节从 0xEC 起交替，看的是「已经补了几个」而不是数据长度奇偶。
		if pad%2 == 0 {
			data = append(data, 0xEC)
		} else {
			data = append(data, 0x11)
		}
	}

	gen := qrGenPoly(v.ecCW)
	blocks := make([][]byte, v.blocks)
	eccs := make([][]byte, v.blocks)
	per := v.dataCW / v.blocks
	for i := 0; i < v.blocks; i++ {
		blocks[i] = data[i*per : (i+1)*per]
		eccs[i] = qrRemainder(blocks[i], gen)
	}
	out := make([]byte, 0, v.dataCW+v.blocks*v.ecCW)
	for i := 0; i < per; i++ {
		for _, b := range blocks {
			out = append(out, b[i])
		}
	}
	for i := 0; i < v.ecCW; i++ {
		for _, e := range eccs {
			out = append(out, e[i])
		}
	}
	return out
}

var (
	qrExp [512]byte
	qrLog [256]byte
)

func init() {
	x := 1
	for i := 0; i < 255; i++ {
		qrExp[i] = byte(x)
		qrLog[x] = byte(i)
		x <<= 1
		if x&0x100 != 0 {
			x ^= 0x11D // GF(256) 本原多项式
		}
	}
	for i := 255; i < 512; i++ {
		qrExp[i] = qrExp[i-255]
	}
}

func qrMul(a, b byte) byte {
	if a == 0 || b == 0 {
		return 0
	}
	return qrExp[int(qrLog[a])+int(qrLog[b])]
}

// qrGenPoly 是 (x-α^0)(x-α^1)..(x-α^(degree-1))，返回去掉首 1 之后的 degree 个系数，
// 下标 0 是 x^(degree-1) 的系数、最后一格是常数项（除法的滚动窗口就按这个顺序吃）。
func qrGenPoly(degree int) []byte {
	res := make([]byte, degree)
	res[degree-1] = 1 // 从单项式 x^0 起步，每乘一次升一度
	xp := byte(1)
	for i := 0; i < degree; i++ {
		for j := 0; j < degree; j++ {
			res[j] = qrMul(res[j], xp)
			if j+1 < degree {
				res[j] ^= res[j+1]
			}
		}
		xp = qrMul(xp, 2)
	}
	return res
}

func qrRemainder(data, gen []byte) []byte {
	res := make([]byte, len(gen))
	for _, b := range data {
		f := b ^ res[0]
		copy(res, res[1:])
		res[len(res)-1] = 0
		for i := range res {
			res[i] ^= qrMul(gen[i], f)
		}
	}
	return res
}

// qrEval 按 Horner 在 GF(256) 上求多项式的值，poly[0] 是最高次。
func qrEval(poly []byte, x byte) byte {
	var y byte
	for _, c := range poly {
		y = qrMul(y, x) ^ c
	}
	return y
}

// 生成多项式的定义就是「α^0..α^(degree-1) 全是它的根」。拿这条验比抄一张系数表可靠：
// 上次把数组从错误的一端加长，系数表看不出来，解出来的码却一颗都不认。
func TestQRGenPolyHasExpectedRoots(t *testing.T) {
	for _, degree := range []int{1, 2, 7, 10, 18, 26} {
		poly := append([]byte{1}, qrGenPoly(degree)...)
		for i := 0; i < degree; i++ {
			if got := qrEval(poly, qrExp[i]); got != 0 {
				t.Errorf("%d 次生成多项式在 α^%d 处是 %d，想要 0", degree, i, got)
				break
			}
		}
	}
}

// qrGray 把矩阵画成灰度图：每模块 side 像素，四周留规范要求的 4 格静区。
func qrGray(t *testing.T, text string, side int) (*image.Gray, int) {
	t.Helper()
	g, n, err := qrBuild(text)
	if err != nil {
		t.Fatalf("造码失败 %q: %v", text, err)
	}
	img, _ := qrDraw(g, n, max(side, 1))
	return img, n
}

// grayQR 是「画进 size×size 的方框里」那一档：尺寸是约数，测试要量位置就自己量。
func grayQR(t *testing.T, content string, size int) *image.Gray {
	t.Helper()
	g, n, err := qrBuild(content)
	if err != nil {
		t.Fatalf("造码失败 %q: %v", content, err)
	}
	img, _ := qrDraw(g, n, max(size/(n+2*zxQuietZone), 1))
	return img
}

func qrDraw(g *qrGrid, n, side int) (*image.Gray, int) {
	full := n + 2*zxQuietZone
	img := image.NewGray(image.Rect(0, 0, full*side, full*side))
	for y := range img.Pix {
		img.Pix[y] = 255
	}
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if !g.at(x, y) {
				continue
			}
			for dy := 0; dy < side; dy++ {
				for dx := 0; dx < side; dx++ {
					img.Pix[img.PixOffset((x+zxQuietZone)*side+dx, (y+zxQuietZone)*side+dy)] = 0
				}
			}
		}
	}
	return img, full
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// TestQREncoderMatchesSpec 钉的是版本选择：模块数来自 ISO 18004 的表，不是实现的输出。
// 字节模式在 ECC L 下的容量是 v1=17、v2=32、v3=53、v4=78、v5=106、v6=134 字符。
func TestQREncoderMatchesSpec(t *testing.T) {
	for _, c := range []struct {
		text string
		n    int
	}{
		{"https://example.com", 25},                 // 19 字节 → 版本 2（v1 只装 17）
		{"https://example.com/a", 25},               // 21 字节 → 版本 2
		{"https://dark.example", 25},                // 20 字节 → 版本 2
		{"01234567890123456789012345678901234", 29}, // 35 字节 → 版本 3（v2 只装 32）
		{zxTestText, 37},                            // 79 字节 → 版本 5
	} {
		_, n, err := qrBuild(c.text)
		if err != nil {
			t.Errorf("%q: %v", c.text, err)
			continue
		}
		if n != c.n {
			t.Errorf("%q 排成 %d 模块，想要 %d", c.text, n, c.n)
		}
	}
}

// 功能图形圈走的格子必须不多不少：多圈一格，蛇形铺到最后就少一个比特，纠错整串错位；
// 少圈一格，数据位直接踩到 format 上。剩下的空格 = 码字数 × 8 + 余位，
// 余位（ISO 18004 表 7）恒 0 但照样进掩码，版本 1 没有、版本 2–6 各 7 位。
var qrRemBits = [...]int{0, 7, 7, 7, 7, 7}

func TestQREncoderModuleBudget(t *testing.T) {
	for vi, v := range qrVersions {
		n := 4*(vi+1) + 17
		g := &qrGrid{n: n, mod: make([]bool, n*n), fn: make([]bool, n*n)}
		g.drawFunction(v.align)
		free := 0
		for _, f := range g.fn {
			if !f {
				free++
			}
		}
		if want := (v.dataCW+v.blocks*v.ecCW)*8 + qrRemBits[vi]; free != want {
			t.Errorf("版本 %d 留出 %d 个数据格，码字加余位要 %d 个", vi+1, free, want)
		}
	}
}

// 骨架逐个点验：定位图形、定时线、暗模块、校正图形。错一个解码头就当噪声。
func TestQREncoderFunctionPatterns(t *testing.T) {
	g, n, err := qrBuild(zxTestText)
	if err != nil {
		t.Fatalf("造码失败: %v", err)
	}
	// 左上 7×7：外环黑、第二环白、中心 3×3 黑。
	for y := 0; y < 7; y++ {
		for x := 0; x < 7; x++ {
			dist := max(abs(x-3), abs(y-3))
			if got, want := g.at(x, y), dist != 2; got != want {
				t.Fatalf("定位图形 (%d,%d) 是 %v，想要 %v", x, y, got, want)
			}
		}
	}
	// 隔离带：第 7 行/列贴着一圈白。
	for i := 0; i < 8; i++ {
		if g.at(7, i) || g.at(i, 7) {
			t.Fatalf("隔离带第 %d 格是黑的", i)
		}
	}
	// 定时线：第 6 行/列在两个定位图形之间交替，起点 (8,6) 是黑的。
	for i := 8; i < n-8; i++ {
		if got, want := g.at(i, 6), i%2 == 0; got != want {
			t.Fatalf("横向定时 (%d,6) 是 %v，想要 %v", i, got, want)
		}
		if got, want := g.at(6, i), i%2 == 0; got != want {
			t.Fatalf("纵向定时 (6,%d) 是 %v，想要 %v", i, got, want)
		}
	}
	// 暗模块。
	if !g.at(8, n-8) {
		t.Error("(8,n-8) 那个恒黑的暗模块是白的")
	}
	// 版本 2–6 只有一个校正图形：中心 (n-7,n-7)。落在定位图形上的那三格按规范跳过，
	// 而 (6,n-7)/(n-7,6) 这两格归定时线（上面已经逐格验过）。
	a := n - 7
	if !g.at(a, a) || g.at(a+1, a) || g.at(a, a+1) || !g.at(a-2, a-2) || !g.at(a+2, a+2) {
		t.Errorf("校正图形中心 %v 不该是「中心黑、四邻白、外环黑」", [2]int{a, a})
	}
}

// format info 的两份拷贝必须自洽：解码头靠 BCH 校验它，抄不一致就等于没写。
func TestQREncoderFormatInfoCopiesAgree(t *testing.T) {
	g, n, err := qrBuild(zxTestText)
	if err != nil {
		t.Fatalf("造码失败: %v", err)
	}
	first := []pt{{8, 0}, {8, 1}, {8, 2}, {8, 3}, {8, 4}, {8, 5}, {8, 7}, {8, 8}, {7, 8}, {5, 8}, {4, 8}, {3, 8}, {2, 8}, {1, 8}, {0, 8}}
	second := make([]pt, 15)
	for i := 0; i < 8; i++ {
		second[i] = pt{n - 1 - i, 8}
	}
	for i := 8; i < 15; i++ {
		second[i] = pt{8, n - 15 + i}
	}
	// 按位还原成 15 位值：second[i] 放的是 bit(i)。
	val := func(p []pt) int {
		var v int
		for i, c := range p {
			if g.at(c.x, c.y) {
				v |= 1 << i
			}
		}
		return v
	}
	firstVal, secondVal := val(first), val(second)
	if firstVal != secondVal {
		t.Fatalf("format 两份拷贝不一样：%015b vs %015b", firstVal, secondVal)
	}
	// 写进去之前整体 XOR 过 0x5412（规范要求，防全白全黑），读回来先解掉这层。
	raw := firstVal ^ 0x5412
	if got := raw >> 10; got != qrECCLevelL<<3|qrECCMask {
		t.Errorf("format 数据位是 %05b，想要 %05b（L+掩码0）", got, qrECCLevelL<<3|qrECCMask)
	}
	// 低 10 位是 BCH 余数：解码头对不上就连码一起丢，那是「扫不到」最直接的原因之一。
	rem := raw >> 10
	for i := 0; i < 10; i++ {
		rem = (rem << 1) ^ ((rem >> 9) * 0x537)
	}
	if rem&0x3FF != raw&0x3FF {
		t.Errorf("format 校验位是 %010b，按 0x537 重算是 %010b", raw&0x3FF, rem&0x3FF)
	}
}

type pt struct{ x, y int }
