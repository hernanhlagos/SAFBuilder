package saf

import (
	"bufio"
	"os"
	"regexp"
	"strings"
)

var languagePattern = regexp.MustCompile(`\[(.*?)\]`)

// xmlWriter writes a DSpace dublin_core.xml (or metadata_<schema>.xml) file.
//
// Output format:
//
//	<?xml version="1.0" encoding="UTF-8"?>
//	<dublin_core schema="local">
//	  <dcvalue element="title" qualifier="alternative" language="en">Value</dcvalue>
//
//	</dublin_core>
type xmlWriter struct {
	f   *os.File
	w   *bufio.Writer
	err error
}

// newXMLWriter creates the file and writes the XML declaration and the root
// element. The schema attribute is omitted for "dc".
func newXMLWriter(path, schema string) (*xmlWriter, error) {
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	x := &xmlWriter{f: f, w: bufio.NewWriter(f)}
	x.write(`<?xml version="1.0" encoding="UTF-8"?>` + "\n<dublin_core")
	if !strings.EqualFold(schema, "dc") {
		x.write(` schema="` + escapeAttr(schema) + `"`)
	}
	x.write(">\n")
	return x, nil
}

func (x *xmlWriter) write(s string) {
	if x.err == nil {
		_, x.err = x.w.WriteString(s)
	}
}

// writeField writes one <dcvalue> per value; values are separated by "||".
// The header may carry a language tag, e.g. "dc.title[en]".
func (x *xmlWriter) writeField(header, value string) {
	for _, raw := range strings.Split(value, separator) {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		x.writeOne(header, v)
	}
}

func (x *xmlWriter) writeOne(header, value string) {
	field, _, _ := strings.Cut(header, "[")
	pieces := strings.Split(field, ".")
	element, qualifier := "", ""
	if len(pieces) > 1 {
		element = pieces[1]
	}
	if len(pieces) > 2 {
		qualifier = pieces[2]
	}

	x.write("  <dcvalue")
	if element != "" {
		x.write(` element="` + escapeAttr(element) + `"`)
	}
	if qualifier != "" {
		x.write(` qualifier="` + escapeAttr(qualifier) + `"`)
	}
	if m := languagePattern.FindStringSubmatch(header); m != nil {
		x.write(` language="` + escapeAttr(m[1]) + `"`)
	}
	x.write(">" + escapeText(value) + "</dcvalue>\n")
}

// close writes the closing root element and closes the file.
func (x *xmlWriter) close() error {
	x.write("\n</dublin_core>")
	if x.err == nil {
		x.err = x.w.Flush()
	}
	if cerr := x.f.Close(); x.err == nil {
		x.err = cerr
	}
	return x.err
}

var (
	textEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	attrEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
)

func escapeText(s string) string { return textEscaper.Replace(dropNonXML(s)) }
func escapeAttr(s string) string { return attrEscaper.Replace(dropNonXML(s)) }
