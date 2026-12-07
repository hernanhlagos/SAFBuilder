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
	for _, h := range data.Headers {
		switch classifyColumn(h) {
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
		}
	}
	if !hasFile {
		v.Errors = append(v.Errors, "Falta la columna obligatoria 'filename' o 'bitstream'.")
	}
	if !hasMeta {
		v.Warnings = append(v.Warnings, "No se detectaron columnas de metadatos (ej: dc.title). El paquete SAF estará vacío de metadatos.")
	}
	if len(v.IgnoredColumns) > 0 {
		v.Warnings = append(v.Warnings, fmt.Sprintf("Columnas que se ignorarán (no son metadatos schema.elemento): %s.", listNames(v.IgnoredColumns)))
	}

	for _, row := range data.Rows {
		if isBlankRow(row) {
			v.BlankRows++
		}
	}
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
	v.MissingFiles = missingFiles(data, inputDir)
	if n := len(v.MissingFiles); n > 0 {
		v.Warnings = append(v.Warnings, fmt.Sprintf("%d archivos referenciados no están en %s: %s. Esos ítems se generarán sin ese archivo.", n, inputDir, listNames(v.MissingFiles)))
	}
	return v
}

// missingFiles lists, once each and in CSV order, the files named in
// filename/bitstream/filegroup cells that do not exist in inputDir.
func missingFiles(data *CSVData, inputDir string) []string {
	kinds := make([]columnKind, len(data.Headers))
	for i, h := range data.Headers {
		kinds[i] = classifyColumn(h)
	}
	seen := map[string]bool{}
	var missing []string
	check := func(name string) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		if info, err := os.Stat(filepath.Join(inputDir, name)); err != nil || !info.Mode().IsRegular() {
			missing = append(missing, name)
		}
	}
	for _, row := range data.Rows {
		for j, value := range row {
			if j >= len(kinds) || strings.TrimSpace(value) == "" {
				continue
			}
			switch kinds[j] {
			case colFile, colFileWithParams:
				for _, entry := range strings.Split(value, separator) {
					name, _, _ := strings.Cut(strings.TrimSpace(entry), "__")
					check(strings.TrimSpace(name))
				}
			case colFilegroup:
				check(strings.TrimSpace(value))
			}
		}
	}
	return missing
}

func listNames(names []string) string {
	if len(names) <= maxListed {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s y %d más", strings.Join(names[:maxListed], ", "), len(names)-maxListed)
}
