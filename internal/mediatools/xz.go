package mediatools

// xz.go — the xz stream decoder for the pinned Linux .tar.xz pack.
// The dependency is pure Go, pinned in go.mod, and used only for the
// app-managed optional download (never on any startup path).

import (
	"io"
	"os"

	"github.com/ulikunitz/xz"
)

// productionXZDictCap is the decode-side dictionary capacity for the
// app-managed pinned pack (run-50138503001 repair).
//
// xz.ReaderConfig's default cap is 128 MiB. The rotated BtbN pin
// (ffmpeg n9.1-34-g0cad0744d7, autobuild-2026-12-10-15-30) compresses
// its .tar.xz with a 256 MiB LZMA dictionary, so the default reader
// rejected the pinned archive with
// "xz: block dictionary size 268435456 exceeds configured dictionary
// capacity 134217728" — and with it, the app-managed install gate
// failed on build-linux AND build-windows (the identical pure-Go
// extractor serves both lanes).
//
// The cap stays EXPLICIT and bounded (never unbounded): the archive is
// a SHA-256-pinned, digest-verified trusted asset, and 512 MiB covers
// the pinned asset with headroom while still rejecting oversized
// streams fail-closed at read time.
const productionXZDictCap = 512 << 20

func newXZReader(r io.Reader) (io.ReadCloser, error) {
	var cfg xz.ReaderConfig
	cfg.DictCap = productionXZDictCap
	xr, err := cfg.NewReader(r)
	if err != nil {
		return nil, err
	}
	return struct {
		io.Reader
		io.Closer
	}{
		Reader: xr,
		Closer: noopCloser{},
	}, nil
}

type noopCloser struct{}

func (noopCloser) Close() error { return nil }

// ensure os stays referenced on platforms where the file helpers are
// only used by tests (compile-time anchor).
var _ = os.Stat
