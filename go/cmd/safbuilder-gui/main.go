// Command safbuilder-gui is the desktop interface of SAFBuilder.
package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/ncruces/zenity"

	"github.com/hernanhlagos/SAFBuilder/go/internal/saf"
)

// Preference keys.
const (
	prefCSV       = "lastCsv"
	prefInputDir  = "lastInputDir"
	prefOutputDir = "lastOutputDir"
	prefLastDir   = "lastDir" // where file choosers open
	prefZip       = "zip"
)

func main() {
	a := app.NewWithID("io.github.hernanhlagos.safbuilder")
	// The version comes from FyneApp.toml when packaged with `fyne package`.
	version := a.Metadata().Version
	if version == "" {
		version = "dev"
	}
	w := a.NewWindow("SAFBuilder " + version)
	u := newUI(a, w)
	w.SetContent(u.build())
	w.SetOnDropped(u.onDropped)
	w.Resize(fyne.NewSize(900, 720))
	w.CenterOnScreen()
	u.restore()
	w.ShowAndRun()
}

type ui struct {
	app fyne.App
	win fyne.Window

	csvPath, inputDir, outputDir, outputName *widget.Entry
	zip                                      *widget.Check
	summary                                  *widget.Label     // where files come from and what will be created
	options                                  *widget.Accordion // folders, name and ZIP; closed by default
	status                                   *widget.Label
	statusScroll                             *container.Scroll
	progress                                 *widget.ProgressBar
	run                                      *widget.Button
	editable                                 []fyne.Disableable

	table       *widget.Table
	tableData   [][]string // row 0 = headers
	previewKey  string     // path + mod time of the CSV shown in the table
	logList     *widget.List
	logLines    []string
	validateDue *time.Timer
	building    bool
	canRun      bool

	pick     picker // file chooser; nativePicker except in tests
	choosing bool   // a chooser is open

	// Test hooks.
	noDebounce bool          // tests call validate directly
	buildDone  chan struct{} // closed when a build has finished
	pickDone   chan struct{} // closed when a chooser has been answered
}

func newUI(a fyne.App, w fyne.Window) *ui {
	return &ui{app: a, win: w, pick: nativePicker}
}

func (u *ui) build() fyne.CanvasObject {
	u.csvPath = widget.NewEntry()
	u.csvPath.SetPlaceHolder("Seleccione o arrastre aquí el CSV de metadatos")
	u.inputDir = widget.NewEntry()
	u.inputDir.SetPlaceHolder("Por defecto: carpeta del CSV")
	u.outputDir = widget.NewEntry()
	u.outputDir.SetPlaceHolder("Por defecto: carpeta del CSV")
	u.outputName = widget.NewEntry()
	u.outputName.SetText(saf.DefaultOutputName)
	u.zip = widget.NewCheck("Crear también un ZIP", nil)
	u.zip.SetChecked(true)
	for _, e := range []*widget.Entry{u.csvPath, u.inputDir, u.outputDir, u.outputName} {
		e.OnChanged = func(string) { u.scheduleValidate() }
	}
	u.zip.OnChanged = func(bool) { u.scheduleValidate() }

	u.summary = widget.NewLabel("")
	u.summary.Wrapping = fyne.TextWrapWord
	u.summary.TextStyle = fyne.TextStyle{Italic: true}
	u.summary.Hide()

	u.status = widget.NewLabel("")
	u.status.Wrapping = fyne.TextWrapWord

	browse := func(f func()) *widget.Button {
		return widget.NewButtonWithIcon("", theme.FolderOpenIcon(), f)
	}
	browseCSV := browse(u.browseCSV)
	browseIn := browse(func() { u.browseDir(u.inputDir, "Seleccione la carpeta de archivos") })
	browseOut := browse(func() { u.browseDir(u.outputDir, "Seleccione la carpeta de destino") })
	validate := widget.NewButtonWithIcon("Validar", theme.ViewRefreshIcon(), u.validate)

	// Only the CSV is always visible: in most batches the files and the
	// package go in the CSV's folder, so the rest lives under "Opciones".
	form := container.New(&formLayout{},
		widget.NewLabel("Archivo CSV:"), u.csvPath, browseCSV,
	)
	optionsForm := container.New(&formLayout{},
		widget.NewLabel("Carpeta archivos:"), u.inputDir, browseIn,
		widget.NewLabel("Carpeta destino:"), u.outputDir, browseOut,
		widget.NewLabel("Nombre salida:"), u.outputName, layout.NewSpacer(),
	)
	u.options = widget.NewAccordion(widget.NewAccordionItem("Opciones", container.NewVBox(optionsForm, u.zip)))
	u.editable = []fyne.Disableable{u.csvPath, u.inputDir, u.outputDir, u.outputName, u.zip, browseCSV, browseIn, browseOut, validate}

	// Files added in Finder/Explorer while the app was in the background
	// are picked up as soon as the user comes back.
	u.app.Lifecycle().SetOnEnteredForeground(u.onForeground)

	u.table = widget.NewTable(
		func() (int, int) {
			if len(u.tableData) == 0 {
				return 0, 0
			}
			return len(u.tableData), len(u.tableData[0])
		},
		func() fyne.CanvasObject {
			// The template text gives cells a sensible default width.
			l := widget.NewLabel("Texto de ejemplo")
			l.Truncation = fyne.TextTruncateEllipsis
			return l
		},
		func(id widget.TableCellID, o fyne.CanvasObject) {
			l := o.(*widget.Label)
			row := u.tableData[id.Row]
			text := ""
			if id.Col < len(row) {
				text = row[id.Col]
			}
			l.TextStyle = fyne.TextStyle{Bold: id.Row == 0}
			l.SetText(oneLine(text))
		},
	)

	u.logList = widget.NewList(
		func() int { return len(u.logLines) },
		func() fyne.CanvasObject {
			l := widget.NewLabel("")
			l.TextStyle = fyne.TextStyle{Monospace: true}
			l.Wrapping = fyne.TextWrapWord
			return l
		},
		func(i widget.ListItemID, o fyne.CanvasObject) { o.(*widget.Label).SetText(u.logLines[i]) },
	)

	split := container.NewVSplit(
		widget.NewCard("", "Vista previa del CSV", u.table),
		widget.NewCard("", "Log de ejecución", u.logList),
	)
	split.SetOffset(0.55)

	u.progress = widget.NewProgressBar()
	u.progress.Max = 100
	u.run = widget.NewButtonWithIcon("GENERAR PAQUETE SAF", theme.MediaPlayIcon(), u.runBuild)
	u.run.Importance = widget.HighImportance

	// The status can run to several wrapped lines: give it a fixed height
	// and let it scroll, so it never overlaps the preview below.
	u.statusScroll = container.NewVScroll(u.status)
	u.statusScroll.SetMinSize(fyne.NewSize(0, 96))
	summaryRow := container.NewBorder(nil, nil, nil, container.NewVBox(validate), u.summary)
	top := container.NewVBox(form, summaryRow, u.options, u.statusScroll)
	bottom := container.NewVBox(u.progress, u.run)
	u.setStatus("Seleccione un archivo CSV para comenzar.", widget.MediumImportance, false)
	return container.NewPadded(container.NewBorder(top, bottom, nil, nil, split))
}

// restore fills the form from the last session.
func (u *ui) restore() {
	p := u.app.Preferences()
	u.zip.SetChecked(p.BoolWithFallback(prefZip, true))
	csv := p.String(prefCSV)
	if !isFile(csv) {
		return
	}
	u.csvPath.SetText(csv)
	for _, f := range []struct {
		entry *widget.Entry
		key   string
	}{{u.inputDir, prefInputDir}, {u.outputDir, prefOutputDir}} {
		dir := p.String(f.key)
		if !isDir(dir) {
			dir = filepath.Dir(csv)
		}
		f.entry.SetText(dir)
	}
	u.validate()
}

// --- choosing files ------------------------------------------------------------

// setCSV selects a new CSV. Folder fields that were empty, or still pointed
// at the previous CSV's folder, follow the new CSV.
func (u *ui) setCSV(path string) {
	oldDir := ""
	if prev := strings.TrimSpace(u.csvPath.Text); prev != "" {
		oldDir = filepath.Dir(prev)
	}
	dir := filepath.Dir(path)
	u.csvPath.SetText(path)
	u.app.Preferences().SetString(prefLastDir, dir)
	for _, e := range []*widget.Entry{u.inputDir, u.outputDir} {
		if t := strings.TrimSpace(e.Text); t == "" || t == oldDir {
			e.SetText(dir)
		}
	}
	u.validate()
}

func (u *ui) onDropped(_ fyne.Position, uris []fyne.URI) {
	if u.building {
		return
	}
	for _, uri := range uris {
		if strings.EqualFold(uri.Extension(), ".csv") {
			u.setCSV(uri.Path())
			return
		}
	}
	dialog.ShowInformation("Archivo no válido", "Arrastre un archivo .csv a la ventana.", u.win)
}

// startDir picks where a chooser opens: the current value if it is a
// folder, else the last folder used, else "" (the system default).
func (u *ui) startDir(current string) string {
	if dir := strings.TrimSpace(current); isDir(dir) {
		return dir
	}
	if dir := u.app.Preferences().String(prefLastDir); isDir(dir) {
		return dir
	}
	return ""
}

// picker shows a file or folder chooser and returns the chosen path.
// It returns zenity.ErrCanceled when the user cancels.
type picker func(title, startDir string, folder bool) (string, error)

// nativePicker uses the operating system's own dialog: Finder's panel on
// macOS, the Windows file dialog, zenity/kdialog on Linux.
func nativePicker(title, startDir string, folder bool) (string, error) {
	opts := []zenity.Option{zenity.Title(title)}
	if startDir != "" {
		opts = append(opts, zenity.Filename(startDir+string(os.PathSeparator)))
	}
	if folder {
		opts = append(opts, zenity.Directory())
	} else {
		opts = append(opts, zenity.FileFilters{{Name: "Archivos CSV", Patterns: []string{"*.csv"}, CaseFold: true}})
	}
	return zenity.SelectFile(opts...)
}

// choose runs the native chooser off the UI thread (it blocks until the
// user answers). If no native dialog is available, fallback shows Fyne's.
func (u *ui) choose(title, start string, folder bool, done func(string), fallback func()) {
	if u.choosing {
		return
	}
	u.choosing = true
	go func() {
		path, err := u.pick(title, start, folder)
		fyne.DoAndWait(func() {
			u.choosing = false
			switch {
			case err == nil && path != "":
				done(path)
			case err == nil || errors.Is(err, zenity.ErrCanceled):
				// cancelled: nothing to do
			default:
				fallback()
			}
			u.win.RequestFocus()
		})
		if u.pickDone != nil {
			close(u.pickDone)
		}
	}()
}

func (u *ui) browseCSV() {
	start := u.startDir(filepath.Dir(strings.TrimSpace(u.csvPath.Text)))
	u.choose("Seleccione el CSV de metadatos", start, false, u.setCSV, func() { u.fyneBrowseCSV(start) })
}

func (u *ui) browseDir(target *widget.Entry, title string) {
	start := u.startDir(target.Text)
	set := func(path string) {
		target.SetText(path)
		u.validate()
	}
	u.choose(title, start, true, set, func() { u.fyneBrowseDir(start, set) })
}

// fyneLister turns a folder into a starting location for Fyne's dialogs.
func fyneLister(dir string) fyne.ListableURI {
	if dir == "" {
		return nil
	}
	l, err := storage.ListerForURI(storage.NewFileURI(dir))
	if err != nil {
		return nil
	}
	return l
}

// fyneBrowseCSV is the fallback chooser drawn by Fyne itself.
func (u *ui) fyneBrowseCSV(start string) {
	d := dialog.NewFileOpen(func(r fyne.URIReadCloser, err error) {
		if err != nil || r == nil {
			return
		}
		r.Close()
		u.setCSV(r.URI().Path())
	}, u.win)
	d.SetFilter(storage.NewExtensionFileFilter([]string{".csv", ".CSV"}))
	if l := fyneLister(start); l != nil {
		d.SetLocation(l)
	}
	d.Resize(fyne.NewSize(800, 550))
	d.Show()
}

// fyneBrowseDir is the fallback folder chooser drawn by Fyne itself.
func (u *ui) fyneBrowseDir(start string, set func(string)) {
	d := dialog.NewFolderOpen(func(l fyne.ListableURI, err error) {
		if err != nil || l == nil {
			return
		}
		set(l.Path())
	}, u.win)
	if l := fyneLister(start); l != nil {
		d.SetLocation(l)
	}
	d.Resize(fyne.NewSize(800, 550))
	d.Show()
}

// --- validation ------------------------------------------------------------------

// scheduleValidate validates shortly after the user stops typing.
func (u *ui) scheduleValidate() {
	if u.noDebounce {
		return
	}
	if u.validateDue != nil {
		u.validateDue.Stop()
	}
	u.validateDue = time.AfterFunc(400*time.Millisecond, func() { fyne.Do(u.validate) })
}

func (u *ui) config() saf.Config {
	return saf.Config{
		CSVFile:    strings.TrimSpace(u.csvPath.Text),
		InputDir:   strings.TrimSpace(u.inputDir.Text),
		OutputDir:  strings.TrimSpace(u.outputDir.Text),
		OutputName: strings.TrimSpace(u.outputName.Text),
		Zip:        u.zip.Checked,
	}
}

// validate checks the CSV and the output settings, shows the result and
// enables the run button only when a build can start.
func (u *ui) validate() {
	if u.building {
		return
	}
	cfg := u.config()
	if cfg.CSVFile == "" {
		u.clearPreview()
		u.summary.Hide()
		u.setStatus("Seleccione un archivo CSV para comenzar.", widget.MediumImportance, false)
		return
	}
	u.summary.SetText(summaryText(cfg))
	u.summary.Show()

	v := saf.ValidateCSV(cfg.CSVFile, cfg.InputDir)
	if !v.Valid() {
		if cfg.InputDir != "" && !isDir(cfg.InputDir) {
			u.openOptions() // the problem is in the options: show them
		}
		u.clearPreview()
		u.setStatus("✗ "+strings.Join(v.Errors, "\n✗ "), widget.DangerImportance, false)
		return
	}
	u.loadPreview(cfg.CSVFile)

	var lines []string
	files := ""
	if n := len(v.MissingFiles); n > 0 {
		files = fmt.Sprintf(", %d archivos faltantes", n)
	}
	lines = append(lines, fmt.Sprintf("CSV válido [%s]: %d columnas, %d filas%s.", v.Charset, len(v.Headers), v.Rows-v.BlankRows, files))
	for _, w := range v.Warnings {
		lines = append(lines, "⚠ "+w)
	}

	// Output folder: name, safety and whether it will be replaced.
	norm, err := cfg.Normalize()
	if err != nil {
		u.openOptions()
		lines = append(lines, "✗ "+capitalize(err.Error()))
		u.setStatus(strings.Join(lines, "\n"), widget.DangerImportance, false)
		return
	}
	switch saf.CheckOutputFolder(norm.OutputPath()) {
	case saf.OutputNotSAF:
		u.openOptions()
		lines = append(lines, "✗ La carpeta "+norm.OutputPath()+" ya existe y no es un paquete SAF. Elija otro nombre de salida.")
		u.setStatus(strings.Join(lines, "\n"), widget.DangerImportance, false)
		return
	case saf.OutputIsFile:
		u.openOptions()
		lines = append(lines, "✗ "+norm.OutputPath()+" existe y es un archivo. Elija otro nombre de salida.")
		u.setStatus(strings.Join(lines, "\n"), widget.DangerImportance, false)
		return
	case saf.OutputSAF:
		lines = append(lines, "ℹ Se reemplazará el paquete existente en "+norm.OutputPath()+".")
	}

	imp := widget.SuccessImportance
	if len(v.Warnings) > 0 {
		imp = widget.WarningImportance
		lines[0] = "⚠ " + lines[0]
	} else {
		lines[0] = "✓ " + lines[0]
	}
	u.setStatus(strings.Join(lines, "\n"), imp, true)
}

// openOptions expands "Opciones" (used when a problem is in there).
func (u *ui) openOptions() {
	if u.options != nil {
		u.options.Open(0)
	}
}

// onForeground revalidates when the user comes back to the window, e.g.
// after copying missing files into the folder.
func (u *ui) onForeground() {
	if u.building || strings.TrimSpace(u.csvPath.Text) == "" {
		return
	}
	u.validate()
}

// summaryText says, in one or two lines, where the files are read from
// and what will be created.
func summaryText(cfg saf.Config) string {
	csvDir := filepath.Dir(cfg.CSVFile)
	files := "misma carpeta del CSV"
	if cfg.InputDir != "" && filepath.Clean(cfg.InputDir) != filepath.Clean(csvDir) {
		files = cfg.InputDir
	}
	dir, name := cfg.OutputDir, cfg.OutputName
	if dir == "" {
		dir = csvDir
	}
	if name == "" {
		name = saf.DefaultOutputName
	}
	if saf.ValidateOutputName(name) != nil {
		return "Archivos: " + files // the status explains the bad name
	}
	out := "Se creará: " + filepath.Join(dir, name)
	if cfg.Zip {
		out += " y " + name + ".zip"
	}
	return "Archivos: " + files + "\n" + out
}

func (u *ui) setStatus(text string, imp widget.Importance, canRun bool) {
	u.status.SetText(noCR(text))
	u.status.Importance = imp
	u.status.Refresh()
	if u.statusScroll != nil {
		u.statusScroll.ScrollToTop()
	}
	u.canRun = canRun
	if canRun && !u.building {
		u.run.Enable()
	} else {
		u.run.Disable()
	}
}

func (u *ui) clearPreview() {
	u.tableData = nil
	u.previewKey = ""
	u.table.Refresh()
}

// loadPreview shows the CSV in the table, unless that exact file version is
// already shown (validation runs often; this keeps the scroll position).
func (u *ui) loadPreview(path string) {
	info, err := os.Stat(path)
	if err != nil {
		return
	}
	key := path + "|" + info.ModTime().String()
	if key == u.previewKey {
		return
	}
	data, err := saf.ReadCSV(path, false)
	if err != nil {
		u.clearPreview()
		return
	}
	rows := make([][]string, 0, len(data.Rows)+1)
	rows = append(rows, append([]string{"#"}, data.Headers...))
	for i, r := range data.Rows {
		rows = append(rows, append([]string{fmt.Sprint(i + 1)}, r...))
	}
	// Size the columns before the rows are shown.
	u.tableData = nil
	u.table.SetColumnWidth(0, 50)
	for c := 1; c <= len(data.Headers); c++ {
		u.table.SetColumnWidth(c, 160)
	}
	u.tableData = rows
	u.previewKey = key
	u.table.ScrollToTop()
	u.table.Refresh()
}

// --- build -------------------------------------------------------------------------

func (u *ui) appendLog(line string) {
	u.logLines = append(u.logLines, oneLine(line))
	u.logList.Refresh()
	u.logList.ScrollToBottom()
}

func (u *ui) runBuild() {
	u.validate()
	if !u.canRun {
		return
	}
	cfg, err := u.config().Normalize()
	if err != nil {
		dialog.ShowError(errors.New(capitalize(err.Error())), u.win)
		return
	}
	if saf.CheckOutputFolder(cfg.OutputPath()) == saf.OutputSAF {
		msg := fmt.Sprintf("La carpeta\n%s\nya existe y se reemplazará.", cfg.OutputPath())
		if cfg.Zip && isFile(cfg.ZipPath()) {
			msg += "\nTambién se reemplazará el ZIP."
		}
		body := widget.NewLabel(msg)
		body.Alignment = fyne.TextAlignCenter
		dialog.NewCustomConfirm("Reemplazar paquete", "Reemplazar", "Cancelar", body, func(ok bool) {
			if ok {
				u.startBuild(cfg)
			}
		}, u.win).Show()
		return
	}
	u.startBuild(cfg)
}

func (u *ui) startBuild(cfg saf.Config) {
	p := u.app.Preferences()
	p.SetString(prefCSV, cfg.CSVFile)
	p.SetString(prefInputDir, cfg.InputDir)
	p.SetString(prefOutputDir, cfg.OutputDir)
	p.SetBool(prefZip, cfg.Zip)

	u.setBuilding(true)
	u.logLines = nil
	u.logList.Refresh()
	u.progress.SetValue(0)

	l := &guiListener{u: u}
	go func() {
		res := saf.Build(cfg, l)
		lastError := l.lastError
		fyne.DoAndWait(func() {
			u.setBuilding(false)
			if !res.Success {
				msg := strings.TrimPrefix(lastError, "Error fatal: ")
				if msg == "" {
					msg = "el proceso terminó con errores"
				}
				dialog.ShowError(errors.New(capitalize(msg)), u.win)
				u.validate()
				return
			}
			summary := fmt.Sprintf("Resumen: %d ítems generados", res.ItemsProcessed)
			if n := len(res.Warnings); n > 0 {
				summary += fmt.Sprintf(", %d advertencias (líneas [!] arriba)", n)
			}
			u.appendLog("")
			u.appendLog(summary + ".")
			u.showSuccess(res)
			u.validate()
		})
		if u.buildDone != nil {
			close(u.buildDone)
		}
	}()
}

func (u *ui) setBuilding(on bool) {
	u.building = on
	for _, w := range u.editable {
		if on {
			w.Disable()
		} else {
			w.Enable()
		}
	}
	if on {
		u.run.Disable()
		u.run.SetText("Generando…")
	} else {
		u.run.SetText("GENERAR PAQUETE SAF")
	}
}

func (u *ui) showSuccess(res saf.Result) {
	msg := fmt.Sprintf("%d ítems generados en %.1f s.\n\nPaquete: %s", res.ItemsProcessed, res.Duration().Seconds(), res.OutputDir)
	if res.ZipFile != "" {
		msg += "\nZIP: " + res.ZipFile
	}
	if n := len(res.Warnings); n > 0 {
		msg += fmt.Sprintf("\n\n⚠ %d advertencias: revise el log.", n)
	}
	body := widget.NewLabel(msg)
	body.Wrapping = fyne.TextWrapWord
	d := dialog.NewCustomConfirm("Proceso completado", "Abrir carpeta", "Cerrar", body, func(open bool) {
		if open {
			u.openFolder(res.OutputDir)
		}
	}, u.win)
	d.Resize(fyne.NewSize(560, 0))
	d.Show()
}

func (u *ui) openFolder(dir string) {
	link, err := url.Parse(storage.NewFileURI(dir).String())
	if err == nil {
		err = u.app.OpenURL(link)
	}
	if err != nil {
		dialog.ShowError(fmt.Errorf("no se pudo abrir %s: %w", dir, err), u.win)
	}
}

// guiListener forwards build progress to the UI thread. Each call waits
// for the UI update, so updates stay in order and all of them have run by
// the time Build returns.
type guiListener struct {
	u         *ui
	lastError string // written and read on the build goroutine
}

func (g *guiListener) OnProgress(msg string, pct int) {
	fyne.DoAndWait(func() {
		g.u.progress.SetValue(float64(pct))
		g.u.appendLog(" - " + msg)
	})
}

func (g *guiListener) OnWarning(msg string) {
	fyne.DoAndWait(func() { g.u.appendLog(" [!] " + msg) })
}

func (g *guiListener) OnError(msg string) {
	g.lastError = msg
	fyne.DoAndWait(func() { g.u.appendLog(" [X] " + msg) })
}

func (g *guiListener) OnComplete(saf.Result) {}

// --- helpers -------------------------------------------------------------------------

func isFile(p string) bool {
	info, err := os.Stat(p)
	return p != "" && err == nil && info.Mode().IsRegular()
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return p != "" && err == nil && info.IsDir()
}

// oneLine shows line breaks inside a CSV cell as " ↵ ". Fyne's text
// truncation panics on a carriage return, and a table cell has one line.
func oneLine(s string) string {
	if !strings.ContainsAny(s, "\r\n") {
		return s
	}
	return strings.NewReplacer("\r\n", " ↵ ", "\r", " ↵ ", "\n", " ↵ ").Replace(s)
}

// noCR drops carriage returns but keeps line feeds (the status label is
// multi-line on purpose).
func noCR(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

// formLayout lays out label | entry | button rows; the entry column stretches.
type formLayout struct{}

func (formLayout) cols(objs []fyne.CanvasObject) (labelW, btnW float32) {
	for i := 0; i+2 < len(objs); i += 3 {
		labelW = max(labelW, objs[i].MinSize().Width)
		btnW = max(btnW, objs[i+2].MinSize().Width)
	}
	return
}

func (f formLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	labelW, btnW := f.cols(objs)
	var h, entryW float32
	for i := 0; i+2 < len(objs); i += 3 {
		h += max(objs[i].MinSize().Height, objs[i+1].MinSize().Height, objs[i+2].MinSize().Height) + theme.Padding()
		entryW = max(entryW, objs[i+1].MinSize().Width)
	}
	return fyne.NewSize(labelW+entryW+btnW+2*theme.Padding(), h)
}

func (f formLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	labelW, btnW := f.cols(objs)
	p := theme.Padding()
	entryW := size.Width - labelW - btnW - 2*p
	var y float32
	for i := 0; i+2 < len(objs); i += 3 {
		h := max(objs[i].MinSize().Height, objs[i+1].MinSize().Height, objs[i+2].MinSize().Height)
		objs[i].Move(fyne.NewPos(0, y))
		objs[i].Resize(fyne.NewSize(labelW, h))
		objs[i+1].Move(fyne.NewPos(labelW+p, y))
		objs[i+1].Resize(fyne.NewSize(entryW, h))
		objs[i+2].Move(fyne.NewPos(labelW+entryW+2*p, y))
		objs[i+2].Resize(fyne.NewSize(btnW, h))
		y += h + p
	}
}
