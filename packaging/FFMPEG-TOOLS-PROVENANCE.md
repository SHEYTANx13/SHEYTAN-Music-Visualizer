# FFmpeg tools provenance record (run 43712071111)

The application packages ship **no FFmpeg binaries**. The machine-
readable authority for the optional, user-requested tool download is
the committed, versioned manifest embedded in the application:
`internal/mediatools/manifest.json` (schema-validated by tests; exact
URLs, versions and pinned SHA-256 digests). This file documents the
same facts for reviewers. The in-app Media Tools & Codecs manager
downloads the pinned asset only on explicit user request, verifies the
digest before extraction and the binaries after extraction, and
records the provenance beside the installed pair under
`media-tools/current/licenses/PROVENANCE.txt`.

CI uses the same pinned assets as an EXTERNAL test dependency (a
runner temp directory outside the package/stage tree) to run the real
download-manager integration test and the packaged-export proofs with
a scrubbed PATH — the binaries never enter the uploaded archives.

## Pinned build (both platforms)

| Field | Value |
| --- | --- |
| Upstream version | FFmpeg n9.1 (9.1 release branch snapshot `n9.1-34-g0cad0744d7`) |
| Build source | BtbN/FFmpeg-Builds release tag `autobuild-2026-12-10-15-30`, git source snapshot `n9.1-34-g0cad0744d7` (run-48156893106 rotation: the previous `autobuild-2026-11-22-12-36` pin was removed upstream and every download 404'd — both desktop lanes failed `media-tools-pinned-install` and `verify-extracted-path-with-spaces`) |
| Linux x64 asset | `ffmpeg-n9.1-34-g0cad0744d7-linux64-gpl-9.1.tar.xz` |
| Linux SHA-256 | `5f0ee55e020e5dcefe44215957bd1d05502f98e82a01bd82d0d7de04420ff238` |
| Windows x64 asset | `ffmpeg-n9.1-34-g0cad0744d7-win64-gpl-9.1.zip` |
| Windows SHA-256 | `6cf03dd7d3c6ef2a2f7fd75773c1a4103af6f7cd24d1af4f998e63b749907102` |
| Observed binary version string | `ffmpeg version n9.1-34-g0cad0744d7-20261210` (verified locally on 2026-12-17 from the pinned archive itself: the Linux tar.xz was downloaded, digest-verified and extracted and the binary was run; the Windows zip SHA-256 was verified the same day by downloading the pinned archive and hashing it, and its extracted binaries are re-verified functionally by the Windows packaging gate) |
| Build configuration (observed, Linux) | `--enable-gpl --enable-version3`; **no `--enable-nonfree`**; `libx264` and `libopenh264` H.264 encoders present (verified from the extracted binary's configuration string on 2026-12-17) |

## Why this build

* Official FFmpeg upstream publishes source only; the official download
  page lists the BtbN/FFmpeg-Builds project as a well-known
  redistributable build provider. The exact release tag and asset names
  above are pinned (never "latest"), the archives are hash-verified
  before staging, and the staged binaries are re-verified functionally
  (`-version`, `-buildconf`, `-encoders`) before a package can be
  labelled VERIFIED.
* The GPL configuration (not LGPL) is required because the LGPL build
  cannot carry `libx264`, and MP4 H.264 software export depends on it.
  `libopenh264` (Apache-2.0 licensed codec implementation) is also
  present as an alternative software H.264 encoder.
* The build carries NO `--enable-nonfree` component (verified from
  `-buildconf`); nothing in the bundled toolchain requires a separate
  commercial license.

## Redistribution obligations shipped with the package

FFmpeg under `--enable-gpl --enable-version3` is licensed as
GPL-3.0-or-later (with the GPL-2.0-or-later option the project also
offers). The packages ship:

* `tools/ffmpeg/COPYING.GPLv2` and `tools/ffmpeg/COPYING.GPLv3`
  (verbatim from the FFmpeg source tree, also committed under
  `packaging/ffmpeg-licenses/` in this repository).
* `tools/ffmpeg/FFMPEG-TOOLS-PROVENANCE.txt` — the machine-generated
  record of the asset URL, SHA-256, observed `-version`/`-buildconf`
  summary and encoder checks of the exact staged binaries.
* The corresponding-source offer: the FFmpeg source for git commit
  `0cad0744d7` (tag `n9.1` plus 34 commits) is available from
  `https://ffmpeg.org/download.html` and
  `https://github.com/FFmpeg/FFmpeg`; the build scripts that produced
  these binaries are published in
  `https://github.com/BtbN/FFmpeg-Builds`. Written offer per GPL §6 is
  satisfied by these public, no-charge sources for the exact snapshot
  named above.

The application communicates with FFmpeg through a separate process
(exec with explicit argv, no in-process linking), so the application's
own proprietary license is unaffected; the bundled tools remain
independently licensed exactly as recorded here.

## Verification gate contract (both platforms)

A package may only report `package_status = VERIFIED` when ALL of the
following have been proven from the EXTRACTED package:

1. `tools/ffmpeg/bin/ffmpeg` and `tools/ffmpeg/bin/ffprobe` exist, are
   executable, and report the pinned version string.
2. `-buildconf` shows no `--enable-nonfree`; the GPL flag is present.
3. `-encoders` lists `libx264` (the default software H.264 export
   encoder).
4. The extracted application, run with a PATH that does NOT contain any
   system FFmpeg, resolves the app-local pair and completes a real
   headless export (`--export-cli`) whose output is validated by the
   packaged ffprobe.
5. Package integrity (commit identity, license byte-identity, archive
   layout) passes as before.

When tools cannot be staged (offline environment, hash mismatch,
buildconf violation), the staging records the exact reason, the package
status is `TEST_ONLY` at best, and the workflow upload labels it
TEST-ONLY. An empty `tools/ffmpeg/bin/` can never be `VERIFIED`.
