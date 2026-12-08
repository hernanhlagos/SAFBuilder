package saf

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func hasMsg(list []string, sub string) bool {
	for _, s := range list {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func TestValidateSamples(t *testing.T) {
	dir := copySamples(t)
	v := ValidateCSV(filepath.Join(dir, "AAA_batch-metadata.csv"), "")
	// The sample has M/D/YYYY dates and "#N/A"/"None" placeholders.
	if !v.Valid() || v.Rows != 56 || len(v.Headers) != 6 || len(v.Warnings) != 2 || !hasMsg(v.Warnings, "50 fechas") || !hasMsg(v.Warnings, "4 celdas con valores como #N/A") || v.Charset != "UTF-8" {
		t.Errorf("valid sample: %v", v.Warnings)
	}
	v = ValidateCSV(filepath.Join(dir, "AAA_batch-metadata_8859.csv"), "")
	if v.Valid() || v.Charset == "UTF-8" || !hasMsg(v.Errors, "NO es UTF-8") {
		t.Errorf("8859 sample: %+v", v)
	}
	// The language sample has a second "filename" column holding titles,
	// which are not files.
	v = ValidateCSV(filepath.Join(dir, "AAA_batch-metadata-language.csv"), "")
	if !v.Valid() || len(v.MissingFiles) != 56 {
		t.Errorf("language sample: missing=%d %+v", len(v.MissingFiles), v.Warnings)
	}
}

func TestValidateMissingFiles(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.pdf"), "")
	writeFile(t, filepath.Join(dir, "g.tgz"), "")
	csv := filepath.Join(dir, "m.csv")
	writeFile(t, csv, "filename,filename__bundle:X,filegroup,dc.title\n"+
		"a.pdf||b.pdf__description:x,c.pdf,g.tgz,A\n"+
		"b.pdf,,h.tgz,B\n")

	v := ValidateCSV(csv, "")
	if !v.Valid() {
		t.Fatalf("errors: %v", v.Errors)
	}
	if got := strings.Join(v.MissingFiles, ","); got != "b.pdf,c.pdf,h.tgz" {
		t.Errorf("missing = %s", got)
	}
	if !hasMsg(v.Warnings, "3 archivos referenciados no están") {
		t.Errorf("warnings = %v", v.Warnings)
	}

	// With another input folder, everything is missing.
	other := t.TempDir()
	v = ValidateCSV(csv, other)
	if len(v.MissingFiles) != 5 {
		t.Errorf("missing with other dir = %v", v.MissingFiles)
	}
	// A folder with the file's name is not a file.
	os.Mkdir(filepath.Join(other, "a.pdf"), 0o755)
	if v = ValidateCSV(csv, other); len(v.MissingFiles) != 5 {
		t.Errorf("a folder counted as a file: %v", v.MissingFiles)
	}
}

func TestValidateManyMissingIsShortened(t *testing.T) {
	dir := t.TempDir()
	csv := filepath.Join(dir, "m.csv")
	var b strings.Builder
	b.WriteString("filename,dc.title\nok.pdf,T\n")
	writeFile(t, filepath.Join(dir, "ok.pdf"), "") // not all missing: a warning
	for _, n := range []string{"1", "2", "3", "4", "5", "6", "7", "8"} {
		b.WriteString(n + ".pdf,T\n")
	}
	writeFile(t, csv, b.String())
	v := ValidateCSV(csv, "")
	if len(v.MissingFiles) != 8 || !hasMsg(v.Warnings, "y 3 más") {
		t.Errorf("missing=%d warnings=%v", len(v.MissingFiles), v.Warnings)
	}
}

func TestValidateStructure(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "x"), "")
	writeFile(t, filepath.Join(dir, "x.tgz"), "")
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		writeFile(t, p, content)
		return p
	}
	cases := []struct {
		name, csv string
		valid     bool
		msg       string // expected in errors (invalid) or warnings (valid)
	}{
		{"no file column", "dc.title\nx\n", false, "Falta la columna obligatoria"},
		{"no metadata", "filename\nx\n", false, "no tiene columnas de metadatos"},
		{"headers only", "filename,dc.title\n", true, "solo tiene encabezados"},
		{"ignored columns", "filename,dc.title,Titulo,,notas\nx,y,z,w,v\n", true, "Titulo, (sin nombre), notas"},
		{"blank rows", "filename,dc.title\n,\n , \nx,y\n", true, "2 filas vacías"},
		{"bitstream column", "bitstream,dc.title\nx,y\nz,w\n", true, "1 archivos referenciados"},
		{"filegroup only", "filegroup,dc.title\nx.tgz,y\nz.tgz,w\n", true, "1 archivos referenciados"},
		{"no file found", "filename,dc.title\na,y\nb,w\n", false, "ninguno de los 2 archivos"},
		{"malformed", "filename,dc.title\n\"x,y\n\"\"z", false, "ninguno de los 1 archivos"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := ValidateCSV(write(strings.ReplaceAll(c.name, " ", "_")+".csv", c.csv), "")
			if v.Valid() != c.valid {
				t.Fatalf("valid = %v, errors %v", v.Valid(), v.Errors)
			}
			list := v.Warnings
			if !c.valid {
				list = v.Errors
			}
			if c.msg != "" && !hasMsg(list, c.msg) {
				t.Errorf("want %q in %v", c.msg, list)
			}
		})
	}
}

func TestValidateBadPaths(t *testing.T) {
	dir := t.TempDir()
	if v := ValidateCSV(filepath.Join(dir, "ghost.csv"), ""); v.Valid() {
		t.Error("missing CSV must be invalid")
	}
	if v := ValidateCSV(dir, ""); v.Valid() {
		t.Error("a folder is not a CSV")
	}
	csv := filepath.Join(dir, "m.csv")
	writeFile(t, csv, "filename,dc.title\na,b\n")
	if v := ValidateCSV(csv, filepath.Join(dir, "ghost")); v.Valid() || !hasMsg(v.Errors, "carpeta de archivos no existe") {
		t.Errorf("missing input dir: %+v", v)
	}
}
