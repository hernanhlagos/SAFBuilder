# SAFBuilder (Go)

Go port of SAFBuilder: it turns a metadata CSV and a folder of content files
into a DSpace **Simple Archive Format** (SAF) package. On the sample data it
writes the same files, byte for byte, as the Java version 2.0.0.

No Java runtime is needed: each download is a single native program.

**User manual (Spanish, with screenshots): [docs/MANUAL.md](docs/MANUAL.md).**
**Step-by-step guide for non-technical users (Spanish, PDF):
[docs/Guia-SAFBuilder-DSpace.pdf](docs/Guia-SAFBuilder-DSpace.pdf).**

| Program | What it is | Size |
|---|---|---|
| `SAFBuilder` (`cmd/safbuilder-gui`) | Desktop app (Fyne) | ~23 MB per architecture |
| `safbuilder` (`cmd/safbuilder`) | Command-line tool, pure Go | ~3.5 MB |

## Layout

```
go/
├── internal/saf/        core: CSV, charset check, XML, contents, filegroups, ZIP
├── cmd/safbuilder/      command line
└── cmd/safbuilder-gui/  desktop app (Fyne) + FyneApp.toml + Icon.png
```

The core has no UI code. Both programs call `saf.Build(cfg, listener)`.

The desktop app opens files and folders with the operating system's own
dialog (via [zenity](https://github.com/ncruces/zenity)): the Finder panel on
macOS, the standard dialog on Windows, `zenity` or `kdialog` on Linux. If no
native dialog is available (a Linux desktop without either tool), it falls
back to Fyne's built-in dialog.

## Command line

```
safbuilder -c metadata.csv [-d files] [-D destination] [-o name] [-z]
safbuilder -c manifest.csv -m
```

The flags match the Java version: `-c/--csv`, `-d/--directory`,
`-D/--destination`, `-o/--output-name`, `-z/--zip`, `-m/--manifest`,
`-h/--help`, plus `-v/--version`.

## Develop

Requirements: Go 1.25+ (an older Go downloads 1.25 by itself). The GUI also needs a C compiler (Xcode command line
tools on macOS, MinGW on Windows, `gcc libgl1-mesa-dev xorg-dev
libxkbcommon-dev libxkbcommon-x11-dev libwayland-dev wayland-protocols` on Linux).

```bash
cd go
go test ./...
go run ./cmd/safbuilder -c ../src/sample_data/AAA_batch-metadata.csv -D /tmp/out -z
go run ./cmd/safbuilder-gui
```

To render the window to a PNG without opening it:

```bash
SHOT=/tmp/gui.png go test ./cmd/safbuilder-gui -run Screenshot
```

## Release

Releases are automatic. Pull requests go to the `safbuilder-ui` branch. When
a change to `go/` reaches it, the workflow `.github/workflows/go-release.yml`
reads `Version` from `cmd/safbuilder-gui/FyneApp.toml`. If there is no tag `go-v<Version>` yet, it
runs the tests, cross-compiles the CLI for Linux, Windows and macOS, packages
the desktop app on each OS (`fyne package`), creates the tag and attaches
everything to a GitHub release with generated notes.

To publish a new release, raise `Version` (and `Build`) in `FyneApp.toml` in
the pull request. Merges that keep the same version only run the build.
Pushing a tag `go-vX.Y.Z` by hand also publishes a release. The prefix `go-v`
keeps these tags apart from the Java workflow (`v*`).

To package the desktop app locally:

```bash
go install fyne.io/tools/cmd/fyne@latest
cd cmd/safbuilder-gui && fyne package --os darwin --release   # or windows / linux
```

The macOS and Windows builds are not code-signed, so the first launch shows
the usual "unidentified developer" / SmartScreen warning.
Each release also carries `SHA256SUMS`; check a download with
`sha256sum -c SHA256SUMS --ignore-missing` (macOS: `shasum -a 256 -c`).

## Tests

```bash
go test ./...                 # all tests (about 100)
go test -race -count=3 ./...  # race detector, repeated
go test -cover ./...          # coverage
go test -run XXX -fuzz FuzzValidateOutputName -fuzztime 30s ./internal/saf
go test -run XXX -fuzz FuzzReadCSV -fuzztime 30s ./internal/saf
```

- `internal/saf/golden_test.go` compares every `dublin_core.xml` and
  `contents` file with what Java SAFBuilder 2.0.0 wrote for the two sample
  CSVs (`internal/saf/testdata/java-2.0.0`).
- `internal/saf/safety_test.go` checks that no output name or folder choice
  can delete the user's CSV or content files.
- `cmd/safbuilder/main_test.go` runs the command line with real arguments.
- `cmd/safbuilder-gui/ui_test.go` drives the window (validation states,
  run button, drag and drop, saved settings, a full build) without
  showing it.

## Safety

Build empties the output folder before writing. To make that safe:

- The output name must be a plain folder name (no `/`, `\`, `.`, `..` or
  characters Windows forbids).
- The output folder may not contain the CSV or the content folder, even
  through a symlink.
- An existing output folder is only replaced when it holds nothing but
  `item_NNN` folders (a previous package). Any other folder is left alone
  and the build stops with an error. The desktop app also asks before
  replacing a previous package.

A CSV or `.tgz` from someone else cannot reach other files of the computer
or of the DSpace server:

- Files are only read from the input folder: names with `..`, absolute paths
  and symbolic links leading outside it are skipped (and are an error in the
  desktop app's validation).
- Line breaks and tabs are refused in `contents` parameters and collection
  handles, so a cell cannot add a line such as `../../etc/passwd` to the
  `contents` file (old DSpace versions follow it, CVE-2022-31195).
- From a `.tgz`, only plain file names are extracted (no `/`, `\`, `:` or
  control characters), and one archive may extract at most 8 GB.
- Characters XML does not allow are dropped from metadata values.

## Differences from the Java version

- The output folder safety rules above (Java deleted whatever folder the
  name pointed to).
- A file listed in the CSV that does not exist is reported as a warning and
  the other files in the same cell are still copied (Java stopped at the
  first missing file without a warning).
- A row that fails leaves no half-written `item_NNN` folder.
- Rows with no values are skipped with a warning. Item numbers still follow
  CSV rows, so `item_004` is row 4.
- A file name that appears twice in one item is included once, with a
  warning.
- Column names are matched without regard to case (`FILENAME`,
  `Collection`, `FileGroup`). Columns that are not `schema.element` metadata
  are ignored and listed when validating.
- Validation also lists files the CSV references that are missing.
- A UTF-8 BOM (Excel "CSV UTF-8") is removed. In Java, the BOM ended up in
  the first header name, so a first column `filename` was not recognized.
- A `.tgz` used by a `filegroup` column, and the ZIP of a previous run, are
  not reported as unused.
- Warnings say which CSV row they come from.
- `contents` and `collections` always use `\n` line endings. Java used the
  line ending of the OS it ran on.
