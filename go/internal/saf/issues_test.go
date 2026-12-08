package saf

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// issuesOf validates content (with a.pdf next to it) and returns the issues
// keyed "row,col".
func issuesOf(t *testing.T, content string) (Validation, map[[2]int]Issue) {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.pdf"), "")
	csv := filepath.Join(dir, "m.csv")
	writeFile(t, csv, content)
	v := ValidateCSV(csv, "")
	m := map[[2]int]Issue{}
	for _, is := range v.Issues {
		m[[2]int{is.Row, is.Col}] = is
	}
	return v, m
}

func TestIssuesClean(t *testing.T) {
	v, m := issuesOf(t, "filename,dc.title,dc.date.issued,dc.title.alternative,dcterms.foo\na.pdf,A,2024-03-01,,x\n")
	if len(m) != 0 || len(v.Warnings) != 0 {
		t.Errorf("issues = %v, warnings = %v", v.Issues, v.Warnings)
	}
}

func TestIssuesHeaders(t *testing.T) {
	v, m := issuesOf(t, "filename,dc.titel,dc.date.issud,dc.date,notas,dc.contributor,dc.contributor,dc.coverage\na.pdf,A,x,2024,n,c,d,e\n")
	for col, want := range map[int]string{
		1: "«titel» no es un elemento",
		2: "«issud» no es un calificador de dc.date",
		4: "Columna ignorada",
		6: "ya está en la columna 6",
		7: "dc.coverage necesita un calificador",
	} {
		if is, ok := m[[2]int{HeaderRow, col}]; !ok || !strings.Contains(is.Msg, want) {
			t.Errorf("header %d: %+v, want %q", col, is, want)
		}
	}
	if m[[2]int{HeaderRow, 4}].Severity != SeverityInfo || m[[2]int{HeaderRow, 1}].Severity != SeverityWarning {
		t.Error("ignored columns are info, unknown terms warnings")
	}
	if _, ok := m[[2]int{HeaderRow, 3}]; ok {
		t.Error("dc.date alone is valid")
	}
	if !hasMsg(v.Warnings, "no reconoce: dc.titel, dc.date.issud, dc.coverage") || !hasMsg(v.Warnings, "repetidos: dc.contributor") {
		t.Errorf("warnings = %v", v.Warnings)
	}
}

func TestIssuesRows(t *testing.T) {
	v, m := issuesOf(t, "filename,dc.title[es],dc.title[en],dc.date.issued\n"+
		"a.pdf,,English,2024-02-30\n"+ // titled in one language; impossible date
		",,,\n"+
		"a.pdf,,,1999||12/3/59\n"+ // no title; second date bad
		"a.pdf,T,,2024-01-15T10:30:00Z\n")
	if is, ok := m[[2]int{0, 3}]; !ok || !strings.Contains(is.Msg, "2024-02-30") {
		t.Errorf("impossible date: %+v", is)
	}
	if _, ok := m[[2]int{0, 1}]; ok {
		t.Error("a title in any language counts")
	}
	if is := m[[2]int{1, WholeRow}]; is.Severity != SeverityInfo || !strings.Contains(is.Msg, "Fila vacía") {
		t.Errorf("blank row: %+v", is)
	}
	if is, ok := m[[2]int{2, 1}]; !ok || !strings.Contains(is.Msg, "Sin título") {
		t.Errorf("untitled: %+v", is)
	}
	if is, ok := m[[2]int{2, 3}]; !ok || !strings.Contains(is.Msg, "12/3/59") {
		t.Errorf("second date: %+v", is)
	}
	if _, ok := m[[2]int{3, 3}]; ok {
		t.Error("full ISO timestamp is valid")
	}
	if !hasMsg(v.Warnings, "1 filas sin dc.title") || !hasMsg(v.Warnings, "2 fechas no usan el formato AAAA-MM-DD (fila 1: 2024-02-30)") {
		t.Errorf("warnings = %v", v.Warnings)
	}
}

func TestIssuesFiles(t *testing.T) {
	v, m := issuesOf(t, "filename,dc.title\n"+
		"a.pdf||a.pdf,A\n"+
		"b.pdf,B\n"+
		"../a.pdf,C\n"+
		"b.pdf__bundle:X,D\n")
	if is := m[[2]int{0, 0}]; !strings.Contains(is.Msg, "aparece dos veces") {
		t.Errorf("repeated in cell: %+v", is)
	}
	for _, row := range []int{1, 3} {
		if is := m[[2]int{row, 0}]; !strings.Contains(is.Msg, "No se encontró b.pdf") {
			t.Errorf("row %d: %+v", row, is)
		}
	}
	if is := m[[2]int{2, 0}]; !strings.Contains(is.Msg, "fuera de la carpeta") {
		t.Errorf("outside: %+v", is)
	}
	if is := m[[2]int{2, 0}]; is.Severity != SeverityError {
		t.Errorf("a path leaving the folder must be an error: %+v", is)
	}
	if strings.Join(v.MissingFiles, ",") != "b.pdf" {
		t.Errorf("missing = %v (paths outside are not looked up)", v.MissingFiles)
	}
	if v.Valid() || !hasMsg(v.Errors, "1 celdas de archivos o colecciones salen") {
		t.Errorf("errors = %v", v.Errors)
	}
}

func TestValidISODate(t *testing.T) {
	for s, want := range map[string]bool{
		"2024": true, "2024-03": true, "2024-03-01": true, "2024-03-01T10:00": true,
		"2024-03-01T10:00:00.5+03:00": true, "2024-13": false, "2024-02-30": false,
		"12/14/1819": false, "24-03-01": false, "2024-3-1": false, "": false,
	} {
		if got := validISODate(s); got != want {
			t.Errorf("%q = %v", s, got)
		}
	}
}

func TestIssuesCellValues(t *testing.T) {
	v, m := issuesOf(t, "filename,dc.title[español],dc.subject[es],dc.description,dc.contributor\n"+
		"a.pdf,A,Arte; Música,#N/A,Pérez||Soto; Luis\n"+ // ; with || is left alone
		"a.pdf,B,Arte,None,x\n")
	if is, ok := m[[2]int{HeaderRow, 1}]; !ok || !strings.Contains(is.Msg, "«español» no es un código de idioma") {
		t.Errorf("language: %+v", is)
	}
	if _, ok := m[[2]int{HeaderRow, 2}]; ok {
		t.Error("[es] is a valid language")
	}
	if is := m[[2]int{0, 2}]; !strings.Contains(is.Msg, "sepárelos con ||") {
		t.Errorf("semicolon: %+v", is)
	}
	if _, ok := m[[2]int{0, 4}]; ok {
		t.Error("a cell already using || must not be flagged")
	}
	for _, row := range []int{0, 1} {
		if is := m[[2]int{row, 3}]; !strings.Contains(is.Msg, "parece un error o un vacío") {
			t.Errorf("placeholder row %d: %+v", row, is)
		}
	}
	if is := m[[2]int{1, 0}]; !strings.Contains(is.Msg, "también está en la fila 1") {
		t.Errorf("shared file: %+v", is)
	}
	for _, w := range []string{"Códigos de idioma no válidos", "2 celdas con valores como #N/A", "1 celdas usan «;»", "1 archivos se usan en más de una fila"} {
		if !hasMsg(v.Warnings, w) {
			t.Errorf("want %q in %v", w, v.Warnings)
		}
	}
}

func TestIssuesNoFileFound(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "CM1_OPT.pdf"), "")
	csv := filepath.Join(dir, "m.csv")
	writeFile(t, csv, "filename,dc.title\nCM1.OPT.PDF,A\nCM2.OPT.PDF,B\n")
	v := ValidateCSV(csv, "")
	if v.Valid() || !v.NoFilesFound || !hasMsg(v.Errors, "ninguno de los 2 archivos") {
		t.Fatalf("errors = %v", v.Errors)
	}
	if hasMsg(v.Warnings, "archivos referenciados") {
		t.Error("the error replaces the missing-files warning")
	}
	for _, is := range v.Issues {
		if is.Severity != SeverityError {
			t.Errorf("missing file must be an error when none is found: %+v", is)
		}
		if is.Row == 0 && !strings.Contains(is.Msg, "¿Quiso decir CM1_OPT.pdf?") {
			t.Errorf("no suggestion: %q", is.Msg)
		}
		if is.Row == 1 && strings.Contains(is.Msg, "Quiso decir") {
			t.Errorf("suggestion without a similar file: %q", is.Msg)
		}
	}
}

func TestIssuesUnsafeCells(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.pdf"), "")
	writeFile(t, filepath.Join(filepath.Dir(dir), "fuera.pdf"), "")
	os.Symlink(filepath.Join(filepath.Dir(dir), "fuera.pdf"), filepath.Join(dir, "enlace.pdf"))
	csv := filepath.Join(dir, "m.csv")
	writeFile(t, csv, "filename,dc.title,collection\n"+
		"\"a.pdf__description:x\n../../etc/passwd\",A,\n"+ // line break in the parameters
		"enlace.pdf,B,\n"+ // symbolic link leaving the folder
		"/etc/hosts,C,\n"+
		"a.pdf,D,\"123/4\n../x\"\n")
	v := ValidateCSV(csv, "")
	m := map[[2]int]Issue{}
	for _, is := range v.Issues {
		m[[2]int{is.Row, is.Col}] = is
	}
	for _, k := range [][2]int{{0, 0}, {1, 0}, {2, 0}, {3, 2}} {
		if m[k].Severity != SeverityError {
			t.Errorf("cell %v: %+v", k, m[k])
		}
	}
	if v.Valid() || !hasMsg(v.Errors, "4 celdas de archivos o colecciones") {
		t.Errorf("errors = %v", v.Errors)
	}
}

func TestIssuesNoTitleColumn(t *testing.T) {
	v, _ := issuesOf(t, "filename,dc.date.issued\na.pdf,2024-01-01\n")
	if !v.Valid() || !hasMsg(v.Warnings, "no tiene columna dc.title") {
		t.Errorf("warnings = %v", v.Warnings)
	}
	// dc.title.alternative is not a title; a title in any language is.
	if v, _ = issuesOf(t, "filename,dc.title.alternative\na.pdf,A\n"); !hasMsg(v.Warnings, "no tiene columna dc.title") {
		t.Errorf("alternative only: %v", v.Warnings)
	}
	if v, _ = issuesOf(t, "filename,dc.title[es]\na.pdf,A\n"); hasMsg(v.Warnings, "no tiene columna dc.title") {
		t.Errorf("dc.title[es] is a title column: %v", v.Warnings)
	}
}
