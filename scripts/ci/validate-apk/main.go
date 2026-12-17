// Command validate-apk is the APK package validator (priority-B Android
// gate; pure-Go port of the former scripts/ci/validate-apk.py, removed
// in the run-48156893106 pure-Go CI migration).
//
// Checks, fail-closed:
//   - the file exists, is non-empty and is a structurally valid ZIP;
//   - AndroidManifest.xml is present;
//   - classes*.dex entries are present;
//   - the arm64-v8a ABI has native libraries;
//   - the package is large enough to be a real application package.
//
// Exit codes: 0 valid; 1 invalid (reason printed to stdout, sanitized
// upstream by the capture pipeline); 2 usage error.
package main

import (
	"archive/zip"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"strings"
)

func checkEntryCRCs(zr *zip.ReadCloser) (string, error) {
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		h := crc32.NewIEEE()
		if _, err := io.Copy(h, rc); err != nil {
			rc.Close()
			return "", err
		}
		rc.Close()
		if h.Sum32() != f.CRC32 {
			return f.Name, nil
		}
	}
	return "", nil
}

func run(argv []string) int {
	if len(argv) != 2 {
		fmt.Println("usage: validate-apk <apk>")
		return 2
	}
	path := argv[1]
	st, err := os.Stat(path)
	if err != nil || st.IsDir() || st.Size() == 0 {
		fmt.Println("ERROR: APK missing or empty")
		return 1
	}
	size := st.Size()
	fmt.Printf("apk_size_bytes=%d\n", size)
	if size < 1048576 {
		fmt.Println("ERROR: implausibly small APK (< 1 MiB)")
		return 1
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		fmt.Printf("ERROR: not a valid ZIP/APK: %v\n", err)
		return 1
	}
	defer zr.Close()
	if bad, err := checkEntryCRCs(zr); err != nil {
		fmt.Printf("ERROR: not a valid ZIP/APK: %v\n", err)
		return 1
	} else if bad != "" {
		fmt.Printf("ERROR: corrupt APK entry %s\n", bad)
		return 1
	}
	names := make([]string, 0, len(zr.File))
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	for _, prefix := range []string{"lib/arm64-v8a/", "classes", "AndroidManifest.xml"} {
		found := false
		for _, n := range names {
			if strings.HasPrefix(n, prefix) {
				found = true
				break
			}
		}
		if !found {
			fmt.Printf("ERROR: APK missing %s*\n", prefix)
			return 1
		}
	}
	abi := 0
	for _, n := range names {
		if strings.HasPrefix(n, "lib/arm64-v8a/") {
			abi++
		}
	}
	fmt.Printf("apk entries: %d\n", len(names))
	fmt.Printf("arm64 ABI native libraries: %d (lib/arm64-v8a/*)\n", abi)
	fmt.Println("AndroidManifest.xml: present; classes*: present")
	fmt.Println("APK_VALIDATION_OK")
	return 0
}

func main() {
	os.Exit(run(os.Args))
}
