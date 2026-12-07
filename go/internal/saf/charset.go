package saf

import (
	"bytes"
	"os"
	"unicode/utf8"

	"github.com/saintfish/chardet"
)

// utf8BOM is the byte order mark Excel writes at the start of "CSV UTF-8" files.
var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// DetectCharset reports the character encoding of the file at path.
//
// A file that is valid UTF-8 (with or without BOM, pure ASCII included) is
// reported as "UTF-8". Otherwise a statistical detector guesses the encoding
// (for example "ISO-8859-1" or "windows-1252") so the user gets a useful
// error message.
func DetectCharset(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return detectCharsetBytes(data), nil
}

func detectCharsetBytes(data []byte) string {
	data = bytes.TrimPrefix(data, utf8BOM)
	if utf8.Valid(data) {
		return "UTF-8"
	}
	res, err := chardet.NewTextDetector().DetectBest(data)
	if err != nil || res == nil || res.Charset == "" || res.Charset == "UTF-8" {
		return "desconocido (no UTF-8)"
	}
	return res.Charset
}

// IsUTF8 reports whether a charset name returned by DetectCharset is UTF-8.
func IsUTF8(charset string) bool {
	return charset == "UTF-8"
}
