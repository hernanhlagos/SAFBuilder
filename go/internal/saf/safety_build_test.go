package saf

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// buildIn builds csv (written in a fresh folder holding a.pdf) and returns
// the package folder and the warnings.
func buildIn(t *testing.T, csv string, extra func(dir string)) (string, Result) {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.pdf"), "A")
	if extra != nil {
		extra(dir)
	}
	p := filepath.Join(dir, "m.csv")
	writeFile(t, p, csv)
	out := t.TempDir()
	res := Build(Config{CSVFile: p, OutputDir: out, OutputName: "P"}, Silent)
	return filepath.Join(out, "P"), res
}

func TestBuildContentsInjection(t *testing.T) {
	pkg, res := buildIn(t, "filename,dc.title\n\"a.pdf__description:x\n../../../../etc/passwd\",T\n", nil)
	got := readFile(t, filepath.Join(pkg, "item_001", "contents"))
	if got != "a.pdf\n" {
		t.Errorf("contents = %q", got)
	}
	if !hasMsg(res.Warnings, "saltos de línea o tabuladores; se ignoraron") {
		t.Errorf("warnings = %v", res.Warnings)
	}
}

func TestBuildCollectionInjection(t *testing.T) {
	pkg, res := buildIn(t, "filename,dc.title,collection\na.pdf,T,\"123/4\n../x\"\na.pdf,U,123/5\n", nil)
	if _, err := os.Stat(filepath.Join(pkg, "item_001")); err == nil {
		t.Error("an item with a broken collection must not be generated")
	}
	if got := readFile(t, filepath.Join(pkg, "item_002", "collections")); got != "123/5\n" {
		t.Errorf("collections = %q", got)
	}
	if !hasMsg(res.Warnings, "handle de colección") {
		t.Errorf("warnings = %v", res.Warnings)
	}
}

func TestBuildNeverReadsOutside(t *testing.T) {
	var secret string
	pkg, res := buildIn(t, "filename,dc.title\n../secreto.txt,A\nenlace.txt,B\n/etc/hosts,C\n", func(dir string) {
		secret = filepath.Join(filepath.Dir(dir), "secreto.txt")
		writeFile(t, secret, "CLAVE")
		os.Symlink(secret, filepath.Join(dir, "enlace.txt"))
	})
	for _, f := range []string{"item_001/secreto.txt", "item_002/enlace.txt", "item_003/hosts"} {
		if _, err := os.Stat(filepath.Join(pkg, f)); err == nil {
			t.Errorf("%s copied from outside the input folder", f)
		}
	}
	for i := 1; i <= 3; i++ {
		if c := readFile(t, filepath.Join(pkg, "item_00"+string(rune('0'+i)), "contents")); c != "" {
			t.Errorf("item %d contents = %q", i, c)
		}
	}
	if n := strings.Count(strings.Join(res.Warnings, "\n"), "fuera de la carpeta de archivos"); n != 3 {
		t.Errorf("warnings = %v", res.Warnings)
	}
}

func TestBuildLinkInsideFolderIsCopied(t *testing.T) {
	pkg, _ := buildIn(t, "filename,dc.title\nalias.pdf,A\n", func(dir string) {
		os.Symlink("a.pdf", filepath.Join(dir, "alias.pdf"))
	})
	if got := readFile(t, filepath.Join(pkg, "item_001", "alias.pdf")); got != "A" {
		t.Errorf("link inside the folder: %q", got)
	}
}

func TestBuildFilegroupBadNames(t *testing.T) {
	pkg, res := buildIn(t, "filename,dc.title,filegroup\n,T,g.tgz\n", func(dir string) {
		writeTgz(t, filepath.Join(dir, "g.tgz"), map[string]string{
			"g/bueno.txt":         "ok",
			`g/..\..\..\malo.exe`: "x", // leaves the item folder on Windows
			"g/con:stream":        "x",
			"g/salto\nlinea":      "x",
		})
	})
	if got := readFile(t, filepath.Join(pkg, "item_001", "contents")); got != "bueno.txt\n" {
		t.Errorf("contents = %q", got)
	}
	entries, _ := os.ReadDir(filepath.Join(pkg, "item_001"))
	if len(entries) != 3 { // bueno.txt, contents, dublin_core.xml
		t.Errorf("item holds %d files", len(entries))
	}
	if n := strings.Count(strings.Join(res.Warnings, "\n"), "nombre no válido"); n != 3 {
		t.Errorf("warnings = %v", res.Warnings)
	}
}

func TestBuildFilegroupSizeCap(t *testing.T) {
	old := maxFilegroupBytes
	maxFilegroupBytes = 10
	t.Cleanup(func() { maxFilegroupBytes = old })
	pkg, res := buildIn(t, "filename,dc.title,filegroup\n,T,g.tgz\n", func(dir string) {
		writeTgz(t, filepath.Join(dir, "g.tgz"), map[string]string{"g/grande.bin": strings.Repeat("x", 11)})
	})
	if _, err := os.Stat(filepath.Join(pkg, "item_001")); err == nil {
		t.Error("an archive over the cap must not produce the item")
	}
	if !hasMsg(res.Warnings, "descomprime más de") {
		t.Errorf("warnings = %v", res.Warnings)
	}
}

func TestXMLDropsControlCharacters(t *testing.T) {
	pkg, _ := buildIn(t, "filename,dc.title\na.pdf,\"Uno\x0bDos\x00\ttres\"\n", nil)
	got := readFile(t, filepath.Join(pkg, "item_001", "dublin_core.xml"))
	if !strings.Contains(got, ">UnoDos\ttres</dcvalue>") {
		t.Errorf("xml = %q", got)
	}
}
