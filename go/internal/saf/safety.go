package saf

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

var (
	errOutside  = errors.New("fuera de la carpeta de archivos")
	errBadName  = errors.New("nombre con caracteres de control")
	errNotFound = errors.New("no encontrado")
)

// hasControl reports whether s holds a control character (line breaks and
// tabs included). Those would add lines or fields to the contents and
// collections files DSpace reads.
func hasControl(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0
}

// visible shows control characters as "?" in messages.
func visible(r rune) rune {
	if r < 0x20 || r == 0x7f {
		return '?'
	}
	return r
}

// resolveInside returns the path of the file name refers to in dir. It
// refuses names that leave dir ("../x", "/etc/x", "C:\x"), including
// through a symbolic link, so a CSV can never pull other files of the
// computer into the package.
func resolveInside(dir, name string) (string, error) {
	if hasControl(name) {
		return "", errBadName
	}
	if !filepath.IsLocal(name) {
		return "", errOutside
	}
	p := filepath.Join(dir, name)
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", errNotFound
	}
	rel, err := filepath.Rel(realPath(dir), real)
	if err != nil || !filepath.IsLocal(rel) {
		return "", errOutside
	}
	if info, err := os.Stat(real); err != nil || !info.Mode().IsRegular() {
		return "", errNotFound
	}
	return p, nil
}

// safeEntryName reports whether a file name taken from a .tgz can be
// written into the item folder as is: one plain name, no separator of any
// system ("/" or "\"), no drive or stream (":"), no control characters.
func safeEntryName(name string) bool {
	return name != "" && filepath.IsLocal(name) && !strings.ContainsAny(name, `/\:`) && !hasControl(name)
}

// xmlChar reports whether XML 1.0 allows r; other runes (most control
// characters, which some spreadsheets leave in cells) make the file
// unreadable for DSpace.
func xmlChar(r rune) bool {
	return r == 0x9 || r == 0xA || r == 0xD ||
		r >= 0x20 && r <= 0xD7FF || r >= 0xE000 && r <= 0xFFFD || r >= 0x10000 && r <= 0x10FFFF
}

func dropNonXML(s string) string {
	return strings.Map(func(r rune) rune {
		if xmlChar(r) {
			return r
		}
		return -1
	}, s)
}
