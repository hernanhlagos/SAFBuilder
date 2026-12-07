// Package saf builds DSpace Simple Archive Format (SAF) packages from a CSV
// metadata file and a directory of content files. It has no UI code: the CLI
// and the GUI both drive it through Build and a Listener.
package saf

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DefaultOutputName is the SAF folder name used when none is given.
const DefaultOutputName = "SimpleArchiveFormat"

// separator splits multiple values inside one CSV cell.
const separator = "||"

// Config holds the parameters of one build.
type Config struct {
	CSVFile    string // metadata CSV (required)
	InputDir   string // where the content files are; default: CSV folder
	OutputDir  string // where the SAF folder (and ZIP) go; default: CSV folder
	OutputName string // SAF folder name; default: DefaultOutputName
	Zip        bool   // also write <OutputDir>/<OutputName>.zip
}

// Normalize checks the paths, fills in defaults and makes sure the build can
// never delete the user's own files: the output folder (which Build empties)
// must not contain the CSV or the input folder.
func (c Config) Normalize() (Config, error) {
	if c.CSVFile == "" {
		return c, errors.New("falta la ruta del archivo CSV")
	}
	info, err := os.Stat(c.CSVFile)
	if err != nil {
		return c, fmt.Errorf("el archivo CSV no existe: %s", c.CSVFile)
	}
	if !info.Mode().IsRegular() {
		return c, fmt.Errorf("el CSV no es un archivo regular: %s", c.CSVFile)
	}
	csvDir := filepath.Dir(c.CSVFile)
	if c.InputDir == "" {
		c.InputDir = csvDir
	}
	if c.OutputDir == "" {
		c.OutputDir = csvDir
	}
	if c.OutputName == "" {
		c.OutputName = DefaultOutputName
	}
	if err := ValidateOutputName(c.OutputName); err != nil {
		return c, err
	}
	if info, err := os.Stat(c.InputDir); err != nil || !info.IsDir() {
		return c, fmt.Errorf("la carpeta de archivos no existe: %s", c.InputDir)
	}

	out := realPath(c.OutputPath())
	if isWithin(out, realPath(c.CSVFile)) {
		return c, fmt.Errorf("la carpeta de salida %s contiene el CSV; elija otro nombre o destino", c.OutputPath())
	}
	if isWithin(out, realPath(c.InputDir)) {
		return c, fmt.Errorf("la carpeta de salida %s contiene la carpeta de archivos; elija otro nombre o destino", c.OutputPath())
	}
	return c, nil
}

// OutputPath is the SAF folder Build creates (and empties first).
func (c Config) OutputPath() string { return filepath.Join(c.OutputDir, c.OutputName) }

// ZipPath is where Build writes the ZIP when Zip is set.
func (c Config) ZipPath() string { return filepath.Join(c.OutputDir, c.OutputName+".zip") }

// ValidateOutputName accepts a plain folder name: no path separators, no
// "." or "..", no characters Windows forbids in file names.
func ValidateOutputName(name string) error {
	switch {
	case name == "":
		return nil // Normalize uses DefaultOutputName
	case name == "." || name == "..":
		return fmt.Errorf("nombre de salida no válido: %q", name)
	case strings.TrimSpace(name) != name || strings.HasSuffix(name, "."):
		return fmt.Errorf("el nombre de salida no puede empezar ni terminar con espacios, ni terminar en punto")
	case strings.ContainsAny(name, `/\:*?"<>|`):
		return fmt.Errorf(`el nombre de salida no puede contener / \ : * ? " < > |`)
	}
	for _, r := range name {
		if r < 32 {
			return fmt.Errorf("el nombre de salida contiene caracteres de control")
		}
	}
	return nil
}

// realPath returns an absolute path with symlinks resolved as far as the
// path exists, so /tmp and /private/tmp compare equal on macOS.
func realPath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		return r
	}
	// Resolve the existing parent and keep the missing last element.
	if parent, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
		return filepath.Join(parent, filepath.Base(abs))
	}
	return abs
}

// isWithin reports whether p is dir itself or inside dir.
func isWithin(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// Result describes what a build produced.
type Result struct {
	Success        bool
	ItemsProcessed int
	OutputDir      string
	ZipFile        string // empty when no ZIP was made
	Warnings       []string
	StartedAt      time.Time
	FinishedAt     time.Time
}

// Duration is how long the build took.
func (r Result) Duration() time.Duration { return r.FinishedAt.Sub(r.StartedAt) }

// Listener receives progress notifications during a build. Calls arrive on
// the goroutine running Build; GUI listeners must hand them to the UI thread.
type Listener interface {
	OnProgress(message string, percent int)
	OnWarning(message string)
	OnError(message string)
	OnComplete(result Result)
}

// Silent is a Listener that ignores everything.
var Silent Listener = silent{}

type silent struct{}

func (silent) OnProgress(string, int) {}
func (silent) OnWarning(string)       {}
func (silent) OnError(string)         {}
func (silent) OnComplete(Result)      {}
