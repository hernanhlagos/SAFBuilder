// Command safbuilder-gui is the desktop interface of SAFBuilder.
package main

import (
	"errors"
	"fmt"
	"image/color"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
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
	statusKind                               widget.Importance // success, warning, danger or medium (neutral)
	statusBg                                 *canvas.Rectangle // tinted box behind the status
	statusScroll                             *container.Scroll
	progress                                 *widget.ProgressBar // only shown while building
	details                                  *widget.Accordion   // the log; closed unless something needs a look
	previewCard                              *widget.Card
	dropZone                                 fyne.CanvasObject // shown instead of the preview when there is none
	run                                      *widget.Button
	editable                                 []fyne.Disableable

	table       *widget.Table
	tableData   [][]string             // row 0 = headers
	issues      map[[2]int][]saf.Issue // by {Row, Col} as saf reports them
	rowMark     map[int]saf.Severity   // data rows with a warning or an error: the worst
	cellInfo    *widget.Label          // under the table: the clicked cell in full
	previewKey  string                 // path + mod time of the CSV shown in the table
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
	pickCSV := widget.NewButtonWithIcon("Seleccionar archivo…", theme.FolderOpenIcon(), u.browseCSV)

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
	u.editable = []fyne.Disableable{u.csvPath, u.inputDir, u.outputDir, u.outputName, u.zip, browseCSV, browseIn, browseOut, validate, pickCSV}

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
			return container.NewStack(canvas.NewRectangle(color.Transparent), l)
		},
		u.updateCell,
	)
	u.table.OnSelected = u.showCell
	u.cellInfo = widget.NewLabel("")
	u.cellInfo.Wrapping = fyne.TextWrapWord
	u.cellInfo.TextStyle = fyne.TextStyle{Italic: true}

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

	// The preview takes all the room left; until there is a CSV to show,
	// a drop zone says what to do first.
	u.previewCard = widget.NewCard("", "Vista previa del CSV", container.NewBorder(nil, u.cellInfo, nil, nil, u.table))
	u.dropZone = newDropZone(pickCSV)
	u.updatePreview()

	// Most users never need the log: it stays closed and opens by itself
	// when the build reports a warning or an error.
	u.details = widget.NewAccordion(widget.NewAccordionItem("Detalles del proceso", withMinHeight(u.logList, 160)))

	u.progress = widget.NewProgressBar()
	u.progress.Max = 100
	u.progress.Hide()
	u.run = widget.NewButtonWithIcon("GENERAR PAQUETE SAF", theme.MediaPlayIcon(), u.runBuild)
	u.run.Importance = widget.HighImportance

	// The status can run to several wrapped lines: give it a fixed height
	// and let it scroll, so it never overlaps the preview below.
	u.statusScroll = container.NewVScroll(u.status)
	u.statusBg = canvas.NewRectangle(color.Transparent)
	u.statusBg.CornerRadius = theme.InputRadiusSize()
	summaryRow := container.NewBorder(nil, nil, nil, container.NewVBox(validate), u.summary)
	top := container.NewVBox(form, summaryRow, u.options, container.NewStack(u.statusBg, u.statusScroll))
	bottom := container.NewVBox(u.details, u.progress, u.run)
	u.setStatus("Seleccione un archivo CSV para comenzar.", widget.MediumImportance, false)
	center := container.NewStack(u.previewCard, u.dropZone)
	return container.NewPadded(container.NewBorder(top, bottom, nil, nil, center))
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
		if cfg.InputDir != "" && !isDir(cfg.InputDir) || v.NoFilesFound {
			u.openOptions() // the problem is in the options: show them
		}
		lines := []string{"✗ " + strings.Join(v.Errors, "\n✗ ")}
		if v.Headers == nil {
			u.clearPreview() // nothing readable to show
		} else {
			// The CSV could be read: show it, with the cells to fix.
			u.loadPreview(cfg.CSVFile)
			for _, w := range v.Warnings {
				lines = append(lines, "⚠ "+w)
			}
			u.setIssues(v.Issues)
			if u.hasMarks() {
				lines = append(lines, cellsHint)
			}
		}
		u.setStatus(strings.Join(lines, "\n"), widget.DangerImportance, false)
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
	u.setIssues(v.Issues)
	if u.hasMarks() {
		lines = append(lines, cellsHint)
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

// setStatus shows the validation result. The text keeps the theme's
// normal color (bright green or orange on white is hard to read); the kind
// of message is told by the icon and the tinted box around it.
func (u *ui) setStatus(text string, imp widget.Importance, canRun bool) {
	u.status.SetText(noCR(text))
	u.statusKind = imp
	if u.statusBg != nil {
		u.paintStatus()
	}
	if u.statusScroll != nil {
		u.fitStatus()
		u.statusScroll.ScrollToTop()
	}
	u.canRun = canRun
	if canRun && !u.building {
		u.run.Enable()
	} else {
		u.run.Disable()
	}
}

// paintStatus tints the box behind the status after its kind.
func (u *ui) paintStatus() {
	name := fyne.ThemeColorName("")
	switch u.statusKind {
	case widget.SuccessImportance:
		name = theme.ColorNameSuccess
	case widget.WarningImportance:
		name = theme.ColorNameWarning
	case widget.DangerImportance:
		name = theme.ColorNameError
	}
	if name == "" {
		u.statusBg.FillColor = color.Transparent
		u.statusBg.StrokeWidth = 0
	} else {
		c := u.themeColor(name)
		u.statusBg.FillColor = withAlpha(c, 0x24)
		u.statusBg.StrokeColor = withAlpha(c, 0xb0)
		u.statusBg.StrokeWidth = 1
	}
	u.statusBg.Refresh()
}

func (u *ui) themeColor(n fyne.ThemeColorName) color.Color {
	s := u.app.Settings()
	return s.Theme().Color(n, s.ThemeVariant())
}

func withAlpha(c color.Color, a uint8) color.Color {
	n := color.NRGBAModel.Convert(c).(color.NRGBA)
	n.A = a
	return n
}

// fitStatus sizes the status box to its text, up to five lines; longer
// messages scroll inside it.
func (u *ui) fitStatus() {
	width := u.statusScroll.Size().Width
	if width <= 0 {
		width = 860 // before the first layout: about the default window
	}
	width -= 2 * theme.InnerPadding()
	size, style := theme.TextSize(), u.status.TextStyle
	lineH := fyne.MeasureText("Ág", size, style).Height
	lines := 0
	for _, l := range strings.Split(u.status.Text, "\n") {
		w := fyne.MeasureText(l, size, style).Width
		lines += max(1, int(math.Ceil(float64(w/width))))
	}
	lines = min(lines, 5)
	h := float32(lines)*lineH + float32(lines-1)*theme.LineSpacing() + 2*theme.InnerPadding()
	u.statusScroll.SetMinSize(fyne.NewSize(0, h))
}

// updatePreview shows the table when it has rows, else the drop zone.
func (u *ui) updatePreview() {
	if u.previewCard == nil {
		return
	}
	if len(u.tableData) == 0 {
		u.previewCard.Hide()
		u.dropZone.Show()
	} else {
		u.dropZone.Hide()
		u.previewCard.Show()
	}
}

// newDropZone is the empty state: a framed area inviting to drop the CSV
// (the whole window accepts drops) or to pick it.
func newDropZone(pick *widget.Button) fyne.CanvasObject {
	frame := canvas.NewRectangle(color.Transparent)
	frame.StrokeColor = theme.Color(theme.ColorNameInputBorder)
	frame.StrokeWidth = 2
	frame.CornerRadius = 2 * theme.InputRadiusSize()
	icon := widget.NewIcon(theme.FileTextIcon())
	title := widget.NewLabelWithStyle("Arrastre aquí el CSV de metadatos", fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	or := widget.NewLabelWithStyle("o", fyne.TextAlignCenter, fyne.TextStyle{})
	hint := widget.NewLabelWithStyle("Por defecto, los archivos (PDF, imágenes…) se buscan en la carpeta del CSV.", fyne.TextAlignCenter, fyne.TextStyle{Italic: true})
	body := container.NewVBox(
		container.NewCenter(container.NewGridWrap(fyne.NewSize(64, 64), icon)),
		title, or, container.NewCenter(pick), hint,
	)
	return container.NewStack(frame, container.NewCenter(body))
}

// withMinHeight keeps obj at least h tall (a List alone has almost none).
func withMinHeight(obj fyne.CanvasObject, h float32) fyne.CanvasObject {
	spacer := canvas.NewRectangle(color.Transparent)
	spacer.SetMinSize(fyne.NewSize(0, h))
	return container.NewStack(spacer, obj)
}

func (u *ui) clearPreview() {
	u.tableData = nil
	u.previewKey = ""
	u.issues, u.rowMark = nil, nil
	u.table.Refresh()
	u.updatePreview()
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
	u.table.UnselectAll()
	u.cellInfo.SetText(cellHint)
	u.updatePreview()
	u.table.ScrollToTop()
	u.table.Refresh()
}

// --- marked cells -----------------------------------------------------------------

const cellsHint = "ℹ Las celdas marcadas en la vista previa muestran dónde; haga clic en una para ver el detalle."

const cellHint = "Haga clic en una celda para ver su contenido completo y, si está marcada, el problema."

// setIssues keeps the validation issues for the table to mark.
func (u *ui) setIssues(list []saf.Issue) {
	u.issues = map[[2]int][]saf.Issue{}
	u.rowMark = map[int]saf.Severity{}
	for _, is := range list {
		k := [2]int{is.Row, is.Col}
		u.issues[k] = append(u.issues[k], is)
		if is.Severity > saf.SeverityInfo && is.Row != saf.HeaderRow {
			u.rowMark[is.Row] = max(u.rowMark[is.Row], is.Severity)
		}
	}
	u.table.Refresh()
}

// hasMarks says whether a header or a row has a warning or an error.
func (u *ui) hasMarks() bool {
	if len(u.rowMark) > 0 {
		return true
	}
	for k, list := range u.issues {
		if k[0] == saf.HeaderRow && worst(list) > saf.SeverityInfo {
			return true
		}
	}
	return false
}

// severityMark is the symbol shown before a marked header, row number or
// message.
func severityMark(s saf.Severity) string {
	switch s {
	case saf.SeverityError:
		return "✗ "
	case saf.SeverityWarning:
		return "⚠ "
	}
	return "ℹ "
}

// issuesAt returns what applies to a table cell: its own issues, its row's
// (blank row) and, below the header, its column's when the column is
// ignored. Table row 0 is the header and column 0 the row number.
func (u *ui) issuesAt(row, col int) []saf.Issue {
	if u.issues == nil {
		return nil
	}
	r, c := row-1, col-1
	if row == 0 {
		r = saf.HeaderRow
	}
	var out []saf.Issue
	if col == 0 {
		if row > 0 {
			// The row number sums up its row, left to right.
			for c := saf.WholeRow; c < len(u.tableData[0]); c++ {
				out = append(out, u.issues[[2]int{r, c}]...)
			}
		}
		return out
	}
	out = append(out, u.issues[[2]int{r, c}]...)
	if row > 0 {
		out = append(out, u.issues[[2]int{r, saf.WholeRow}]...)
		for _, is := range u.issues[[2]int{saf.HeaderRow, c}] {
			if is.Severity == saf.SeverityInfo {
				out = append(out, is)
			}
		}
	}
	return out
}

func worst(list []saf.Issue) saf.Severity {
	s := saf.SeverityInfo
	for _, is := range list {
		s = max(s, is.Severity)
	}
	return s
}

// updateCell draws one table cell: red behind errors, amber behind
// warnings, grey for what the build leaves out, and ✗ or ⚠ before a marked
// header or row number.
func (u *ui) updateCell(id widget.TableCellID, o fyne.CanvasObject) {
	st := o.(*fyne.Container)
	bg, l := st.Objects[0].(*canvas.Rectangle), st.Objects[1].(*widget.Label)
	row := u.tableData[id.Row]
	text := ""
	if id.Col < len(row) {
		text = oneLine(row[id.Col])
	}
	l.TextStyle = fyne.TextStyle{Bold: id.Row == 0}
	l.Importance = widget.MediumImportance
	bg.FillColor = color.Transparent

	list := u.issuesAt(id.Row, id.Col)
	switch {
	case id.Col == 0 && id.Row > 0:
		if s, ok := u.rowMark[id.Row-1]; ok {
			text = severityMark(s) + text
		}
	case len(list) > 0 && worst(list) > saf.SeverityInfo:
		name := theme.ColorNameWarning
		if worst(list) == saf.SeverityError {
			name = theme.ColorNameError
		}
		bg.FillColor = withAlpha(u.themeColor(name), 0x50)
		if id.Row == 0 {
			text = severityMark(worst(list)) + text
		}
	case len(list) > 0:
		bg.FillColor = withAlpha(u.themeColor(theme.ColorNameDisabled), 0x28)
		l.Importance = widget.LowImportance
	}
	bg.Refresh()
	l.SetText(text)
}

// showCell writes the clicked cell in full under the table, with the
// problems found there.
func (u *ui) showCell(id widget.TableCellID) {
	if id.Row >= len(u.tableData) {
		return
	}
	header := ""
	if id.Col < len(u.tableData[0]) {
		header = u.tableData[0][id.Col]
	}
	var where string
	switch {
	case id.Row == 0:
		where = fmt.Sprintf("Columna %d: %s", id.Col, header)
	case id.Col == 0:
		where = fmt.Sprintf("Fila %d", id.Row)
	default:
		value := ""
		if row := u.tableData[id.Row]; id.Col < len(row) {
			value = row[id.Col]
		}
		if value == "" {
			value = "(vacía)"
		}
		where = fmt.Sprintf("Fila %d · %s: %s", id.Row, header, value)
	}
	for _, is := range u.issuesAt(id.Row, id.Col) {
		where += "\n" + severityMark(is.Severity) + is.Msg
	}
	u.cellInfo.SetText(noCR(where))
}

// --- build -------------------------------------------------------------------------

func (u *ui) appendLog(line string) {
	if strings.Contains(line, "[!]") || strings.Contains(line, "[X]") {
		u.details.Open(0) // something to look at
	}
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
	u.details.CloseAll()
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
		u.progress.Show()
	} else {
		u.run.SetText("GENERAR PAQUETE SAF")
		u.progress.Hide()
	}
}

func (u *ui) showSuccess(res saf.Result) {
	msg := fmt.Sprintf("%d ítems generados en %.1f s.\n\nPaquete: %s", res.ItemsProcessed, res.Duration().Seconds(), res.OutputDir)
	if res.ZipFile != "" {
		msg += "\nZIP: " + res.ZipFile
	}
	if n := len(res.Warnings); n > 0 {
		msg += fmt.Sprintf("\n\n⚠ %d advertencias: revise «Detalles del proceso».", n)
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
		g.u.run.SetText(fmt.Sprintf("Generando… %d %%", pct))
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
