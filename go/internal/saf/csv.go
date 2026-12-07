package saf

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"os"
	"strings"
)

// CSVData is a parsed metadata spreadsheet: one header row plus data rows.
type CSVData struct {
	Headers []string
	Rows    [][]string
}

// ReadCSV parses a UTF-8 CSV file whose first row holds the column headers.
// A leading UTF-8 BOM is removed. Rows may have fewer or more fields than
// the header. When trim is true, surrounding spaces are removed from every
// header and value.
func ReadCSV(path string, trim bool) (*CSVData, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	data = bytes.TrimPrefix(data, utf8BOM)

	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true

	all, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("CSV mal formado: %w", err)
	}
	if len(all) == 0 {
		return nil, fmt.Errorf("el CSV está vacío")
	}
	if trim {
		for _, row := range all {
			for i := range row {
				row[i] = strings.TrimSpace(row[i])
			}
		}
	}
	rows := all[1:]
	// Skip fully empty lines (a lone empty field), as commons-csv does.
	filtered := rows[:0]
	for _, row := range rows {
		if len(row) == 1 && row[0] == "" {
			continue
		}
		filtered = append(filtered, row)
	}
	return &CSVData{Headers: all[0], Rows: filtered}, nil
}
