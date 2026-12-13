package seal

import (
	"archive/zip"
	"errors"
	"fmt"
)

// ErrZIPLimit returneras av VerifyZIP när ZIP-arkivet överskrider en gräns i
// ZIPLimits. Arkivet verifieras då inte alls.
var ErrZIPLimit = errors.New("ZIP-arkivet överskrider en säkerhetsgräns")

// ZIPLimits skyddar mot skadliga ZIP-arkiv (t.ex. zip-bomber) som annars kan
// få verifieringen att arbeta mycket länge. Gränserna kontrolleras mot
// ZIP-katalogen innan något packas upp. archive/zip läser aldrig mer än den
// storlek katalogen anger för en post.
type ZIPLimits struct {
	// MaxEntries är högsta antalet poster (filer och mappar).
	MaxEntries int
	// MaxTotalSize är högsta sammanlagda okomprimerade storlek i byte.
	MaxTotalSize uint64
	// MaxRatio är högsta komprimeringsgrad (okomprimerad storlek delad med
	// komprimerad) för en post som är större än 1 MiB okomprimerad.
	MaxRatio uint64
}

// DefaultZIPLimits är gränserna som gäller när VerifyOptions.ZIPLimits har
// nollvärden. De är generösa för föreningsarkiv: ett vanligt arkivpaket har
// några tiotal filer och PDF-filer komprimeras sällan mer än några gånger.
var DefaultZIPLimits = ZIPLimits{
	MaxEntries:   10_000,
	MaxTotalSize: 8 << 30, // 8 GiB
	MaxRatio:     200,
}

func (l ZIPLimits) withDefaults() ZIPLimits {
	if l.MaxEntries == 0 {
		l.MaxEntries = DefaultZIPLimits.MaxEntries
	}
	if l.MaxTotalSize == 0 {
		l.MaxTotalSize = DefaultZIPLimits.MaxTotalSize
	}
	if l.MaxRatio == 0 {
		l.MaxRatio = DefaultZIPLimits.MaxRatio
	}
	return l
}

// ratioMinSize är storleken under vilken komprimeringsgraden inte
// kontrolleras. Små filer med upprepat innehåll kan komprimeras mycket
// utan att vara farliga.
const ratioMinSize = 1 << 20

func checkZIPLimits(zr *zip.Reader, l ZIPLimits) error {
	if len(zr.File) > l.MaxEntries {
		return fmt.Errorf("%w: %d poster, högst %d godtas", ErrZIPLimit, len(zr.File), l.MaxEntries)
	}
	var total uint64
	for _, f := range zr.File {
		size := f.UncompressedSize64
		if size > l.MaxTotalSize || total > l.MaxTotalSize-size {
			return fmt.Errorf("%w: den okomprimerade storleken är över %d MiB", ErrZIPLimit, l.MaxTotalSize>>20)
		}
		total += size
		if size > ratioMinSize {
			// En post med komprimerad storlek 0 men innehåll räknas som
			// oändligt komprimerad.
			if f.CompressedSize64 == 0 || size/f.CompressedSize64 > l.MaxRatio {
				return fmt.Errorf("%w: %s är komprimerad mer än %d gånger", ErrZIPLimit, f.Name, l.MaxRatio)
			}
		}
	}
	return nil
}
