// Command validate-candidates is the publisher-side re-validation of the
// four candidate packages (priority-B one-final-publisher contract;
// pure-Go port of the former scripts/ci/validate-candidates.py, removed
// in the run-48156893106 pure-Go CI migration).
//
// Fail-closed: a missing, corrupt, wrong-content or implausibly small
// candidate refuses publication (a red run publishes ONLY the
// diagnostics artifact). Exit 0 = all four candidates valid, exit 1 =
// publication refused, exit 2 = usage error.
//
// Positional arguments (consumed by scripts/ci/publish-gate.sh):
//
//	validate-candidates <windows.zip> <linux.tar.gz> <macos.app.zip> <android.apk>
package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"strings"
)

const minBytes = 1024 * 1024

// zipMarkers reads every entry smaller than 64 MiB, concatenates the
// decompressed bytes, lowercases them once and checks each marker — the
// same content-marker contract as the former Python validator.
func zipMarkers(path, label string, markers [][]byte) (entries int, ok bool) {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() || st.Size() == 0 {
		fmt.Printf("ERROR: %s candidate missing or empty\n", label)
		return 0, false
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		fmt.Printf("ERROR: %s: %v\n", label, err)
		return 0, false
	}
	defer zr.Close()
	var data []byte
	for _, f := range zr.File {
		if f.UncompressedSize64 >= 64*1024*1024 {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			fmt.Printf("ERROR: %s: %v\n", label, err)
			return 0, false
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			fmt.Printf("ERROR: %s: %v\n", label, err)
			return 0, false
		}
		data = append(data, b...)
		// CRC check (zip verify): reading through Open already verifies
		// the CRC against the central directory in archive/zip.
	}
	lower := strings.ToLower(string(data))
	for _, marker := range markers {
		if !strings.Contains(lower, string(marker)) {
			fmt.Printf("ERROR: %s package lacks %q content marker\n", label, string(marker))
			return 0, false
		}
	}
	fmt.Printf("%s zip ok: %d entries\n", label, len(zr.File))
	return len(zr.File), true
}

func tarNames(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var names []string
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return names, nil
		}
		if err != nil {
			return nil, err
		}
		names = append(names, hdr.Name)
	}
}

func run(argv []string) int {
	if len(argv) < 5 {
		fmt.Println("usage: validate-candidates <windows.zip> <linux.tar.gz> <macos.app.zip> <android.apk>")
		return 2
	}
	wz, lt, mt, at := argv[1], argv[2], argv[3], argv[4]
	ok := true

	if _, o := zipMarkers(wz, "windows", [][]byte{[]byte("sheytan-music-visualizer")}); !o {
		ok = false
	}
	if _, o := zipMarkers(at, "android apk", [][]byte{[]byte("androidmanifest.xml"), []byte("arm64-v8a")}); !o {
		ok = false
	}

	ltSt, err := os.Stat(lt)
	if err != nil || ltSt.IsDir() || ltSt.Size() == 0 {
		fmt.Println("ERROR: linux candidate missing or empty")
		ok = false
	} else if names, err := tarNames(lt); err != nil {
		fmt.Printf("ERROR: linux tar.gz: %v\n", err)
		ok = false
	} else if !contains(names, "sheytan-music-visualizer") {
		fmt.Println("ERROR: Linux package lacks the primary executable")
		ok = false
	} else {
		fmt.Printf("linux tar.gz ok: %d members\n", len(names))
	}

	mtSt, err := os.Stat(mt)
	switch {
	case err != nil || mtSt.IsDir() || mtSt.Size() == 0:
		fmt.Println("ERROR: macOS candidate missing or empty")
		ok = false
	default:
		zr, zerr := zip.OpenReader(mt)
		if zerr != nil {
			fmt.Printf("ERROR: macos app zip: %v\n", zerr)
			ok = false
		} else {
			names := make([]string, 0, len(zr.File))
			for _, f := range zr.File {
				names = append(names, f.Name)
			}
			zr.Close()
			hasPlist, hasBin := contains(names, ".app/Contents/Info.plist"), contains(names, ".app/Contents/MacOS/")
			switch {
			case !hasPlist:
				fmt.Println("ERROR: macOS package lacks a real .app bundle (Info.plist)")
				ok = false
			case !hasBin:
				fmt.Println("ERROR: macOS package lacks the app executable")
				ok = false
			default:
				fmt.Printf("macos app zip ok: %d entries\n", len(names))
			}
		}
	}

	for _, f := range []string{wz, lt, mt, at} {
		size := int64(0)
		if st, err := os.Stat(f); err == nil {
			size = st.Size()
		}
		if size < minBytes {
			fmt.Printf("ERROR: implausibly small package %s (%d bytes)\n", f, size)
			ok = false
		}
	}

	if !ok {
		fmt.Println("PUBLICATION REFUSED: one or more candidates are missing or invalid; a failed run publishes ONLY the diagnostics artifact.")
		return 1
	}
	fmt.Println("all four candidates validated; staging final canonical names")
	return 0
}

func contains(names []string, needle string) bool {
	for _, n := range names {
		if strings.Contains(n, needle) {
			return true
		}
	}
	return false
}

func main() {
	os.Exit(run(os.Args))
}
