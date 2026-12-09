package saf

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Severity says how serious an Issue is.
type Severity int

const (
	// SeverityInfo marks data the build leaves out on purpose: ignored
	// columns and blank rows.
	SeverityInfo Severity = iota
	// SeverityWarning marks data the build accepts but DSpace may reject
	// or show wrongly.
	SeverityWarning
	// SeverityError marks data that makes the package useless; the GUI
	// does not build while there is one.
	SeverityError
)

// Issue is a problem found at a precise place in the CSV, so the GUI can
// mark that cell.
type Issue struct {
	Row      int // data row, 0-based; HeaderRow for the header line
	Col      int // column, 0-based; WholeRow for the whole row
	Severity Severity
	Msg      string
}

const (
	HeaderRow = -1
	WholeRow  = -1
)

// dcTerms is DSpace's default Dublin Core registry: element -> qualifiers
// ("" is the bare element). A header outside it makes the DSpace import
// fail with "unknown metadata field", unless the repository added it.
var dcTerms = map[string][]string{
	"contributor": {"", "advisor", "author", "editor", "illustrator", "other"},
	"coverage":    {"spatial", "temporal"},
	"creator":     {""},
	"date":        {"", "accessioned", "available", "copyright", "created", "issued", "submitted", "updated"},
	"description": {"", "abstract", "provenance", "sponsorship", "statementofresponsibility", "tableofcontents", "uri", "version"},
	"format":      {"", "extent", "medium", "mimetype"},
	"identifier":  {"", "citation", "govdoc", "isbn", "issn", "sici", "ismn", "other", "uri"},
	"language":    {"", "iso", "rfc3066"},
	"publisher":   {""},
	"relation":    {"", "haspart", "hasversion", "isbasedon", "isformatof", "ispartof", "ispartofseries", "isreferencedby", "isreplacedby", "isversionof", "replaces", "requires", "uri"},
	"rights":      {"", "uri", "holder", "license"},
	"source":      {"", "uri"},
	"subject":     {"", "classification", "ddc", "lcc", "lcsh", "mesh", "other"},
	"title":       {"", "alternative"},
	"type":        {""},
}

// splitMetadataHeader returns schema, element and qualifier of a metadata
// header (lower case, language suffix dropped).
func splitMetadataHeader(header string) (schema, element, qualifier string) {
	h := strings.ToLower(strings.TrimSpace(header))
	if i := strings.IndexByte(h, '['); i >= 0 {
		h = h[:i]
	}
	parts := strings.SplitN(h, ".", 3)
	schema, element = parts[0], parts[1]
	if len(parts) == 3 {
		qualifier = parts[2]
	}
	return
}

// unknownDCTerm says why a dc.* header is not in the default registry, or
// "" when it is.
func unknownDCTerm(header string) string {
	schema, element, qualifier := splitMetadataHeader(header)
	if schema != "dc" {
		return ""
	}
	quals, ok := dcTerms[element]
	if !ok {
		return fmt.Sprintf("«%s» no es un elemento Dublin Core de DSpace (ej. dc.title, dc.date.issued).", element)
	}
	for _, q := range quals {
		if q == qualifier {
			return ""
		}
	}
	if qualifier == "" {
		return fmt.Sprintf("dc.%s necesita un calificador (ej. dc.%s.%s).", element, element, quals[0])
	}
	return fmt.Sprintf("«%s» no es un calificador de dc.%s en DSpace.", qualifier, element)
}

// isoDate matches the forms DSpace reads as dates: YYYY, YYYY-MM,
// YYYY-MM-DD, optionally with a time.
var isoDate = regexp.MustCompile(`^(\d{4})(-(\d{2})(-(\d{2})(T\d{2}:\d{2}(:\d{2}(\.\d+)?)?(Z|[+-]\d{2}:?\d{2})?)?)?)?$`)

func validISODate(s string) bool {
	m := isoDate.FindStringSubmatch(s)
	if m == nil {
		return false
	}
	switch {
	case m[5] != "":
		_, err := time.Parse("2006-01-02", s[:10])
		return err == nil
	case m[3] != "":
		_, err := time.Parse("2006-01", s[:7])
		return err == nil
	}
	return true
}

// checkHeaders marks headers DSpace will not take: unknown dc terms and
// repeated headers. Ignored columns are marked where they are detected.
func (v *Validation) checkHeaders(data *CSVData, kinds []columnKind) {
	var unknown, repeated, badLang []string
	first := map[string]int{}
	for j, h := range data.Headers {
		if kinds[j] == colMetadata {
			if why := unknownDCTerm(h); why != "" {
				v.Issues = append(v.Issues, Issue{HeaderRow, j, SeverityWarning, why + " DSpace rechazará la importación si su repositorio no lo tiene registrado."})
				unknown = append(unknown, h)
			}
			if lang, ok := languageOf(h); ok && !langCode.MatchString(lang) {
				v.Issues = append(v.Issues, Issue{HeaderRow, j, SeverityWarning, fmt.Sprintf("«%s» no es un código de idioma (ej. es, en, es_CL).", lang)})
				badLang = append(badLang, h)
			}
		}
		key := strings.ToLower(strings.TrimSpace(h))
		if key == "" {
			continue
		}
		if i, ok := first[key]; ok {
			v.Issues = append(v.Issues, Issue{HeaderRow, j, SeverityWarning, fmt.Sprintf("Encabezado repetido: «%s» ya está en la columna %d.", h, i+1)})
			repeated = append(repeated, h)
		} else {
			first[key] = j
		}
	}
	if len(unknown) > 0 {
		v.Warnings = append(v.Warnings, fmt.Sprintf("Encabezados que DSpace no reconoce: %s.", listNames(unknown)))
	}
	if len(repeated) > 0 {
		v.Warnings = append(v.Warnings, fmt.Sprintf("Encabezados repetidos: %s.", listNames(repeated)))
	}
	if len(badLang) > 0 {
		v.Warnings = append(v.Warnings, fmt.Sprintf("Códigos de idioma no válidos: %s.", listNames(badLang)))
	}
}

// languageOf returns the [language] suffix of a header, if it has one.
func languageOf(header string) (string, bool) {
	h := strings.TrimSpace(header)
	i := strings.IndexByte(h, '[')
	if i < 0 || !strings.HasSuffix(h, "]") {
		return "", false
	}
	return h[i+1 : len(h)-1], true
}

// langCode matches ISO 639 codes with an optional region (es, en_US, es-CL)
// and DSpace's "*" (any language).
var langCode = regexp.MustCompile(`^([a-zA-Z]{2,3}([_-][a-zA-Z]{2})?|\*)$`)

// placeholder matches what spreadsheets export for an empty or broken
// cell: Excel errors and the usual "nothing" words.
var placeholder = regexp.MustCompile(`(?i)^(#(N/A|REF!|VALUE!|DIV/0!|NAME\?|NUM!|NULL!)|none|null|nan|n/a|undefined)$`)

// multiValued says whether a dc element usually holds several values, so
// a ";" in it probably meant "||".
func multiValued(element string) bool {
	switch element {
	case "subject", "contributor", "creator", "language":
		return true
	}
	return false
}

// checkRows marks blank rows, rows without a title and dates DSpace will
// not read as dates.
func (v *Validation) checkRows(data *CSVData, kinds []columnKind) {
	var titleCols, dateCols, multiCols []int
	isMeta := map[int]bool{}
	for j, h := range data.Headers {
		if kinds[j] != colMetadata {
			continue
		}
		isMeta[j] = true
		schema, element, qualifier := splitMetadataHeader(h)
		if schema == "dc" && multiValued(element) {
			multiCols = append(multiCols, j)
		}
		switch {
		case schema == "dc" && element == "title" && qualifier == "":
			titleCols = append(titleCols, j)
		case schema == "dc" && element == "date":
			dateCols = append(dateCols, j)
		}
	}

	var untitled, badDates, placeholders, semicolons int
	example := ""
	for i, row := range data.Rows {
		if isBlankRow(row) {
			v.BlankRows++
			v.Issues = append(v.Issues, Issue{i, WholeRow, SeverityInfo, "Fila vacía: se omitirá."})
			continue
		}
		if len(titleCols) > 0 {
			titled := false
			for _, j := range titleCols {
				if j < len(row) && row[j] != "" {
					titled = true
				}
			}
			if !titled {
				untitled++
				v.Issues = append(v.Issues, Issue{i, titleCols[0], SeverityWarning, "Sin título: DSpace mostrará el ítem como «Sin título»."})
			}
		}
		for j, value := range row {
			if isMeta[j] && placeholder.MatchString(value) {
				placeholders++
				v.Issues = append(v.Issues, Issue{i, j, SeverityWarning, fmt.Sprintf("«%s» parece un error o un vacío exportado desde la planilla; DSpace lo guardará como texto. Deje la celda vacía si no hay dato.", value)})
			}
		}
		for _, j := range multiCols {
			if j < len(row) && strings.Contains(row[j], ";") && !strings.Contains(row[j], separator) {
				semicolons++
				v.Issues = append(v.Issues, Issue{i, j, SeverityWarning, "Contiene «;»: si son varios valores, sepárelos con || (ej. Pérez, Ana||Soto, Luis); si no, ignore este aviso."})
			}
		}
		for _, j := range dateCols {
			if j >= len(row) || row[j] == "" {
				continue
			}
			for _, d := range strings.Split(row[j], separator) {
				if d = strings.TrimSpace(d); d != "" && !validISODate(d) {
					badDates++
					if example == "" {
						example = fmt.Sprintf("fila %d: %s", i+1, d)
					}
					v.Issues = append(v.Issues, Issue{i, j, SeverityWarning, fmt.Sprintf("«%s» no es una fecha AAAA-MM-DD; DSpace no podrá ordenarla ni filtrarla por fecha.", d)})
					break
				}
			}
		}
	}
	if untitled > 0 {
		v.Warnings = append(v.Warnings, fmt.Sprintf("%d filas sin dc.title.", untitled))
	}
	// Without any metadata column the CSV is already an error.
	if len(titleCols) == 0 && len(isMeta) > 0 {
		v.Warnings = append(v.Warnings, "El CSV no tiene columna dc.title: los ítems aparecerán como «Sin título» en DSpace.")
	}
	if badDates > 0 {
		v.Warnings = append(v.Warnings, fmt.Sprintf("%d fechas no usan el formato AAAA-MM-DD (%s).", badDates, example))
	}
	if placeholders > 0 {
		v.Warnings = append(v.Warnings, fmt.Sprintf("%d celdas con valores como #N/A o None.", placeholders))
	}
	if semicolons > 0 {
		v.Warnings = append(v.Warnings, fmt.Sprintf("%d celdas usan «;» donde quizá corresponde «||».", semicolons))
	}
}

// checkFiles marks every cell naming a file that is not in inputDir (with
// a suggestion when a file with a similar name is there), that points
// outside it, that repeats a file of the same cell or that another row
// already uses. It also lists the missing files once each, in CSV order.
// When none of the referenced files is there, that is an error: the folder
// is almost certainly the wrong one.
func (v *Validation) checkFiles(data *CSVData, kinds []columnKind, inputDir string) {
	similar := similarNames(inputDir)
	exists := map[string]bool{}      // names inside inputDir: found or not
	outsideName := map[string]bool{} // names leaving inputDir or with control characters
	// check returns "" for a file that is there, else why it cannot be used.
	check := func(name string) error {
		if outsideName[name] {
			return errOutside
		}
		if ok, seen := exists[name]; seen {
			if ok {
				return nil
			}
			return errNotFound
		}
		_, err := resolveInside(inputDir, name)
		switch {
		case err == nil:
			exists[name] = true
		case errors.Is(err, errNotFound):
			exists[name] = false
			v.MissingFiles = append(v.MissingFiles, name)
		default:
			outsideName[name] = true
		}
		return err
	}
	firstRow := map[string]int{}
	var outside, shared int
	var fileIssues []int // indexes in v.Issues of cells with a missing file
	for i, row := range data.Rows {
		for j, value := range row {
			if j >= len(kinds) || value == "" {
				continue
			}
			var names []string
			switch kinds[j] {
			case colCollection:
				if hasControl(strings.ReplaceAll(value, separator, "")) {
					outside++
					v.Issues = append(v.Issues, Issue{i, j, SeverityError, "La colección tiene saltos de línea o tabuladores; el ítem no se generará. Separe varios handles con ||."})
				}
				continue
			case colFile, colFileWithParams:
				for _, entry := range strings.Split(value, separator) {
					name, params, _ := strings.Cut(strings.TrimSpace(entry), "__")
					if hasControl(params) {
						outside++
						v.Issues = append(v.Issues, Issue{i, j, SeverityError, "Los parámetros tras «__» tienen saltos de línea o tabuladores; por seguridad se ignorarán."})
					}
					if name = strings.TrimSpace(name); name != "" {
						names = append(names, name)
					}
				}
			case colFilegroup:
				names = []string{value}
			default:
				continue
			}
			var msgs []string
			missing, bad := false, false
			inCell := map[string]bool{}
			for _, name := range names {
				if inCell[name] {
					msgs = append(msgs, name+" aparece dos veces en la celda; se incluirá una sola vez.")
					continue
				}
				inCell[name] = true
				if r, ok := firstRow[name]; ok && r != i {
					shared++
					msgs = append(msgs, fmt.Sprintf("%s también está en la fila %d; DSpace lo cargará en ambos ítems.", name, r+1))
				} else if !ok {
					firstRow[name] = i
				}
				switch err := check(name); {
				case err == nil:
				case !errors.Is(err, errNotFound):
					outside++
					bad = true
					msgs = append(msgs, strings.Map(visible, name)+" está fuera de la carpeta de archivos o tiene caracteres no válidos; no se copiará. Use un nombre relativo a esa carpeta, sin «..».")
				default:
					missing = true
					msg := "No se encontró " + name + " en la carpeta de archivos."
					if alt, ok := similar[normalizeName(name)]; ok && alt != name {
						msg += " ¿Quiso decir " + alt + "?"
					}
					msgs = append(msgs, msg)
				}
			}
			if len(msgs) > 0 {
				sev := SeverityWarning
				switch {
				case bad:
					sev = SeverityError
				case missing:
					fileIssues = append(fileIssues, len(v.Issues))
				}
				v.Issues = append(v.Issues, Issue{i, j, sev, strings.Join(msgs, " ")})
			}
		}
	}
	n := len(v.MissingFiles)
	switch {
	case n > 0 && n == len(exists):
		v.NoFilesFound = true
		for _, k := range fileIssues {
			v.Issues[k].Severity = SeverityError
		}
		v.Errors = append(v.Errors, fmt.Sprintf("No se encontró ninguno de los %d archivos del CSV en %s (ej: %s). Copie los archivos a esa carpeta o indique dónde están en «Carpeta archivos», dentro de Opciones.", n, inputDir, listNames(v.MissingFiles)))
	case n > 0:
		v.Warnings = append(v.Warnings, fmt.Sprintf("%d archivos referenciados no están en %s: %s. Esos ítems se generarán sin ese archivo.", n, inputDir, listNames(v.MissingFiles)))
	}
	if shared > 0 {
		v.Warnings = append(v.Warnings, fmt.Sprintf("%d archivos se usan en más de una fila.", shared))
	}
	if outside > 0 {
		v.Errors = append(v.Errors, fmt.Sprintf("%d celdas de archivos o colecciones salen de la carpeta de archivos o tienen caracteres no válidos (saltos de línea, tabuladores). Corríjalas: por seguridad no se usarán.", outside))
	}
}

// normalizeName reduces a file name to lower-case letters and digits, so
// "CM46176.OPT.PDF" and "cm46176_opt.pdf" compare equal.
func normalizeName(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(filepath.Base(name)) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r > 127 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// similarNames maps the normalized name of each file in dir to its real
// name, for "did you mean" hints.
func similarNames(dir string) map[string]string {
	m := map[string]string{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return m
	}
	for _, e := range entries {
		if e.Type().IsRegular() {
			if k := normalizeName(e.Name()); k != "" {
				if _, taken := m[k]; !taken {
					m[k] = e.Name()
				}
			}
		}
	}
	return m
}
