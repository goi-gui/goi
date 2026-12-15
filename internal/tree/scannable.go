package tree

import (
	"github.com/goi-gui/goi/internal/barcode"
	"github.com/goi-gui/goi/internal/qr"
)

var qrErrorCorrectionValues = []string{"low", "medium", "quartile", "high"}

// QRCode draws a scannable QR Code (byte mode, UTF-8 via ECI when needed) in
// its box. Data is encoded in versions 1-10, which hold up to 271 bytes at low
// error correction. ErrorCorrection picks low, medium, quartile or high.
// Foreground overrides the module colour; zero draws black. The quiet zone is
// part of the square code centred in the box.
type QRCode struct {
	Component
	Data            Prop[string]
	Foreground      Prop[uint32]
	ErrorCorrection Prop[string]

	cacheData string
	cacheEC   string
	cache     [][]bool
	cacheErr  error
	cached    bool
}

// Kind implements Node.
func (*QRCode) Kind() string { return "QRCode" }

func (q *QRCode) namedProps() []NamedProp {
	return append(q.propsExcept("QRCode", "data", "foreground", "errorCorrection"),
		StringProp(&q.NodeBase, "data", &q.Data),
		ColorProp(&q.NodeBase, "foreground", DirtyPaint, &q.Foreground),
		EnumProp(&q.NodeBase, "errorCorrection", DirtyPaint, &q.ErrorCorrection, qrErrorCorrectionValues),
	)
}

// Matrix returns the encoded QR modules, caching the result until data or the
// error correction setting changes. It returns qr.ErrTooLong when the payload
// does not fit versions 1-10.
func (q *QRCode) Matrix() ([][]bool, error) {
	if q == nil {
		return nil, qr.ErrTooLong
	}
	data, ec := q.Data.Get(), q.ErrorCorrection.Get()
	if q.cached && q.cacheData == data && q.cacheEC == ec {
		return q.cache, q.cacheErr
	}
	m, err := qr.Encode([]byte(data), qr.ParseLevel(ec))
	q.cacheData, q.cacheEC, q.cache, q.cacheErr, q.cached = data, ec, m, err, true
	return m, err
}

// Barcode draws a Code 128 barcode of printable ASCII data in its box. Foreground
// overrides the bar colour; zero draws black. The 10-module quiet zones are
// included in the module layout.
type Barcode struct {
	Component
	Data       Prop[string]
	Foreground Prop[uint32]

	cacheData string
	cache     []bool
	cacheErr  error
	cached    bool
}

// Kind implements Node.
func (*Barcode) Kind() string { return "Barcode" }

func (b *Barcode) namedProps() []NamedProp {
	return append(b.propsExcept("Barcode", "data", "foreground"),
		StringProp(&b.NodeBase, "data", &b.Data),
		ColorProp(&b.NodeBase, "foreground", DirtyPaint, &b.Foreground),
	)
}

// Matrix returns the Code 128 module row, caching the encoding until data
// changes so repeated paints do not re-encode the barcode.
func (b *Barcode) Matrix() ([]bool, error) {
	if b == nil {
		return nil, barcode.ErrUnsupported
	}
	data := b.Data.Get()
	if b.cached && b.cacheData == data {
		return b.cache, b.cacheErr
	}
	m, err := barcode.Modules(data)
	b.cacheData, b.cache, b.cacheErr, b.cached = data, m, err, true
	return m, err
}

func newQRCode() *QRCode {
	return &QRCode{
		Component:       newComponent(),
		Data:            newProp(nil, "data", DirtyPaint, ""),
		Foreground:      newProp(nil, "foreground", DirtyPaint, uint32(0)),
		ErrorCorrection: newProp(nil, "errorCorrection", DirtyPaint, "medium"),
	}
}

func newBarcode() *Barcode {
	return &Barcode{
		Component:  newComponent(),
		Data:       newProp(nil, "data", DirtyPaint, ""),
		Foreground: newProp(nil, "foreground", DirtyPaint, uint32(0)),
	}
}
