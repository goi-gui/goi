// Package barcode encodes Code 128 symbols for goi's Barcode element.
package barcode

import "errors"

// ErrUnsupported is returned for empty data or characters outside printable
// ASCII (32-126).
var ErrUnsupported = errors.New("barcode: data must be printable ASCII")

// patterns lists the 107 Code 128 symbol patterns (0-105 plus the stop symbol
// 106). Each digit is a bar or space width in modules, starting with a bar.
var patterns = [107]string{
	"212222", "222122", "222221", "121223", "121322", "131222", "122213", "122312", "132212", "221213",
	"221312", "231212", "112232", "122132", "122231", "113222", "123122", "123221", "223211", "221132",
	"221231", "213212", "223112", "312131", "311222", "321122", "321221", "312212", "322112", "322211",
	"212123", "212321", "232121", "111323", "131123", "131321", "112313", "132113", "132311", "211313",
	"231113", "231311", "112133", "112331", "132131", "113123", "113321", "133121", "313121", "211331",
	"231131", "213113", "213311", "213131", "311123", "311321", "331121", "312113", "312311", "332111",
	"314111", "221411", "431111", "111224", "111422", "121124", "121421", "141122", "141221", "112214",
	"112412", "122114", "122411", "142112", "142211", "241211", "221114", "413111", "241112", "134111",
	"111242", "121142", "121241", "114212", "124112", "124211", "411212", "421112", "421211", "212141",
	"214121", "412121", "111143", "111341", "131141", "114113", "114311", "411113", "411311", "113141",
	"114131", "311141", "411131", "211412", "211214", "211232", "2331112",
}

// Modules encodes data as Code 128 modules, including the 10-module quiet zone
// on each side. True is a dark module.
func Modules(data string) ([]bool, error) {
	if data == "" {
		return nil, ErrUnsupported
	}
	raw := []byte(data)
	allDigits := true
	for _, b := range raw {
		if b < 32 || b > 126 {
			return nil, ErrUnsupported
		}
		if b < '0' || b > '9' {
			allDigits = false
		}
	}
	var symbols []int
	if allDigits && len(raw) >= 2 && len(raw)%2 == 0 {
		// Code C packs two digits per symbol.
		symbols = append(symbols, 105)
		for i := 0; i < len(raw); i += 2 {
			symbols = append(symbols, int(raw[i]-'0')*10+int(raw[i+1]-'0'))
		}
	} else {
		// Code B covers every printable ASCII character.
		symbols = append(symbols, 104)
		for _, b := range raw {
			symbols = append(symbols, int(b)-32)
		}
	}
	checksum := symbols[0]
	for i := 1; i < len(symbols); i++ {
		checksum += symbols[i] * i
	}
	checksum %= 103
	symbols = append(symbols, checksum, 106)

	out := make([]bool, 0, 20+len(symbols)*11+2)
	for i := 0; i < 10; i++ {
		out = append(out, false)
	}
	for _, sym := range symbols {
		pat := patterns[sym]
		for e := 0; e < len(pat); e++ {
			width := int(pat[e] - '0')
			dark := e%2 == 0
			for k := 0; k < width; k++ {
				out = append(out, dark)
			}
		}
	}
	for i := 0; i < 10; i++ {
		out = append(out, false)
	}
	return out, nil
}
