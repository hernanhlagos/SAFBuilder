package saf

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Build creates the SAF package described by cfg. Per-row problems are
// reported as warnings and processing continues; a fatal problem stops the
// build and returns a Result with Success false.
func Build(cfg Config, l Listener) Result {
	if l == nil {
		l = Silent
	}
	res := Result{StartedAt: time.Now()}
	fail := func(err error) Result {
		l.OnError("Error fatal: " + err.Error())
		res.FinishedAt = time.Now()
		return res
	}
	warn := func(msg string) {
		l.OnWarning(msg)
		res.Warnings = append(res.Warnings, msg)
	}

	cfg, err := cfg.Normalize()
	if err != nil {
		return fail(err)
	}
	outDir := cfg.OutputPath()
	res.OutputDir = outDir
	l.OnProgress("Iniciando procesamiento de "+filepath.Base(cfg.CSVFile), 0)

	// 1. Charset
	l.OnProgress("Detectando charset del CSV…", 5)
	charset, err := DetectCharset(cfg.CSVFile)
	if err != nil {
		return fail(err)
	}
	if !IsUTF8(charset) {
		return fail(fmt.Errorf("el archivo CSV no es UTF-8 (se detectó %s). SAFBuilder requiere UTF-8 para garantizar la compatibilidad con DSpace", charset))
	}
	data, err := ReadCSV(cfg.CSVFile, true)
	if err != nil {
		return fail(err)
	}

	// 2. Inventory of input files, to report the ones the CSV never uses.
	// The ZIP of a previous run may sit in the same folder: leave it out.
	l.OnProgress("Escaneando archivos en el directorio de entrada…", 10)
	usage, err := scanDirectory(cfg.InputDir)
	if err != nil {
		return fail(err)
	}
	if realPath(filepath.Dir(cfg.ZipPath())) == realPath(cfg.InputDir) {
		delete(usage, filepath.Base(cfg.ZipPath()))
	}

	// 3. Clean output folder
	l.OnProgress("Preparando directorio de salida: "+cfg.OutputName, 15)
	if err := prepareOutputDir(outDir); err != nil {
		return fail(err)
	}

	// 4. Rows
	l.OnProgress("Procesando filas del CSV…", 20)
	total := len(data.Rows)
	for i, row := range data.Rows {
		n := i + 1
		l.OnProgress(fmt.Sprintf("Procesando ítem %d de %d", n, total), 20+i*70/total)
		if isBlankRow(row) {
			warn(fmt.Sprintf("Fila %d: vacía, se omitió", n))
			continue
		}
		itemDir := filepath.Join(outDir, fmt.Sprintf("item_%03d", n))
		rowWarnings, err := processRow(itemDir, row, data.Headers, cfg.InputDir, usage)
		for _, w := range rowWarnings {
			warn(fmt.Sprintf("Fila %d: %s", n, w))
		}
		if err != nil {
			// Never leave a half-written item: DSpace would import it.
			os.RemoveAll(itemDir)
			warn(fmt.Sprintf("Fila %d: error, el ítem no se generó: %v", n, err))
			continue
		}
		res.ItemsProcessed++
	}

	// 5. Optional ZIP
	if cfg.Zip {
		l.OnProgress("Generando ZIP…", 92)
		if err := createZip(outDir, cfg.ZipPath()); err != nil {
			return fail(fmt.Errorf("no se pudo crear el ZIP: %w", err))
		}
		res.ZipFile = cfg.ZipPath()
	}

	// 6. Unused files
	names := make([]string, 0, len(usage))
	for name := range usage {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if usage[name] == 0 && !strings.HasSuffix(strings.ToLower(name), ".csv") && !strings.HasPrefix(name, ".") {
			warn("Archivo no referenciado en el CSV: " + name)
		}
	}

	l.OnProgress(fmt.Sprintf("Completado — %d ítems generados", res.ItemsProcessed), 100)
	res.Success = true
	res.FinishedAt = time.Now()
	l.OnComplete(res)
	return res
}

// columnKind says what a CSV column holds.
type columnKind int

const (
	colIgnored        columnKind = iota
	colFile                      // filename, bitstream, bitstreams
	colFileWithParams            // filename__bundle:X ...
	colFilegroup                 // ...filegroup... (a .tgz)
	colCollection                // ...collection...
	colMetadata                  // schema.element[.qualifier][lang]
)

// classifyColumn decides how a header is handled. Names are matched
// without regard to case.
func classifyColumn(header string) columnKind {
	lower := strings.ToLower(strings.TrimSpace(header))
	switch {
	case lower == "filename" || lower == "bitstream" || lower == "bitstreams":
		return colFile
	case strings.HasPrefix(lower, "filename__") || strings.HasPrefix(lower, "bitstream__") || strings.HasPrefix(lower, "bitstreams__"):
		return colFileWithParams
	case strings.Contains(lower, "filegroup"):
		return colFilegroup
	case strings.Contains(lower, "collection"):
		return colCollection
	case metadataPattern.MatchString(lower):
		return colMetadata
	}
	return colIgnored
}

// metadataPattern matches schema.element, schema.element.qualifier, with an
// optional [language] suffix.
var metadataPattern = regexp.MustCompile(`^[^.\[\]\s]+\.[^.\[\]\s]+(\.[^.\[\]\s]+)?(\[[^\]]*\])?$`)

func isBlankRow(row []string) bool {
	for _, v := range row {
		if strings.TrimSpace(v) != "" {
			return false
		}
	}
	return true
}

// processRow writes itemDir for one CSV row: dublin_core.xml,
// metadata_<schema>.xml, contents, collections and the copied files.
// Warnings do not stop the row; an error does (the caller removes itemDir).
func processRow(itemDir string, row, headers []string, inputDir string, usage map[string]int) (warnings []string, err error) {
	if err := os.MkdirAll(itemDir, 0o755); err != nil {
		return nil, err
	}

	contentsFile, err := os.Create(filepath.Join(itemDir, "contents"))
	if err != nil {
		return nil, err
	}
	contents := bufio.NewWriter(contentsFile)

	dc, err := newXMLWriter(filepath.Join(itemDir, "dublin_core.xml"), "dc")
	if err != nil {
		contentsFile.Close()
		return nil, err
	}
	others := map[string]*xmlWriter{}
	var order []string

	defer func() {
		keep := func(e error) {
			if err == nil && e != nil {
				err = e
			}
		}
		keep(dc.close())
		for _, s := range order {
			keep(others[s].close())
		}
		keep(contents.Flush())
		keep(contentsFile.Close())
	}()

	item := &itemFiles{dir: itemDir, contents: contents, inputDir: inputDir, usage: usage, seen: map[string]string{}}

	for j, header := range headers {
		if j >= len(row) {
			break
		}
		value := row[j]
		if strings.TrimSpace(value) == "" {
			continue
		}

		switch classifyColumn(header) {
		case colFile:
			err = item.copyFiles(value, "")
		case colFileWithParams:
			_, params, _ := strings.Cut(header, "__")
			err = item.copyFiles(value, params)
		case colFilegroup:
			_, params, _ := strings.Cut(header, "__")
			err = item.copyFilegroup(value, params)
		case colCollection:
			err = writeCollections(filepath.Join(itemDir, "collections"), value)
		case colMetadata:
			schema, _, _ := strings.Cut(strings.TrimSpace(header), ".")
			if schema == "dc" {
				dc.writeField(header, value)
				continue
			}
			w, ok := others[schema]
			if !ok {
				w, err = newXMLWriter(filepath.Join(itemDir, "metadata_"+schema+".xml"), schema)
				if err != nil {
					break
				}
				others[schema] = w
				order = append(order, schema)
			}
			w.writeField(header, value)
		}
		if err != nil {
			return append(warnings, item.warnings...), err
		}
	}
	return append(warnings, item.warnings...), nil
}

// itemFiles copies content files into one item folder and writes its
// contents file.
type itemFiles struct {
	dir      string
	contents io.Writer
	inputDir string
	usage    map[string]int
	seen     map[string]string // file name in the item -> where it came from
	warnings []string
}

// add records a file that will be written as name in the item folder. It
// returns false (and a warning) when that name is already taken.
func (it *itemFiles) add(name, source string) bool {
	if prev, ok := it.seen[name]; ok {
		if prev == source {
			it.warnings = append(it.warnings, fmt.Sprintf("el archivo %s aparece más de una vez; se incluyó una sola vez", name))
		} else {
			it.warnings = append(it.warnings, fmt.Sprintf("dos archivos se llaman %s (%s y %s); se incluyó solo el primero", name, prev, source))
		}
		return false
	}
	it.seen[name] = source
	return true
}

func (it *itemFiles) writeContents(name, localParams, globalParams string) error {
	_, err := io.WriteString(it.contents, contentsRow(name, localParams, globalParams)+"\n")
	return err
}

// safeParams drops contents parameters holding line breaks or tabs: they
// would add lines to the contents file (e.g. "../../etc/passwd", which old
// DSpace versions follow when importing).
func (it *itemFiles) safeParams(params, file string) string {
	if hasControl(params) {
		it.warnings = append(it.warnings, "los parámetros de "+file+" tienen saltos de línea o tabuladores; se ignoraron")
		return ""
	}
	return params
}

// copyFiles copies every file named in a filename cell ("a.pdf||b.pdf__param")
// into the item and adds a contents line per file. A missing file, or one
// outside the input folder, becomes a warning and the remaining files are
// still processed.
func (it *itemFiles) copyFiles(cell, globalParams string) error {
	for _, entry := range strings.Split(cell, separator) {
		name, localParams, _ := strings.Cut(strings.TrimSpace(entry), "__")
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		src, err := resolveInside(it.inputDir, name)
		switch {
		case errors.Is(err, errNotFound):
			it.warnings = append(it.warnings, "archivo no encontrado: "+filepath.Join(it.inputDir, name))
			continue
		case err != nil:
			it.warnings = append(it.warnings, "no se copió "+strings.Map(visible, name)+": "+err.Error())
			continue
		}
		localParams = it.safeParams(localParams, name)
		globalParams = it.safeParams(globalParams, name)
		base := filepath.Base(name)
		if !it.add(base, name) {
			continue
		}
		if err := copyFile(src, filepath.Join(it.dir, base)); err != nil {
			return err
		}
		it.usage[name]++
		if err := it.writeContents(base, localParams, globalParams); err != nil {
			return err
		}
	}
	return nil
}

// contentsRow builds a line of the SAF contents file:
// filename<TAB>param<TAB>param...
func contentsRow(filename, localParams, globalParams string) string {
	var b strings.Builder
	b.WriteString(filename)
	for _, p := range strings.Split(localParams+"__"+globalParams, "__") {
		if p = strings.TrimSpace(p); p != "" {
			b.WriteString("\t")
			b.WriteString(p)
		}
	}
	return b.String()
}

func writeCollections(path, cell string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	for _, h := range strings.Split(cell, separator) {
		if h = strings.TrimSpace(h); hasControl(h) {
			f.Close()
			return fmt.Errorf("el handle de colección %q tiene saltos de línea o tabuladores", h)
		}
		if h != "" {
			if _, err := f.WriteString(h + "\n"); err != nil {
				f.Close()
				return err
			}
		}
	}
	return f.Close()
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chtimes(dst, info.ModTime(), info.ModTime())
}

func scanDirectory(dir string) (map[string]int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("no se pudo leer el directorio de entrada %s: %w", dir, err)
	}
	usage := map[string]int{}
	for _, e := range entries {
		if e.Type().IsRegular() {
			usage[e.Name()] = 0
		}
	}
	return usage, nil
}

var itemDirPattern = regexp.MustCompile(`^item_\d+$`)

// OutputFolderState tells whether dir can be replaced by a new SAF package.
type OutputFolderState int

const (
	OutputMissing OutputFolderState = iota // does not exist yet
	OutputSAF                              // exists, holds only item_NNN folders: safe to replace
	OutputNotSAF                           // exists with other content: never deleted
	OutputIsFile                           // exists but is a file
)

// CheckOutputFolder inspects the folder Build would empty.
func CheckOutputFolder(dir string) OutputFolderState {
	info, err := os.Stat(dir)
	if err != nil {
		return OutputMissing
	}
	if !info.IsDir() {
		return OutputIsFile
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return OutputNotSAF
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") && !e.IsDir() { // .DS_Store, Thumbs-like files
			continue
		}
		if !e.IsDir() || !itemDirPattern.MatchString(e.Name()) {
			return OutputNotSAF
		}
	}
	return OutputSAF
}

// prepareOutputDir empties dir for a new package. It only deletes a folder
// that looks like a previous SAF package, so a mistyped name can never wipe
// unrelated files.
func prepareOutputDir(dir string) error {
	switch CheckOutputFolder(dir) {
	case OutputIsFile:
		return fmt.Errorf("%s existe y no es una carpeta", dir)
	case OutputNotSAF:
		return fmt.Errorf("la carpeta %s ya existe y no es un paquete SAF (contiene otros archivos); elija otro nombre o vacíela manualmente", dir)
	case OutputSAF:
		if err := os.RemoveAll(dir); err != nil {
			return fmt.Errorf("no se pudo limpiar %s: %w", dir, err)
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("no se pudo crear el directorio de salida %s: %w", dir, err)
	}
	return nil
}

// GenerateManifest writes a skeleton CSV at csvPath listing every file in the
// same folder (except dotfiles and the CSV itself), one per row. It returns
// how many files were listed.
func GenerateManifest(csvPath string) (int, error) {
	dir := filepath.Dir(csvPath)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	f, err := os.Create(csvPath)
	if err != nil {
		return 0, err
	}
	w := csv.NewWriter(f)
	w.Write([]string{"filename", "dc.title", "dc.contributor.author", "dc.date.issued", "dc.description.abstract", "dc.subject"})
	count := 0
	self := filepath.Base(csvPath)
	for _, e := range entries { // os.ReadDir returns entries sorted by name
		name := e.Name()
		if !e.Type().IsRegular() || strings.HasPrefix(name, ".") || name == self {
			continue
		}
		w.Write([]string{name})
		count++
	}
	w.Flush()
	if err := w.Error(); err != nil {
		f.Close()
		return count, err
	}
	return count, f.Close()
}
