package saf

import (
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
	var unknown, repeated []string
	first := map[string]int{}
	for j, h := range data.Headers {
		if kinds[j] == colMetadata {
			if why := unknownDCTerm(h); why != "" {
				v.Issues = append(v.Issues, Issue{HeaderRow, j, SeverityWarning, why + " DSpace rechazará la importación si su repositorio no lo tiene registrado."})
				unknown = append(unknown, h)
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
}

// checkRows marks blank rows, rows without a title and dates DSpace will
// not read as dates.
func (v *Validation) checkRows(data *CSVData, kinds []columnKind) {
	var titleCols, dateCols []int
	for j, h := range data.Headers {
		if kinds[j] != colMetadata {
			continue
		}
		schema, element, qualifier := splitMetadataHeader(h)
		switch {
		case schema == "dc" && element == "title" && qualifier == "":
			titleCols = append(titleCols, j)
		case schema == "dc" && element == "date":
			dateCols = append(dateCols, j)
		}
	}

	var untitled, badDates int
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
	if badDates > 0 {
		v.Warnings = append(v.Warnings, fmt.Sprintf("%d fechas no usan el formato AAAA-MM-DD (%s).", badDates, example))
	}
}

// checkFiles marks every cell naming a file that is not in inputDir, that
// points outside it or that repeats a file of the same cell. It also lists
// the missing files once each, in CSV order.
func (v *Validation) checkFiles(data *CSVData, kinds []columnKind, inputDir string) {
	exists := map[string]bool{}
	isFile := func(name string) bool {
		ok, seen := exists[name]
		if !seen {
			info, err := os.Stat(filepath.Join(inputDir, name))
			ok = err == nil && info.Mode().IsRegular()
			exists[name] = ok
			if !ok {
				v.MissingFiles = append(v.MissingFiles, name)
			}
		}
		return ok
	}
	var outside int
	for i, row := range data.Rows {
		for j, value := range row {
			if j >= len(kinds) || value == "" {
				continue
			}
			var names []string
			switch kinds[j] {
			case colFile, colFileWithParams:
				for _, entry := range strings.Split(value, separator) {
					name, _, _ := strings.Cut(strings.TrimSpace(entry), "__")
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
			inCell := map[string]bool{}
			for _, name := range names {
				if inCell[name] {
					msgs = append(msgs, name+" aparece dos veces en la celda; se incluirá una sola vez.")
					continue
				}
				inCell[name] = true
				if strings.HasPrefix(filepath.ToSlash(filepath.Clean(name)), "../") {
					outside++
					msgs = append(msgs, name+" está fuera de la carpeta de archivos; use una ruta relativa a ella.")
				}
				if !isFile(name) {
					msgs = append(msgs, "No se encontró "+name+" en la carpeta de archivos.")
				}
			}
			if len(msgs) > 0 {
				v.Issues = append(v.Issues, Issue{i, j, SeverityWarning, strings.Join(msgs, " ")})
			}
		}
	}
	if n := len(v.MissingFiles); n > 0 {
		v.Warnings = append(v.Warnings, fmt.Sprintf("%d archivos referenciados no están en %s: %s. Esos ítems se generarán sin ese archivo.", n, inputDir, listNames(v.MissingFiles)))
	}
	if outside > 0 {
		v.Warnings = append(v.Warnings, fmt.Sprintf("%d rutas de archivo salen de la carpeta de archivos.", outside))
	}
}
