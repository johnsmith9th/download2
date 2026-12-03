//go:build zxingcpp && cgo

package zxingscan

/*
#cgo CFLAGS: -I${SRCDIR}/../../external/zxing-cpp/core/src -I${SRCDIR}/../../external/zxing-build/core
// Shim 是 C，链接驱动不会自动带上 C++ 运行时，所以 -lstdc++ 得自己写；写成 -l:libstdc++.a
// 和 -l:libwinpthread.a 是要绕开 MinGW 默认那套 dll.a —— 那样就得随带 libstdc++-6.dll。
#cgo LDFLAGS: -L${SRCDIR}/../../external/zxing-build/core -lZXing -l:libstdc++.a -lm -l:libwinpthread.a

#include <stdlib.h>
#include "ZXingC.h"

typedef struct {
	char* text;
	int textLen;
	int x0, y0, x1, y1;
} ZxBridgeHit;

static void zxBridgeBox(ZXing_Position p, int w, int h, ZxBridgeHit* out)
{
	int xs[4] = { p.topLeft.x, p.topRight.x, p.bottomRight.x, p.bottomLeft.x };
	int ys[4] = { p.topLeft.y, p.topRight.y, p.bottomRight.y, p.bottomLeft.y };
	out->x0 = out->y0 = 1 << 30;
	out->x1 = out->y1 = -(1 << 30);
	for (int i = 0; i < 4; i++) {
		if (xs[i] < out->x0) out->x0 = xs[i];
		if (xs[i] > out->x1) out->x1 = xs[i] + 1;
		if (ys[i] < out->y0) out->y0 = ys[i];
		if (ys[i] > out->y1) out->y1 = ys[i] + 1;
	}
	if (out->x1 > w) out->x1 = w;
	if (out->y1 > h) out->y1 = h;
}

// Returns the number of hits, or -1 when the image or the options could not be built.
static int zxBridgeReadLum(const uint8_t* data, int dataLen, int w, int h, int rowStride,
						   int maxHits, int denoise, ZxBridgeHit* out)
{
	ZXing_ImageView* iv = ZXing_ImageView_new_checked(data, dataLen, w, h, ZXing_ImageFormat_Lum, rowStride, 1);
	if (iv == NULL) return -1;
	ZXing_ReaderOptions* o = ZXing_ReaderOptions_new();
	if (o == NULL) {
		ZXing_ImageView_delete(iv);
		return -1;
	}
	ZXing_BarcodeFormat qr = ZXing_BarcodeFormat_QRCode;
	ZXing_ReaderOptions_setFormats(o, &qr, 1);
	ZXing_ReaderOptions_setTryHarder(o, true);
	ZXing_ReaderOptions_setTryRotate(o, true);
	ZXing_ReaderOptions_setTryInvert(o, true);
	ZXing_ReaderOptions_setTryDownscale(o, true);
	ZXing_ReaderOptions_setTryDenoise(o, denoise ? true : false);
	ZXing_ReaderOptions_setBinarizer(o, ZXing_Binarizer_LocalAverage);
	ZXing_ReaderOptions_setTextMode(o, ZXing_TextMode_Plain);
	ZXing_ReaderOptions_setMaxNumberOfSymbols(o, maxHits);

	ZXing_Barcodes* bs = ZXing_ReadBarcodes(iv, o);
	int n = 0;
	if (bs != NULL) {
		for (int i = 0; i < ZXing_Barcodes_size(bs) && n < maxHits; i++) {
			const ZXing_Barcode* b = ZXing_Barcodes_at(bs, i);
			if (b == NULL || !ZXing_Barcode_isValid(b)) continue;
			int len = 0;
			uint8_t* bytes = ZXing_Barcode_bytes(b, &len);
			if (bytes == NULL || len <= 0) continue;
			out[n].text = (char*)bytes;
			out[n].textLen = len;
			zxBridgeBox(ZXing_Barcode_position(b), w, h, &out[n]);
			n++;
		}
		ZXing_Barcodes_delete(bs);
	}
	ZXing_ReaderOptions_delete(o);
	ZXing_ImageView_delete(iv);
	return n;
}
*/
import "C"

import (
	"fmt"
	"image"
	"unsafe"
)

// Available 报告这个二进制是不是真链接上了 zxing-cpp。
func Available() bool { return true }

// Version 是链进来的 zxing-cpp 版本号，只进日志。
func Version() string { return C.GoString(C.ZXing_Version()) }

// Read 解一张灰度图里的二维码。整帧只走一次原生调用，Go 的像素指针不出这次调用。
func Read(img *image.Gray, opts Options) ([]Hit, error) {
	if img == nil || opts.MaxHits <= 0 {
		return nil, nil
	}
	b := img.Bounds()
	pix := Gray(img)
	if len(pix) == 0 {
		return nil, nil
	}
	out := make([]C.ZxBridgeHit, opts.MaxHits)
	n := C.zxBridgeReadLum(
		(*C.uint8_t)(unsafe.Pointer(&pix[0])), C.int(len(pix)),
		C.int(b.Dx()), C.int(b.Dy()), C.int(img.Stride),
		C.int(opts.MaxHits), boolInt(opts.Denoise), &out[0],
	)
	if n < 0 {
		return nil, fmt.Errorf("zxingscan: 建图失败 %s", lastError())
	}
	hits := make([]Hit, 0, int(n))
	for i := range out[:int(n)] {
		h := &out[i]
		hits = append(hits, Hit{
			Text: C.GoStringN(h.text, h.textLen),
			X0:   int(h.x0), Y0: int(h.y0), X1: int(h.x1), Y1: int(h.y1),
		})
		C.ZXing_free(unsafe.Pointer(h.text))
		h.text = nil
	}
	return hits, nil
}

func lastError() string {
	msg := C.ZXing_LastErrorMsg()
	if msg == nil {
		return "(无错误信息)"
	}
	defer C.ZXing_free(unsafe.Pointer(msg))
	return C.GoString(msg)
}

func boolInt(v bool) C.int {
	if v {
		return 1
	}
	return 0
}
