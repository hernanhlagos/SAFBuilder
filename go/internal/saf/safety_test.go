package saf

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// project creates a CSV folder with two PDFs and returns the folder and
// the CSV path.
func project(t *testing.T, csv string) (string, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data")
	os.Mkdir(dir, 0o755)
	writeFile(t, filepath.Join(dir, "a.pdf"), "A")
	writeFile(t, filepath.Join(dir, "b.pdf"), "B")
	p := filepath.Join(dir, "m.csv")
	writeFile(t, p, csv)
	return dir, p
}

const simpleCSV = "filename,dc.title\na.pdf,A\nb.pdf,B\n"

// assertIntact fails if the user's CSV or PDFs were touched.
func assertIntact(t *testing.T, dir string) {
	t.Helper()
	for name, want := range map[string]string{"a.pdf": "A", "b.pdf": "B", "m.csv": simpleCSV} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(b) != want {
			t.Fatalf("user file %s was deleted or changed", name)
		}
	}
}

func TestOutputNeverDeletesUserFiles(t *testing.T) {
	cases := []struct {
		name string
		cfg  func(dir string) Config
	}{
		{"name .", func(d string) Config { return Config{OutputName: "."} }},
		{"name ..", func(d string) Config { return Config{OutputName: ".."} }},
		{"name ../x", func(d string) Config { return Config{OutputName: "../x"} }},
		{"absolute name", func(d string) Config { return Config{OutputName: d} }},
		{"output is the data folder", func(d string) Config {
			return Config{OutputDir: filepath.Dir(d), OutputName: filepath.Base(d)}
		}},
		{"output is a parent of the input", func(d string) Config {
			in := filepath.Join(d, "pdfs")
			os.Mkdir(in, 0o755)
			return Config{InputDir: in, OutputDir: filepath.Dir(d), OutputName: filepath.Base(d)}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir, csv := project(t, simpleCSV)
			cfg := c.cfg(dir)
			cfg.CSVFile = csv
			var l recorder
			res := Build(cfg, &l)
			if res.Success {
				t.Fatal("build must be refused")
			}
			if len(l.errors) != 1 {
				t.Errorf("errors = %v", l.errors)
			}
			assertIntact(t, dir)
		})
	}
}

func TestOutputViaSymlinkIsRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need extra rights on Windows")
	}
	dir, csv := project(t, simpleCSV)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Dir(dir), link); err != nil {
		t.Fatal(err)
	}
	res := Build(Config{CSVFile: csv, OutputDir: link, OutputName: "data"}, Silent)
	if res.Success {
		t.Fatal("output reaching the data folder through a symlink must be refused")
	}
	assertIntact(t, dir)
}

func TestExistingFolderThatIsNotSAFIsKept(t *testing.T) {
	dir, csv := project(t, simpleCSV)
	out := filepath.Join(dir, "Tesis")
	os.Mkdir(out, 0o755)
	writeFile(t, filepath.Join(out, "importante.docx"), "no borrar")

	res := Build(Config{CSVFile: csv, OutputName: "Tesis"}, Silent)
	if res.Success {
		t.Fatal("build into a non-SAF folder must fail")
	}
	if got := readFile(t, filepath.Join(out, "importante.docx")); got != "no borrar" {
		t.Error("existing file was deleted")
	}
}

func TestPreviousPackageIsReplaced(t *testing.T) {
	dir, csv := project(t, simpleCSV)
	old := filepath.Join(dir, DefaultOutputName, "item_099")
	os.MkdirAll(old, 0o755)
	writeFile(t, filepath.Join(old, "contents"), "viejo")

	res := Build(Config{CSVFile: csv}, Silent)
	if !res.Success {
		t.Fatal("build failed")
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("old item_099 was not removed")
	}
	if got := items(t, res.OutputDir); strings.Join(got, ",") != "item_001,item_002" {
		t.Errorf("items = %v", got)
	}
}

func TestBlankRowsAreSkipped(t *testing.T) {
	dir, csv := project(t, "filename,dc.title\na.pdf,A\n , \n,,\nb.pdf,B\n")
	_ = dir
	res := Build(Config{CSVFile: csv}, Silent)
	if !res.Success || res.ItemsProcessed != 2 {
		t.Fatalf("result = %+v", res)
	}
	// Item numbers follow CSV rows, so item_N is row N.
	if got := items(t, res.OutputDir); strings.Join(got, ",") != "item_001,item_004" {
		t.Errorf("items = %v", got)
	}
	if len(res.Warnings) != 2 || !strings.Contains(res.Warnings[0], "Fila 2: vacía") {
		t.Errorf("warnings = %v", res.Warnings)
	}
}

func TestFailedRowLeavesNoItem(t *testing.T) {
	dir, csv := project(t, "filename,filegroup,dc.title\na.pdf,,A\nb.pdf,broken.tgz,B\n")
	writeFile(t, filepath.Join(dir, "broken.tgz"), "this is not gzip")

	res := Build(Config{CSVFile: csv}, Silent)
	if !res.Success || res.ItemsProcessed != 1 {
		t.Fatalf("result = %+v", res)
	}
	if got := items(t, res.OutputDir); strings.Join(got, ",") != "item_001" {
		t.Errorf("items = %v; the failed row must not leave item_002", got)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "Fila 2: error") {
		t.Errorf("warnings = %v", res.Warnings)
	}
}

func TestDuplicateFileNames(t *testing.T) {
	dir, csv := project(t, "filename,dc.title\na.pdf||a.pdf||sub1/x.pdf||sub2/x.pdf,A\n")
	for _, sub := range []string{"sub1", "sub2"} {
		os.Mkdir(filepath.Join(dir, sub), 0o755)
		writeFile(t, filepath.Join(dir, sub, "x.pdf"), sub)
	}
	res := Build(Config{CSVFile: csv}, Silent)
	if !res.Success {
		t.Fatal("build failed")
	}
	item := filepath.Join(res.OutputDir, "item_001")
	if got := readFile(t, filepath.Join(item, "contents")); got != "a.pdf\nx.pdf\n" {
		t.Errorf("contents = %q", got)
	}
	if got := readFile(t, filepath.Join(item, "x.pdf")); got != "sub1" {
		t.Errorf("x.pdf = %q, want the first one (sub1)", got)
	}
	var dup int
	for _, w := range res.Warnings {
		if strings.Contains(w, "más de una vez") || strings.Contains(w, "dos archivos se llaman") {
			dup++
		}
	}
	if dup != 2 {
		t.Errorf("warnings = %v", res.Warnings)
	}
}

func TestPreviousZipNotReportedUnused(t *testing.T) {
	_, csv := project(t, simpleCSV)
	for run := 1; run <= 2; run++ {
		res := Build(Config{CSVFile: csv, Zip: true}, Silent)
		if !res.Success {
			t.Fatalf("run %d failed", run)
		}
		for _, w := range res.Warnings {
			if strings.Contains(w, ".zip") {
				t.Errorf("run %d: %s", run, w)
			}
		}
	}
}

func TestHeadersAnyCase(t *testing.T) {
	dir, csv := project(t, "FILENAME,Collection,FileGroup,DC.Title,dc.title,Titulo\na.pdf,123/4,g.tgz,X,Y,ignorada\n")
	writeTgz(t, filepath.Join(dir, "g.tgz"), map[string]string{"d/p1.jpg": "1"})
	res := Build(Config{CSVFile: csv}, Silent)
	if !res.Success || res.ItemsProcessed != 1 {
		t.Fatalf("result = %+v", res)
	}
	item := filepath.Join(res.OutputDir, "item_001")
	if got := readFile(t, filepath.Join(item, "contents")); got != "a.pdf\np1.jpg\n" {
		t.Errorf("contents = %q", got)
	}
	if got := readFile(t, filepath.Join(item, "collections")); got != "123/4\n" {
		t.Errorf("collections = %q", got)
	}
	dc := readFile(t, filepath.Join(item, "dublin_core.xml"))
	if strings.Contains(dc, "ignorada") {
		t.Error("ignored column written to XML")
	}
	if !strings.Contains(dc, `<dcvalue element="title">Y</dcvalue>`) {
		t.Errorf("dc.title missing:\n%s", dc)
	}
}

func TestItemWithoutFiles(t *testing.T) {
	_, csv := project(t, "filename,dc.title\n,Solo metadatos\na.pdf,A\nb.pdf,B\n")
	res := Build(Config{CSVFile: csv}, Silent)
	if !res.Success || res.ItemsProcessed != 3 {
		t.Fatalf("result = %+v", res)
	}
	if got := readFile(t, filepath.Join(res.OutputDir, "item_001", "contents")); got != "" {
		t.Errorf("contents = %q, want empty", got)
	}
}

func TestHeadersOnlyCSV(t *testing.T) {
	dir, csv := project(t, "filename,dc.title\n")
	res := Build(Config{CSVFile: csv}, Silent)
	if !res.Success || res.ItemsProcessed != 0 {
		t.Fatalf("result = %+v", res)
	}
	// a.pdf and b.pdf are reported as unused.
	if len(res.Warnings) != 2 {
		t.Errorf("warnings = %v", res.Warnings)
	}
	_ = dir
}

func TestBuildBadInputs(t *testing.T) {
	dir, csv := project(t, simpleCSV)
	cases := map[string]Config{
		"no CSV":           {},
		"missing CSV":      {CSVFile: filepath.Join(dir, "ghost.csv")},
		"CSV is a folder":  {CSVFile: dir},
		"missing inputDir": {CSVFile: csv, InputDir: filepath.Join(dir, "ghost")},
		"bad name":         {CSVFile: csv, OutputName: "a/b"},
	}
	for name, cfg := range cases {
		var l recorder
		if res := Build(cfg, &l); res.Success || len(l.errors) != 1 {
			t.Errorf("%s: success=%v errors=%v", name, res.Success, l.errors)
		}
	}
	if res := Build(Config{CSVFile: csv}, nil); !res.Success {
		t.Error("nil listener must work")
	}
}

func TestUnicodeFileNames(t *testing.T) {
	dir, _ := project(t, simpleCSV)
	writeFile(t, filepath.Join(dir, "Canción ñandú #1.pdf"), "U")
	csv := filepath.Join(dir, "u.csv")
	writeFile(t, csv, "filename,dc.title\nCanción ñandú #1.pdf,Título con tildes\n")
	res := Build(Config{CSVFile: csv, OutputName: "Salida ñ"}, Silent)
	if !res.Success || res.ItemsProcessed != 1 {
		t.Fatalf("result = %+v", res)
	}
	item := filepath.Join(res.OutputDir, "item_001")
	if got := readFile(t, filepath.Join(item, "Canción ñandú #1.pdf")); got != "U" {
		t.Error("unicode file not copied")
	}
	if !strings.Contains(readFile(t, filepath.Join(item, "dublin_core.xml")), "Título con tildes") {
		t.Error("unicode metadata lost")
	}
}

func TestListenerEvents(t *testing.T) {
	_, csv := project(t, simpleCSV)
	var l progressRecorder
	res := Build(Config{CSVFile: csv}, &l)
	if !res.Success {
		t.Fatal("build failed")
	}
	if l.completed != 1 {
		t.Errorf("OnComplete called %d times", l.completed)
	}
	if l.pcts[0] != 0 || l.pcts[len(l.pcts)-1] != 100 {
		t.Errorf("progress must go from 0 to 100: %v", l.pcts)
	}
	for i := 1; i < len(l.pcts); i++ {
		if l.pcts[i] < l.pcts[i-1] {
			t.Errorf("progress went backwards: %v", l.pcts)
		}
	}
}

func TestZipMatchesFolder(t *testing.T) {
	_, csv := project(t, simpleCSV)
	res := Build(Config{CSVFile: csv, Zip: true}, Silent)
	zr, err := zip.OpenReader(res.ZipFile)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	files := 0
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		files++
		rc, _ := f.Open()
		got, _ := io.ReadAll(rc)
		rc.Close()
		rel := strings.TrimPrefix(f.Name, DefaultOutputName+"/")
		want := readFile(t, filepath.Join(res.OutputDir, filepath.FromSlash(rel)))
		if string(got) != want {
			t.Errorf("%s differs between ZIP and folder", f.Name)
		}
	}
	if files != 6 { // 2 items × (dublin_core.xml, contents, pdf)
		t.Errorf("zip files = %d, want 6", files)
	}
}

func TestManyRows(t *testing.T) {
	dir, _ := project(t, simpleCSV)
	var b strings.Builder
	b.WriteString("filename,dc.title,dc.subject\n")
	for i := 1; i <= 1500; i++ {
		fmt.Fprintf(&b, "a.pdf,Título %d,a||b||c\n", i)
	}
	csv := filepath.Join(dir, "big.csv")
	writeFile(t, csv, b.String())
	res := Build(Config{CSVFile: csv}, Silent)
	if !res.Success || res.ItemsProcessed != 1500 {
		t.Fatalf("result = %+v", res)
	}
	if got := readFile(t, filepath.Join(res.OutputDir, "item_1500", "contents")); got != "a.pdf\n" {
		t.Errorf("item_1500 contents = %q", got)
	}
}

func TestFilegroupDetails(t *testing.T) {
	dir, csv := project(t, "filename,filegroup__bundle:IMAGES,dc.title\na.pdf,g.tgz,A\nb.pdf,missing.tgz,B\n")
	writeTgz(t, filepath.Join(dir, "g.tgz"), map[string]string{
		"./scans/p1.jpg":    "1",
		"./scans/p3.jpg":    "3",
		"./scans/p20.jpg":   "20",
		"./scans/sub/x.jpg": "deep: skipped",
		"./scans/.htaccess": "skipped",
		"root.txt":          "shallow: skipped",
		"other/p2.jpg":      "2",
	})
	res := Build(Config{CSVFile: csv}, Silent)
	if !res.Success || res.ItemsProcessed != 2 {
		t.Fatalf("result = %+v", res)
	}
	want := "a.pdf\np20.jpg\tbundle:IMAGES\np3.jpg\tbundle:IMAGES\np2.jpg\tbundle:IMAGES\np1.jpg\tbundle:IMAGES\n"
	if got := readFile(t, filepath.Join(res.OutputDir, "item_001", "contents")); got != want {
		t.Errorf("contents:\n%q\nwant:\n%q", got, want)
	}
	found := false
	for _, w := range res.Warnings {
		if strings.Contains(w, "Fila 2: archivo filegroup no encontrado") {
			found = true
		}
		if strings.Contains(w, "no referenciado en el CSV: g.tgz") {
			t.Errorf("used archive reported: %s", w)
		}
	}
	if !found {
		t.Errorf("missing filegroup not warned: %v", res.Warnings)
	}
}

type progressRecorder struct {
	pcts      []int
	completed int
}

func (p *progressRecorder) OnProgress(_ string, pct int) { p.pcts = append(p.pcts, pct) }
func (p *progressRecorder) OnWarning(string)             {}
func (p *progressRecorder) OnError(string)               {}
func (p *progressRecorder) OnComplete(Result)            { p.completed++ }
