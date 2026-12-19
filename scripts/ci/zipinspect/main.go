// Command zipinspect — safe ZIP listing and extraction for the
// packaging gates (run-50138503001 pure-Go CI migration; replaces the
// two inline python3 zipfile blocks in
// scripts/ci/forbid-bundled-media-tools.sh).
//
// Subcommands:
//
//	zipinspect list <archive.zip>
//	    print one entry name per line (zipfile.namelist() order), exit 0;
//	    exit 2 when the archive cannot be opened.
//	zipinspect extract <archive.zip> <dest-dir>
//	    extract every regular file under dest-dir with FAIL-CLOSED path
//	    safety: entry names containing ".." segments, absolute paths or
//	    reserved device names are rejected BEFORE any byte is written;
//	    directory entries and empty names are skipped. Exit 0 on success,
//	    2 on a safety violation or I/O failure.
//
// Standard library only (archive/zip). The traversal guard mirrors the
// repository's archive-extraction discipline (internal/fileaccess): an
// archive is untrusted evidence until its entry names are validated.
package main

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// safeEntry validates an archive entry name FAIL-CLOSED before any
// path join or filesystem call (run 50245688224, CodeQL CWE-22
// zip-slip remediation) and returns the cleaned name. Rejections:
//   - empty name;
//   - NUL bytes (filesystem-safe by construction, never legitimate);
//   - backslash separators (Windows path separators and UNC escapes);
//   - leading "/" (absolute archive paths);
//   - ANY ":" (Windows drive prefixes such as "C:" and NTFS alternate
//     data streams — a colon is never legitimate in a package entry);
//   - ANY ".." (belt: strings.Contains over the raw name);
//   - ".." path segments after ToSlash normalization (braces: segment
//     check) and Windows reserved device names (CON, NUL, COM1...).
//
// The belt-and-braces ".." substring rejection is intentional
// fail-closed over-rejection: these archives are the repository's own
// packaging products, and a name like "a..b.txt" is never worth an
// extraction attempt. Callers must additionally verify resolved-path
// containment (filepath.Abs + HasPrefix) so the guard is recognized
// end-to-end by static security analysis, not only at the name layer.
func safeEntry(name string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("empty entry name")
	}
	if strings.ContainsRune(name, 0) {
		return "", fmt.Errorf("NUL byte in entry name %q", name)
	}
	if strings.Contains(name, "\\") {
		return "", fmt.Errorf("backslash separator in entry name %q", name)
	}
	if strings.HasPrefix(name, "/") {
		return "", fmt.Errorf("absolute path in entry name %q", name)
	}
	if strings.Contains(name, ":") {
		return "", fmt.Errorf("drive prefix or stream separator in entry name %q", name)
	}
	if strings.Contains(name, "..") {
		return "", fmt.Errorf("path traversal in entry name %q", name)
	}
	for _, seg := range strings.Split(filepath.ToSlash(name), "/") {
		switch seg {
		case "", ".":
			continue
		case "..":
			return "", fmt.Errorf("path traversal in entry name %q", name)
		}
		if isWindowsReserved(seg) {
			return "", fmt.Errorf("reserved device name in entry name %q", name)
		}
	}
	return name, nil
}

func isWindowsReserved(seg string) bool {
	base := strings.ToUpper(seg)
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	switch base {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4",
		"COM5", "COM6", "COM7", "COM8", "COM9", "LPT1", "LPT2", "LPT3",
		"LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	}
	return false
}

func run(argv []string, stdout io.Writer) int {
	if len(argv) != 2 && len(argv) != 3 {
		fmt.Fprintln(os.Stderr, "usage: zipinspect list <archive.zip> | zipinspect extract <archive.zip> <dest-dir>")
		return 2
	}
	mode := argv[0]
	if mode != "list" && mode != "extract" {
		fmt.Fprintln(os.Stderr, "usage: zipinspect list <archive.zip> | zipinspect extract <archive.zip> <dest-dir>")
		return 2
	}
	archive := argv[1]
	zr, err := zip.OpenReader(archive)
	if err != nil {
		fmt.Fprintf(os.Stderr, "zipinspect: cannot open zip archive %s: %v\n", archive, err)
		return 2
	}
	defer zr.Close()

	switch mode {
	case "list":
		for _, f := range zr.File {
			fmt.Fprintln(stdout, f.Name)
		}
		return 0
	default: // extract
		if len(argv) != 3 {
			fmt.Fprintln(os.Stderr, "usage: zipinspect extract <archive.zip> <dest-dir>")
			return 2
		}
		dest := argv[2]
		if err := os.MkdirAll(dest, 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "zipinspect: cannot create dest dir: %v\n", err)
			return 2
		}
		// RUN 50245688224 (CodeQL CWE-22 zip-slip): the containment base
		// is resolved ONCE from the destination directory; every entry
		// target is validated at the NAME layer (safeEntry) before any
		// join, then verified to resolve INSIDE that base after the join.
		absBase, err := filepath.Abs(dest)
		if err != nil {
			fmt.Fprintf(os.Stderr, "zipinspect: cannot resolve dest dir: %v\n", err)
			return 2
		}
		sep := string(os.PathSeparator)
		for _, f := range zr.File {
			// Name-layer validation happens BEFORE any path join or
			// filesystem call for this entry.
			cleanName, serr := safeEntry(f.Name)
			if serr != nil {
				fmt.Fprintf(os.Stderr, "zipinspect: unsafe entry rejected: %v\n", serr)
				return 2
			}
			if f.FileInfo().IsDir() {
				continue
			}
			if mode := f.FileInfo().Mode(); !mode.IsRegular() {
				// Symlinks/devices in zip entries are flagged by mode
				// bits; refusing them here mirrors the internal/mediatools
				// extraction discipline (never materialize special types).
				fmt.Fprintf(os.Stderr, "zipinspect: non-regular entry rejected: %q (mode %v)\n", f.Name, mode)
				return 2
			}
			target := filepath.Join(absBase, filepath.FromSlash(cleanName))
			absTarget, aerr := filepath.Abs(target)
			if aerr != nil {
				fmt.Fprintf(os.Stderr, "zipinspect: cannot resolve target for %q: %v\n", f.Name, aerr)
				return 2
			}
			if !strings.HasPrefix(absTarget, absBase+sep) {
				fmt.Fprintf(os.Stderr, "zipinspect: containment violation for entry %q (resolved %q is outside %q)\n", f.Name, absTarget, absBase)
				return 2
			}
			src, err := f.Open()
			if err != nil {
				fmt.Fprintf(os.Stderr, "zipinspect: cannot open entry %q: %v\n", f.Name, err)
				return 2
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				src.Close()
				fmt.Fprintf(os.Stderr, "zipinspect: cannot create parent dirs for %q: %v\n", f.Name, err)
				return 2
			}
			out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, f.Mode().Perm()&0o755)
			if err != nil {
				src.Close()
				fmt.Fprintf(os.Stderr, "zipinspect: cannot write %q: %v\n", target, err)
				return 2
			}
			if _, err := io.Copy(out, src); err != nil {
				src.Close()
				out.Close()
				fmt.Fprintf(os.Stderr, "zipinspect: cannot copy entry %q: %v\n", f.Name, err)
				return 2
			}
			src.Close()
			if err := out.Close(); err != nil {
				fmt.Fprintf(os.Stderr, "zipinspect: cannot finalize %q: %v\n", target, err)
				return 2
			}
		}
		return 0
	}
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout))
}
