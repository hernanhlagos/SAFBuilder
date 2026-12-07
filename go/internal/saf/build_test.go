package saf

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// sampleDir is the sample data shared with the Java version.
var sampleDir = filepath.Join("..", "..", "..", "src", "sample_data")

// copySamples copies the sample data into a temp dir so tests never write
// into the source tree.
func copySamples(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	entries, err := os.ReadDir(sampleDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Type().IsRegular() {
			if err := copyFile(filepath.Join(sampleDir, e.Name()), filepath.Join(dst, e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	return dst
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func items(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "item_") {
			out = append(out, e.Name())
		}
	}
	return out
}

func TestBuildDefaultOutput(t *testing.T) {
	dir := copySamples(t)
	res := Build(Config{CSVFile: filepath.Join(dir, "AAA_batch-metadata.csv")}, Silent)
	if !res.Success {
		t.Fatal("build failed")
	}
	if res.ItemsProcessed != 56 {
		t.Errorf("items = %d, want 56", res.ItemsProcessed)
	}
	if filepath.Base(res.OutputDir) != DefaultOutputName {
		t.Errorf("output dir = %s", res.OutputDir)
	}
	its := items(t, res.OutputDir)
	if len(its) != 56 {
		t.Fatalf("item dirs = %d, want 56", len(its))
	}
	for _, it := range its {
		for _, f := range []string{"dublin_core.xml", "contents"} {
			info, err := os.Stat(filepath.Join(res.OutputDir, it, f))
			if err != nil || info.Size() == 0 {
				t.Errorf("%s/%s missing or empty", it, f)
			}
		}
	}
	if len(res.Warnings) != 0 {
		t.Errorf("unexpected warnings: %v", res.Warnings)
	}
}

// The expected text is what the Java version (2.0.0) writes for this row.
func TestBuildMatchesJavaOutput(t *testing.T) {
	dir := copySamples(t)
	res := Build(Config{CSVFile: filepath.Join(dir, "AAA_batch-metadata.csv")}, Silent)
	item := filepath.Join(res.OutputDir, "item_002")

	wantXML := `<?xml version="1.0" encoding="UTF-8"?>
<dublin_core>
  <dcvalue element="title">Alaska</dcvalue>
  <dcvalue element="contributor">Sean Parnell</dcvalue>
  <dcvalue element="date" qualifier="issued">12/3/59</dcvalue>
  <dcvalue element="description">the last frontier</dcvalue>
  <dcvalue element="format" qualifier="extent">626,932</dcvalue>

</dublin_core>`
	if got := readFile(t, filepath.Join(item, "dublin_core.xml")); got != wantXML {
		t.Errorf("dublin_core.xml:\n%s\nwant:\n%s", got, wantXML)
	}
	if got := readFile(t, filepath.Join(item, "contents")); got != "Alaska.pdf\n" {
		t.Errorf("contents = %q", got)
	}
	if _, err := os.Stat(filepath.Join(item, "Alaska.pdf")); err != nil {
		t.Error("Alaska.pdf not copied")
	}
}

func TestBuildLanguageTag(t *testing.T) {
	dir := copySamples(t)
	res := Build(Config{CSVFile: filepath.Join(dir, "AAA_batch-metadata-language.csv")}, Silent)
	if !res.Success {
		t.Fatal("build failed")
	}
	got := readFile(t, filepath.Join(res.OutputDir, "item_001", "dublin_core.xml"))
	if !strings.Contains(got, `<dcvalue element="title" language="en">Alabama</dcvalue>`) {
		t.Errorf("language attribute missing:\n%s", got)
	}
}

func TestBuildCustomNameDirsAndZip(t *testing.T) {
	dir := copySamples(t)
	out := t.TempDir()
	res := Build(Config{
		CSVFile:    filepath.Join(dir, "AAA_batch-metadata.csv"),
		InputDir:   dir,
		OutputDir:  out,
		OutputName: "MiPaquete",
		Zip:        true,
	}, Silent)
	if !res.Success {
		t.Fatal("build failed")
	}
	if res.OutputDir != filepath.Join(out, "MiPaquete") {
		t.Errorf("output dir = %s", res.OutputDir)
	}
	if res.ZipFile != filepath.Join(out, "MiPaquete.zip") {
		t.Fatalf("zip = %s", res.ZipFile)
	}
	zr, err := zip.OpenReader(res.ZipFile)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
	}
	for _, want := range []string{"MiPaquete/", "MiPaquete/item_001/", "MiPaquete/item_001/dublin_core.xml", "MiPaquete/item_001/Alabama.pdf"} {
		if !names[want] {
			t.Errorf("zip missing %s", want)
		}
	}
}

func TestBuildRejectsNonUTF8(t *testing.T) {
	dir := copySamples(t)
	var l recorder
	res := Build(Config{CSVFile: filepath.Join(dir, "AAA_batch-metadata_8859.csv")}, &l)
	if res.Success {
		t.Fatal("non-UTF-8 CSV must fail")
	}
	if len(l.errors) != 1 || !strings.Contains(l.errors[0], "no es UTF-8") {
		t.Errorf("errors = %v", l.errors)
	}
}

func TestBuildFeatures(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.pdf"), "A")
	writeFile(t, filepath.Join(dir, "b.pdf"), "B")
	writeFile(t, filepath.Join(dir, "unused.txt"), "x")
	writeTgz(t, filepath.Join(dir, "group.tgz"), map[string]string{
		"pages/page2.jpg":  "2",
		"pages/page10.jpg": "10",
		"pages/.htaccess":  "deny",
		"top.txt":          "skipped: not one folder deep",
	})
	// BOM + quoted values + non-dc schema + multi-values + params + collections
	csvText := "\ufefffilename__bundle:ORIGINAL,filegroup__bundle:IMAGES,dc.title,dc.subject[es],local.note,collection\n" +
		`" a.pdf__description:first || b.pdf || missing.pdf ",group.tgz,"Uno & <dos>","x||y",nota "con" comillas,123/1||123/2` + "\n"
	writeFile(t, filepath.Join(dir, "m.csv"), csvText)

	res := Build(Config{CSVFile: filepath.Join(dir, "m.csv")}, Silent)
	if !res.Success || res.ItemsProcessed != 1 {
		t.Fatalf("result = %+v", res)
	}
	item := filepath.Join(res.OutputDir, "item_001")

	wantContents := "a.pdf\tdescription:first\tbundle:ORIGINAL\n" +
		"b.pdf\tbundle:ORIGINAL\n" +
		"page10.jpg\tbundle:IMAGES\n" +
		"page2.jpg\tbundle:IMAGES\n"
	if got := readFile(t, filepath.Join(item, "contents")); got != wantContents {
		t.Errorf("contents:\n%q\nwant:\n%q", got, wantContents)
	}
	for _, f := range []string{"a.pdf", "b.pdf", "page2.jpg", "page10.jpg"} {
		if _, err := os.Stat(filepath.Join(item, f)); err != nil {
			t.Errorf("%s not copied", f)
		}
	}
	if _, err := os.Stat(filepath.Join(item, ".htaccess")); err == nil {
		t.Error(".htaccess must be skipped")
	}

	dc := readFile(t, filepath.Join(item, "dublin_core.xml"))
	for _, want := range []string{
		`<dcvalue element="title">Uno &amp; &lt;dos&gt;</dcvalue>`,
		`<dcvalue element="subject" language="es">x</dcvalue>`,
		`<dcvalue element="subject" language="es">y</dcvalue>`,
	} {
		if !strings.Contains(dc, want) {
			t.Errorf("dublin_core.xml missing %s:\n%s", want, dc)
		}
	}
	local := readFile(t, filepath.Join(item, "metadata_local.xml"))
	if !strings.Contains(local, `<dublin_core schema="local">`) || !strings.Contains(local, `<dcvalue element="note">nota "con" comillas</dcvalue>`) {
		t.Errorf("metadata_local.xml:\n%s", local)
	}
	if got := readFile(t, filepath.Join(item, "collections")); got != "123/1\n123/2\n" {
		t.Errorf("collections = %q", got)
	}

	sort.Strings(res.Warnings)
	want := []string{
		"Archivo no referenciado en el CSV: unused.txt",
		"Fila 1: archivo no encontrado: " + filepath.Join(dir, "missing.pdf"),
	}
	if strings.Join(res.Warnings, "|") != strings.Join(want, "|") {
		t.Errorf("warnings = %v, want %v", res.Warnings, want)
	}
}

func TestConfigNormalize(t *testing.T) {
	if _, err := (Config{}).Normalize(); err == nil {
		t.Error("empty CSV path must fail")
	}
	if _, err := (Config{CSVFile: filepath.Join(t.TempDir(), "ghost.csv")}).Normalize(); err == nil {
		t.Error("missing CSV must fail")
	}
	dir := copySamples(t)
	c, err := Config{CSVFile: filepath.Join(dir, "AAA_batch-metadata.csv")}.Normalize()
	if err != nil {
		t.Fatal(err)
	}
	if c.OutputName != DefaultOutputName || c.InputDir != dir || c.OutputDir != dir {
		t.Errorf("defaults = %+v", c)
	}
}

func TestGenerateManifest(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "b.pdf"), "")
	writeFile(t, filepath.Join(dir, "a.pdf"), "")
	writeFile(t, filepath.Join(dir, ".DS_Store"), "")
	n, err := GenerateManifest(filepath.Join(dir, "manifest.csv"))
	if err != nil || n != 2 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	want := "filename,dc.title,dc.contributor.author,dc.date.issued,dc.description.abstract,dc.subject\na.pdf\nb.pdf\n"
	if got := readFile(t, filepath.Join(dir, "manifest.csv")); got != want {
		t.Errorf("manifest:\n%q", got)
	}
}

type recorder struct{ errors, warnings []string }

func (r *recorder) OnProgress(string, int) {}
func (r *recorder) OnWarning(m string)     { r.warnings = append(r.warnings, m) }
func (r *recorder) OnError(m string)       { r.errors = append(r.errors, m) }
func (r *recorder) OnComplete(Result)      {}

func writeTgz(t *testing.T, path string, files map[string]string) {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
	writeFile(t, path, buf.String())
}
