package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var sampleDir = filepath.Join("..", "..", "..", "src", "sample_data")

func sample(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range []string{name, "Alabama.pdf", "Alaska.pdf"} {
		b, err := os.ReadFile(filepath.Join(sampleDir, f))
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(dir, f), b, 0o644)
	}
	return filepath.Join(dir, name)
}

func cli(args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = run(args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestHelpAndVersion(t *testing.T) {
	for _, args := range [][]string{nil, {"-h"}, {"--help"}} {
		code, out, _ := cli(args...)
		if code != 0 || !strings.Contains(out, "Uso: safbuilder") {
			t.Errorf("%v: code=%d out=%q", args, code, out)
		}
	}
	for _, a := range []string{"-v", "--version"} {
		if code, out, _ := cli(a); code != 0 || !strings.HasPrefix(out, "safbuilder ") {
			t.Errorf("%s: code=%d out=%q", a, code, out)
		}
	}
}

func TestBadArguments(t *testing.T) {
	if code, _, _ := cli("--nope"); code != 1 {
		t.Errorf("unknown flag: code %d", code)
	}
	if code, _, errOut := cli("-c", "/no/such/file.csv"); code != 1 || !strings.Contains(errOut, "no existe") {
		t.Errorf("missing csv: code=%d err=%q", code, errOut)
	}
}

func TestBuildShortAndLongFlags(t *testing.T) {
	csv := sample(t, "AAA_batch-metadata.csv")
	dir := filepath.Dir(csv)
	out := t.TempDir()

	code, stdout, _ := cli("-c", csv, "-d", dir, "-D", out, "-o", "Corto", "-z")
	if code != 0 || !strings.Contains(stdout, "Completado: 56 ítems") {
		t.Fatalf("short flags: code=%d out=%s", code, stdout)
	}
	code, _, _ = cli("--csv", csv, "--directory", dir, "--destination", out, "--output-name", "Largo", "--zip")
	if code != 0 {
		t.Fatalf("long flags: code=%d", code)
	}
	for _, p := range []string{"Corto/item_001/Alabama.pdf", "Corto.zip", "Largo/item_002/Alaska.pdf", "Largo.zip"} {
		if _, err := os.Stat(filepath.Join(out, p)); err != nil {
			t.Errorf("%s missing", p)
		}
	}
	// 54 of the 56 PDFs are not in the temp folder: they are reported.
	if !strings.Contains(stdout, "Advertencias (54)") {
		t.Errorf("warnings not printed: %s", stdout)
	}
}

func TestNonUTF8ExitCode(t *testing.T) {
	csv := sample(t, "AAA_batch-metadata_8859.csv")
	code, _, errOut := cli("-c", csv, "-D", t.TempDir())
	if code != 2 || !strings.Contains(errOut, "no es UTF-8") {
		t.Errorf("code=%d err=%q", code, errOut)
	}
}

func TestDangerousOutputName(t *testing.T) {
	csv := sample(t, "AAA_batch-metadata.csv")
	for _, name := range []string{".", "..", "../x"} {
		code, _, errOut := cli("-c", csv, "-o", name)
		if code != 1 || errOut == "" {
			t.Errorf("-o %q: code=%d", name, code)
		}
	}
	if _, err := os.Stat(csv); err != nil {
		t.Fatal("CSV was deleted")
	}
}

func TestManifest(t *testing.T) {
	csv := sample(t, "AAA_batch-metadata.csv")
	manifest := filepath.Join(filepath.Dir(csv), "manifest.csv")
	code, out, _ := cli("-c", manifest, "-m")
	if code != 0 || !strings.Contains(out, "3 archivos") {
		t.Fatalf("code=%d out=%q", code, out)
	}
	b, _ := os.ReadFile(manifest)
	if !strings.Contains(string(b), "Alabama.pdf\nAlaska.pdf\n") {
		t.Errorf("manifest = %q", b)
	}
	if code, _, _ := cli("-c", "/no/such/dir/m.csv", "-m"); code != 1 {
		t.Errorf("manifest in missing dir: code %d", code)
	}
}
