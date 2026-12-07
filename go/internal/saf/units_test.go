package saf

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

func TestValidateOutputName(t *testing.T) {
	valid := []string{"", "SimpleArchiveFormat", "Mi Paquete", "paquete-2024_v1", "ñandú", "a.b", "x"}
	invalid := []string{
		".", "..", "a/b", `a\b`, "../x", "/abs", "x/..", " lead", "trail ", "dot.",
		"a:b", "a*b", "a?b", `a"b`, "a<b", "a>b", "a|b", "tab\tname", "line\nbreak", "\x00",
	}
	for _, n := range valid {
		if err := ValidateOutputName(n); err != nil {
			t.Errorf("%q rejected: %v", n, err)
		}
	}
	for _, n := range invalid {
		if err := ValidateOutputName(n); err == nil {
			t.Errorf("%q accepted", n)
		}
	}
}

func FuzzValidateOutputName(f *testing.F) {
	for _, s := range []string{"ok", ".", "..", "a/b", `..\x`, "C:", " x"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, name string) {
		if ValidateOutputName(name) != nil || name == "" {
			return
		}
		// An accepted name always stays a direct child of the output folder.
		base := filepath.Join("base", "dir")
		if got := filepath.Dir(filepath.Join(base, name)); got != base {
			t.Fatalf("name %q escapes the output folder: %s", name, got)
		}
		if filepath.Base(filepath.Join(base, name)) != name {
			t.Fatalf("name %q is changed by path cleaning", name)
		}
	})
}

func TestIsWithin(t *testing.T) {
	sep := string(filepath.Separator)
	cases := []struct {
		dir, p string
		want   bool
	}{
		{"/a/b", "/a/b", true},
		{"/a/b", "/a/b/c", true},
		{"/a/b", "/a/b/c/d.csv", true},
		{"/a/b", "/a", false},
		{"/a/b", "/a/bc", false},
		{"/a/b", "/a/c/b", false},
		{"/a/b", "/a/b/..foo", true},
		{"/a/b", "/x", false},
	}
	for _, c := range cases {
		dir := filepath.FromSlash(c.dir)
		p := filepath.FromSlash(c.p)
		if got := isWithin(dir, p); got != c.want {
			t.Errorf("isWithin(%s, %s) = %v, want %v (sep %s)", dir, p, got, c.want, sep)
		}
	}
}

func TestRealPathResolvesSymlinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need extra rights on Windows")
	}
	root := t.TempDir()
	target := filepath.Join(root, "real")
	os.Mkdir(target, 0o755)
	link := filepath.Join(root, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	want := realPath(target)
	if got := realPath(link); got != want {
		t.Errorf("realPath(link) = %s, want %s", got, want)
	}
	// A missing last element keeps its name under the resolved parent.
	if got := realPath(filepath.Join(link, "missing")); got != filepath.Join(want, "missing") {
		t.Errorf("realPath(link/missing) = %s", got)
	}
}

func TestClassifyColumn(t *testing.T) {
	cases := map[string]columnKind{
		"filename":                  colFile,
		"FILENAME":                  colFile,
		" bitstream ":               colFile,
		"Bitstreams":                colFile,
		"filename__bundle:ORIGINAL": colFileWithParams,
		"BITSTREAM__primary:true":   colFileWithParams,
		"filegroup":                 colFilegroup,
		"FileGroup__bundle:IMAGES":  colFilegroup,
		"collection":                colCollection,
		"Collections":               colCollection,
		"dc.title":                  colMetadata,
		"dc.title[en]":              colMetadata,
		"dc.description.abstract":   colMetadata,
		"dc.description.abstract[]": colMetadata,
		"local.note[es_CL]":         colMetadata,
		"dc":                        colIgnored,
		"titulo":                    colIgnored,
		"":                          colIgnored,
		"dc.":                       colIgnored,
		".title":                    colIgnored,
		"a.b.c.d":                   colIgnored,
		"dc.title [en]":             colIgnored,
		"filenames":                 colIgnored,
		"dc.contributor.author[en":  colIgnored,
	}
	for h, want := range cases {
		if got := classifyColumn(h); got != want {
			t.Errorf("classifyColumn(%q) = %d, want %d", h, got, want)
		}
	}
}

func TestContentsRow(t *testing.T) {
	cases := []struct{ file, local, global, want string }{
		{"a.pdf", "", "", "a.pdf"},
		{"a.pdf", "description:x", "", "a.pdf\tdescription:x"},
		{"a.pdf", "", "bundle:ORIGINAL", "a.pdf\tbundle:ORIGINAL"},
		{"a.pdf", "description:x__primary:true", "bundle:B", "a.pdf\tdescription:x\tprimary:true\tbundle:B"},
		{"a.pdf", " p1 ____ p2 ", "", "a.pdf\tp1\tp2"},
	}
	for _, c := range cases {
		if got := contentsRow(c.file, c.local, c.global); got != c.want {
			t.Errorf("contentsRow(%q,%q,%q) = %q, want %q", c.file, c.local, c.global, got, c.want)
		}
	}
}

func TestEscaping(t *testing.T) {
	if got := escapeText(`a & b < c > d "e" 'f'`); got != `a &amp; b &lt; c &gt; d "e" 'f'` {
		t.Errorf("escapeText = %s", got)
	}
	if got := escapeAttr(`a&"<>`); got != `a&amp;&quot;&lt;&gt;` {
		t.Errorf("escapeAttr = %s", got)
	}
}

func TestXMLWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "m.xml")
	x, err := newXMLWriter(path, "local")
	if err != nil {
		t.Fatal(err)
	}
	x.writeField("local.note", "uno||  ||dos ")
	x.writeField("local.description.abstract[es]", "resumen")
	x.writeField("local.type", "   ")
	x.writeField("local.title[]", "vacío")
	if err := x.close(); err != nil {
		t.Fatal(err)
	}
	want := `<?xml version="1.0" encoding="UTF-8"?>
<dublin_core schema="local">
  <dcvalue element="note">uno</dcvalue>
  <dcvalue element="note">dos</dcvalue>
  <dcvalue element="description" qualifier="abstract" language="es">resumen</dcvalue>
  <dcvalue element="title" language="">vacío</dcvalue>

</dublin_core>`
	if got := readFile(t, path); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	// "dc" (any case) has no schema attribute.
	path2 := filepath.Join(t.TempDir(), "dc.xml")
	x2, _ := newXMLWriter(path2, "DC")
	x2.close()
	if got := readFile(t, path2); !strings.Contains(got, "<dublin_core>\n") {
		t.Errorf("dc root: %s", got)
	}
}

func TestReadCSV(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		writeFile(t, p, content)
		return p
	}

	t.Run("BOM, CRLF, quoted newline, ragged rows, blank lines", func(t *testing.T) {
		p := write("a.csv", "\ufefffilename,dc.title\r\na.pdf,\"línea 1\nlínea 2\"\r\n\r\nb.pdf\r\nc.pdf,t,extra\r\n")
		d, err := ReadCSV(p, false)
		if err != nil {
			t.Fatal(err)
		}
		if d.Headers[0] != "filename" {
			t.Errorf("BOM not removed: %q", d.Headers[0])
		}
		if len(d.Rows) != 3 {
			t.Fatalf("rows = %d, want 3: %q", len(d.Rows), d.Rows)
		}
		if d.Rows[0][1] != "línea 1\nlínea 2" || len(d.Rows[1]) != 1 || len(d.Rows[2]) != 3 {
			t.Errorf("rows = %q", d.Rows)
		}
	})
	t.Run("trim", func(t *testing.T) {
		p := write("b.csv", " filename , dc.title \n a.pdf , T \n")
		d, _ := ReadCSV(p, true)
		if d.Headers[0] != "filename" || d.Rows[0][1] != "T" {
			t.Errorf("not trimmed: %q %q", d.Headers, d.Rows)
		}
		d, _ = ReadCSV(p, false)
		if d.Headers[0] != " filename " {
			t.Errorf("trimmed without asking: %q", d.Headers)
		}
	})
	t.Run("lazy quotes", func(t *testing.T) {
		p := write("c.csv", "filename,dc.title\na.pdf,dice \"hola\" y sigue\n")
		d, err := ReadCSV(p, false)
		if err != nil || d.Rows[0][1] != `dice "hola" y sigue` {
			t.Errorf("err=%v rows=%q", err, d)
		}
	})
	t.Run("empty file", func(t *testing.T) {
		if _, err := ReadCSV(write("d.csv", ""), false); err == nil {
			t.Error("empty CSV must fail")
		}
	})
	t.Run("missing file", func(t *testing.T) {
		if _, err := ReadCSV(filepath.Join(dir, "ghost.csv"), false); err == nil {
			t.Error("missing CSV must fail")
		}
	})
}

func FuzzReadCSV(f *testing.F) {
	f.Add([]byte("filename,dc.title\na.pdf,x\n"))
	f.Add([]byte("\"unterminated\n"))
	f.Add([]byte{0xEF, 0xBB, 0xBF})
	f.Fuzz(func(t *testing.T, data []byte) {
		p := filepath.Join(t.TempDir(), "f.csv")
		os.WriteFile(p, data, 0o644)
		ReadCSV(p, true) // must not panic
		ValidateCSV(p, "")
	})
}

func TestDetectCharset(t *testing.T) {
	cases := []struct {
		name string
		data []byte
		utf8 bool
	}{
		{"empty", nil, true},
		{"ascii", []byte("filename,dc.title\na.pdf,x\n"), true},
		{"utf8", []byte("título,ñandú\n"), true},
		{"utf8 BOM", append([]byte{0xEF, 0xBB, 0xBF}, "título\n"...), true},
		{"latin1", []byte("t\xedtulo,\xf1and\xfa, canci\xf3n, informaci\xf3n de la regi\xf3n\n"), false},
	}
	for _, c := range cases {
		got := detectCharsetBytes(c.data)
		if IsUTF8(got) != c.utf8 {
			t.Errorf("%s: detected %q", c.name, got)
		}
	}
	if _, err := DetectCharset(filepath.Join(t.TempDir(), "ghost")); err == nil {
		t.Error("missing file must fail")
	}
}

func TestAlphanumCompare(t *testing.T) {
	cases := []struct {
		a, b string
		sign int
	}{
		{"a", "a", 0},
		{"a2", "a10", -1},
		{"a10", "a2", 1},
		{"page9.jpg", "page10.jpg", -1},
		{"x", "xy", -1},
		{"10", "9", 1},
		{"abc", "abd", -1},
	}
	for _, c := range cases {
		got := alphanumCompare(c.a, c.b)
		if (got < 0 && c.sign >= 0) || (got > 0 && c.sign <= 0) || (got == 0 && c.sign != 0) {
			t.Errorf("compare(%q,%q) = %d, want sign %d", c.a, c.b, got, c.sign)
		}
	}
	in := []string{"item10", "item2", "item1", "a", "item02b"}
	sort.Slice(in, func(i, j int) bool { return alphanumLess(in[i], in[j]) })
	if got := strings.Join(in, " "); got != "a item1 item2 item02b item10" {
		t.Errorf("sorted = %s", got)
	}
}

func TestCheckOutputFolder(t *testing.T) {
	root := t.TempDir()
	if s := CheckOutputFolder(filepath.Join(root, "missing")); s != OutputMissing {
		t.Errorf("missing: %d", s)
	}
	file := filepath.Join(root, "file")
	writeFile(t, file, "x")
	if s := CheckOutputFolder(file); s != OutputIsFile {
		t.Errorf("file: %d", s)
	}
	empty := filepath.Join(root, "empty")
	os.Mkdir(empty, 0o755)
	if s := CheckOutputFolder(empty); s != OutputSAF {
		t.Errorf("empty dir: %d", s)
	}
	saf := filepath.Join(root, "saf")
	os.MkdirAll(filepath.Join(saf, "item_001"), 0o755)
	os.MkdirAll(filepath.Join(saf, "item_1234"), 0o755)
	writeFile(t, filepath.Join(saf, ".DS_Store"), "")
	if s := CheckOutputFolder(saf); s != OutputSAF {
		t.Errorf("saf dir: %d", s)
	}
	for name, setup := range map[string]func(string){
		"loose file":  func(d string) { writeFile(t, filepath.Join(d, "tesis.pdf"), "x") },
		"other dir":   func(d string) { os.Mkdir(filepath.Join(d, "fotos"), 0o755) },
		"item prefix": func(d string) { os.Mkdir(filepath.Join(d, "item_abc"), 0o755) },
		"hidden dir":  func(d string) { os.Mkdir(filepath.Join(d, ".git"), 0o755) },
	} {
		d := filepath.Join(root, strings.ReplaceAll(name, " ", "_"))
		os.MkdirAll(filepath.Join(d, "item_001"), 0o755)
		setup(d)
		if s := CheckOutputFolder(d); s != OutputNotSAF {
			t.Errorf("%s: %d, want OutputNotSAF", name, s)
		}
	}
}

func TestIsBlankRow(t *testing.T) {
	if !isBlankRow(nil) || !isBlankRow([]string{"", "  ", "\t"}) {
		t.Error("blank rows not detected")
	}
	if isBlankRow([]string{"", "x"}) {
		t.Error("non-blank row reported blank")
	}
}

func TestListNames(t *testing.T) {
	if got := listNames([]string{"a", "b"}); got != "a, b" {
		t.Errorf("got %s", got)
	}
	if got := listNames([]string{"1", "2", "3", "4", "5", "6", "7"}); got != "1, 2, 3, 4, 5 y 2 más" {
		t.Errorf("got %s", got)
	}
}
