package saf

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestGoldenJavaOutput compares every metadata file the Go version writes
// with the files Java SAFBuilder 2.0.0 wrote for the same CSV
// (testdata/java-2.0.0, PDFs left out). Any difference fails the test.
func TestGoldenJavaOutput(t *testing.T) {
	for _, name := range []string{"AAA_batch-metadata", "AAA_batch-metadata-language"} {
		t.Run(name, func(t *testing.T) {
			dir := copySamples(t)
			out := t.TempDir()
			res := Build(Config{CSVFile: filepath.Join(dir, name+".csv"), OutputDir: out, OutputName: name}, Silent)
			if !res.Success {
				t.Fatal("build failed")
			}
			golden := filepath.Join("testdata", "java-2.0.0", name)

			// Every golden file exists in the Go output with the same bytes.
			wantFiles := map[string]bool{}
			err := filepath.WalkDir(golden, func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				rel, _ := filepath.Rel(golden, p)
				wantFiles[rel] = true
				want, _ := os.ReadFile(p)
				got, err := os.ReadFile(filepath.Join(res.OutputDir, rel))
				if err != nil {
					t.Errorf("%s: missing in Go output", rel)
					return nil
				}
				if !bytes.Equal(got, want) {
					t.Errorf("%s differs from Java:\n--- go\n%s\n--- java\n%s", rel, got, want)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}

			// The Go output has no extra metadata files, and every file named
			// in contents was copied.
			filepath.WalkDir(res.OutputDir, func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				rel, _ := filepath.Rel(res.OutputDir, p)
				if strings.HasSuffix(rel, ".pdf") {
					return nil
				}
				if !wantFiles[rel] {
					t.Errorf("%s: extra file not written by Java", rel)
				}
				if filepath.Base(rel) == "contents" {
					b, _ := os.ReadFile(p)
					for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
						file, _, _ := strings.Cut(line, "\t")
						if _, err := os.Stat(filepath.Join(filepath.Dir(p), file)); err != nil {
							t.Errorf("%s lists %s but it was not copied", rel, file)
						}
					}
				}
				return nil
			})
			if len(wantFiles) != 112 {
				t.Errorf("golden files = %d, want 112 (56 items × 2)", len(wantFiles))
			}
		})
	}
}
