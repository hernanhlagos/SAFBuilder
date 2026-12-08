package saf

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Validation is the outcome of checking a metadata CSV before building.
type Validation struct {
	Charset        string
	Headers        []string
	Rows           int      // data rows, blank ones included
	BlankRows      int      // rows with no value at all (skipped by Build)
	IgnoredColumns []string // headers Build does not use
	MissingFiles   []string // referenced in the CSV but absent from the input folder
	NoFilesFound   bool     // files are referenced but none is in the input folder
	Issues         []Issue  // problems tied to a header, row or cell
	Errors         []string // block the build
	Warnings       []string // the build can run, but the user should look
}

// Valid reports whether no blocking errors were found.
func (v Validation) Valid() bool { return len(v.Errors) == 0 }

// maxListed caps how many names a warning spells out.
const maxListed = 5

// ValidateCSV checks a metadata CSV before building: encoding (must be
// UTF-8), a filename/bitstream column, metadata columns, data rows, columns
// that will be ignored, and files referenced but missing from inputDir
// (the CSV folder when empty).
func ValidateCSV(path, inputDir string) Validation {
	var v Validation
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		v.Errors = append(v.Errors, "El archivo CSV no existe.")
		return v
	}
	charset, err := DetectCharset(path)
	if err != nil {
		v.Errors = append(v.Errors, "Error al leer el archivo: "+err.Error())
		return v
	}
	v.Charset = charset
	if !IsUTF8(charset) {
		v.Errors = append(v.Errors, "El archivo NO es UTF-8 (se detectó "+charset+"). DSpace requiere UTF-8 para evitar corrupción de caracteres. Guarde su CSV como 'CSV UTF-8 (delimitado por comas)' en Excel.")
		return v
	}
	data, err := ReadCSV(path, true)
	if err != nil {
		v.Errors = append(v.Errors, "Error al leer el archivo: "+err.Error())
		return v
	}
	v.Headers = data.Headers
	v.Rows = len(data.Rows)

	hasFile, hasMeta := false, false
	kinds := make([]columnKind, len(data.Headers))
	for j, h := range data.Headers {
		kinds[j] = classifyColumn(h)
		switch kinds[j] {
		case colFile, colFileWithParams, colFilegroup:
			hasFile = true
		case colMetadata:
			hasMeta = true
		case colIgnored:
			name := h
			if strings.TrimSpace(name) == "" {
				name = "(sin nombre)"
			}
			v.IgnoredColumns = append(v.IgnoredColumns, name)
			v.Issues = append(v.Issues, Issue{HeaderRow, j, SeverityInfo, "Columna ignorada: no es un metadato schema.elemento (ej. dc.title) ni una columna de archivos."})
		}
	}
	if !hasFile {
		v.Errors = append(v.Errors, "Falta la columna obligatoria 'filename' o 'bitstream'.")
	}
	if !hasMeta {
		v.Errors = append(v.Errors, "El CSV no tiene columnas de metadatos (ej: dc.title): los ítems quedarían sin datos. Agregue al menos una columna dc.title.")
	}
	if len(v.IgnoredColumns) > 0 {
		v.Warnings = append(v.Warnings, fmt.Sprintf("Columnas que se ignorarán (no son metadatos schema.elemento): %s.", listNames(v.IgnoredColumns)))
	}

	v.checkHeaders(data, kinds)
	v.checkRows(data, kinds)
	switch {
	case v.Rows == 0:
		v.Warnings = append(v.Warnings, "El CSV está vacío (solo tiene encabezados).")
	case v.BlankRows > 0:
		v.Warnings = append(v.Warnings, fmt.Sprintf("%d filas vacías se omitirán.", v.BlankRows))
	}

	if inputDir == "" {
		inputDir = filepath.Dir(path)
	}
	if info, err := os.Stat(inputDir); err != nil || !info.IsDir() {
		v.Errors = append(v.Errors, "La carpeta de archivos no existe: "+inputDir)
		return v
	}
	v.checkFiles(data, kinds, inputDir)
	return v
}

func listNames(names []string) string {
	if len(names) <= maxListed {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s y %d más", strings.Join(names[:maxListed], ", "), len(names)-maxListed)
}
