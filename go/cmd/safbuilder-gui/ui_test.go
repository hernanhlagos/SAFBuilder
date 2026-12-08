package main

import (
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/ncruces/zenity"

	"github.com/hernanhlagos/SAFBuilder/go/internal/saf"
)

var sampleDir = filepath.Join("..", "..", "..", "src", "sample_data")

// newTestUI builds the window with a throw-away app and preferences.
func newTestUI(t *testing.T) (*ui, fyne.Window) {
	t.Helper()
	a := test.NewTempApp(t)
	w := test.NewTempWindow(t, nil)
	u := newUI(a, w)
	u.noDebounce = true
	w.SetContent(u.build())
	w.Resize(fyne.NewSize(900, 720))
	return u, w
}

// workspace copies a sample CSV and two PDFs into a temp folder.
func workspace(t *testing.T, csvName string) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range []string{csvName, "Alabama.pdf", "Alaska.pdf"} {
		b, err := os.ReadFile(filepath.Join(sampleDir, f))
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(dir, f), b, 0o644)
	}
	return filepath.Join(dir, csvName)
}

func writeCSV(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.pdf"), []byte("A"), 0o644)
	p := filepath.Join(dir, "m.csv")
	os.WriteFile(p, []byte(content), 0o644)
	return p
}

func TestInitialState(t *testing.T) {
	u, _ := newTestUI(t)
	if !u.run.Disabled() {
		t.Error("run must be disabled without a CSV")
	}
	if !strings.Contains(u.status.Text, "Seleccione") {
		t.Errorf("status = %q", u.status.Text)
	}
	if u.outputName.Text != "SimpleArchiveFormat" || !u.zip.Checked {
		t.Error("defaults not set")
	}
	if !u.dropZone.Visible() || u.previewCard.Visible() {
		t.Error("empty state must show the drop zone, not the preview")
	}
	if u.progress.Visible() || u.details.Items[0].Open {
		t.Error("progress and log must be hidden before a build")
	}
	if u.statusBg.StrokeWidth != 0 {
		t.Error("neutral status must have no box")
	}
}

func TestValidCSVEnablesRun(t *testing.T) {
	u, _ := newTestUI(t)
	csv := writeCSV(t, "filename,dc.title\na.pdf,A\n")
	u.setCSV(csv)

	if u.run.Disabled() {
		t.Fatalf("run disabled; status = %q", u.status.Text)
	}
	if u.statusKind != widget.SuccessImportance || !strings.HasPrefix(u.status.Text, "✓") {
		t.Errorf("status = %q (%v)", u.status.Text, u.statusKind)
	}
	if u.inputDir.Text != filepath.Dir(csv) || u.outputDir.Text != filepath.Dir(csv) {
		t.Error("folders not filled from the CSV")
	}
	if len(u.tableData) != 2 || u.tableData[0][0] != "#" || u.tableData[1][1] != "a.pdf" {
		t.Errorf("preview = %q", u.tableData)
	}
	if u.dropZone.Visible() || !u.previewCard.Visible() {
		t.Error("a valid CSV must show the preview")
	}
	if u.statusBg.StrokeWidth == 0 || u.status.Importance != widget.MediumImportance {
		t.Error("status must be dark text in a tinted box")
	}
	u.csvPath.SetText("")
	u.validate()
	if !u.dropZone.Visible() {
		t.Error("clearing the CSV must bring back the drop zone")
	}
}

func TestWarningsKeepRunEnabled(t *testing.T) {
	u, _ := newTestUI(t)
	u.setCSV(workspace(t, "AAA_batch-metadata.csv")) // 54 PDFs missing
	if u.run.Disabled() {
		t.Fatal("warnings must not block the build")
	}
	if u.statusKind != widget.WarningImportance || !strings.Contains(u.status.Text, "54 archivos faltantes") {
		t.Errorf("status = %q", u.status.Text)
	}
	if len(u.tableData) != 57 {
		t.Errorf("preview rows = %d, want 57", len(u.tableData))
	}
}

func TestErrorsDisableRun(t *testing.T) {
	cases := map[string]func(u *ui){
		"non-UTF-8 CSV": func(u *ui) { u.setCSV(workspace(t, "AAA_batch-metadata_8859.csv")) },
		"missing CSV":   func(u *ui) { u.csvPath.SetText("/no/such/file.csv"); u.validate() },
		"no file column": func(u *ui) {
			u.setCSV(writeCSV(t, "dc.title\nx\n"))
		},
		"bad output name": func(u *ui) {
			u.setCSV(writeCSV(t, "filename,dc.title\na.pdf,A\n"))
			u.outputName.SetText("../fuera")
			u.validate()
		},
		"output name dot": func(u *ui) {
			u.setCSV(writeCSV(t, "filename,dc.title\na.pdf,A\n"))
			u.outputName.SetText(".")
			u.validate()
		},
		"missing input folder": func(u *ui) {
			u.setCSV(writeCSV(t, "filename,dc.title\na.pdf,A\n"))
			u.inputDir.SetText("/no/such/folder")
			u.validate()
		},
		"existing non-SAF output": func(u *ui) {
			csv := writeCSV(t, "filename,dc.title\na.pdf,A\n")
			out := filepath.Join(filepath.Dir(csv), "Tesis")
			os.Mkdir(out, 0o755)
			os.WriteFile(filepath.Join(out, "x.docx"), nil, 0o644)
			u.setCSV(csv)
			u.outputName.SetText("Tesis")
			u.validate()
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			u, _ := newTestUI(t)
			setup(u)
			if !u.run.Disabled() {
				t.Errorf("run enabled; status = %q", u.status.Text)
			}
			if u.statusKind != widget.DangerImportance || !strings.Contains(u.status.Text, "✗") {
				t.Errorf("status = %q (%v)", u.status.Text, u.statusKind)
			}
		})
	}
}

func TestErrorThenFixReenablesRun(t *testing.T) {
	u, _ := newTestUI(t)
	u.setCSV(writeCSV(t, "filename,dc.title\na.pdf,A\n"))
	u.outputName.SetText("a/b")
	u.validate()
	if !u.run.Disabled() {
		t.Fatal("bad name must disable run")
	}
	u.outputName.SetText("Bueno")
	u.validate()
	if u.run.Disabled() {
		t.Errorf("fixed name must enable run; status = %q", u.status.Text)
	}
}

func TestExistingPackageIsAnnounced(t *testing.T) {
	u, _ := newTestUI(t)
	csv := writeCSV(t, "filename,dc.title\na.pdf,A\n")
	os.MkdirAll(filepath.Join(filepath.Dir(csv), "SimpleArchiveFormat", "item_001"), 0o755)
	u.setCSV(csv)
	if u.run.Disabled() || !strings.Contains(u.status.Text, "Se reemplazará") {
		t.Errorf("status = %q", u.status.Text)
	}
}

func TestSetCSVFollowsFolders(t *testing.T) {
	u, _ := newTestUI(t)
	first := writeCSV(t, "filename,dc.title\na.pdf,A\n")
	second := writeCSV(t, "filename,dc.title\na.pdf,A\n")
	custom := t.TempDir()

	u.setCSV(first)
	u.outputDir.SetText(custom) // the user picked another destination
	u.setCSV(second)

	if u.inputDir.Text != filepath.Dir(second) {
		t.Errorf("input folder did not follow the new CSV: %s", u.inputDir.Text)
	}
	if u.outputDir.Text != custom {
		t.Errorf("custom destination was overwritten: %s", u.outputDir.Text)
	}
}

func TestDrop(t *testing.T) {
	u, w := newTestUI(t)
	csv := writeCSV(t, "filename,dc.title\na.pdf,A\n")

	u.onDropped(fyne.Position{}, []fyne.URI{storage.NewFileURI(filepath.Join(filepath.Dir(csv), "a.pdf"))})
	if w.Canvas().Overlays().Top() == nil {
		t.Error("dropping a non-CSV must show a message")
	}
	w.Canvas().Overlays().Remove(w.Canvas().Overlays().Top())

	u.onDropped(fyne.Position{}, []fyne.URI{storage.NewFileURI(csv)})
	if u.csvPath.Text != csv || u.run.Disabled() {
		t.Errorf("dropped CSV not loaded: path=%q status=%q", u.csvPath.Text, u.status.Text)
	}
}

func TestRestoreLastSession(t *testing.T) {
	u, _ := newTestUI(t)
	csv := writeCSV(t, "filename,dc.title\na.pdf,A\n")
	out := t.TempDir()
	p := u.app.Preferences()
	p.SetString(prefCSV, csv)
	p.SetString(prefOutputDir, out)
	p.SetString(prefInputDir, "/no/longer/exists")
	p.SetBool(prefZip, false)

	u.restore()
	if u.csvPath.Text != csv || u.outputDir.Text != out {
		t.Errorf("not restored: csv=%q out=%q", u.csvPath.Text, u.outputDir.Text)
	}
	if u.inputDir.Text != filepath.Dir(csv) {
		t.Errorf("missing input folder must fall back to the CSV folder: %q", u.inputDir.Text)
	}
	if u.zip.Checked {
		t.Error("zip preference not restored")
	}
	if u.run.Disabled() {
		t.Errorf("restored CSV not validated: %q", u.status.Text)
	}
}

func TestRestoreIgnoresMissingCSV(t *testing.T) {
	u, _ := newTestUI(t)
	u.app.Preferences().SetString(prefCSV, "/no/such/file.csv")
	u.restore()
	if u.csvPath.Text != "" {
		t.Errorf("missing CSV restored: %q", u.csvPath.Text)
	}
}

func waitBuild(t *testing.T, u *ui) {
	t.Helper()
	select {
	case <-u.buildDone:
	case <-time.After(20 * time.Second):
		t.Fatal("build did not finish")
	}
}

func TestBuildEndToEnd(t *testing.T) {
	u, w := newTestUI(t)
	csv := workspace(t, "AAA_batch-metadata.csv")
	out := t.TempDir()
	u.setCSV(csv)
	u.outputDir.SetText(out)
	u.outputName.SetText("Paquete")
	u.validate()

	u.buildDone = make(chan struct{})
	u.runBuild()
	if !u.progress.Visible() {
		t.Error("progress hidden while building")
	}
	waitBuild(t, u)

	if u.progress.Visible() || u.run.Text != "GENERAR PAQUETE SAF" {
		t.Errorf("progress still shown after the build (button %q)", u.run.Text)
	}
	if !u.details.Items[0].Open {
		t.Error("warnings must open the log")
	}
	for _, p := range []string{"Paquete/item_001/Alabama.pdf", "Paquete/item_056/dublin_core.xml", "Paquete.zip"} {
		if _, err := os.Stat(filepath.Join(out, p)); err != nil {
			t.Errorf("%s missing", p)
		}
	}
	if u.building || u.csvPath.Disabled() {
		t.Error("form still locked after the build")
	}
	if u.progress.Value != 100 {
		t.Errorf("progress = %v", u.progress.Value)
	}
	if w.Canvas().Overlays().Top() == nil {
		t.Error("no completion dialog")
	}
	if len(u.logLines) == 0 || !strings.Contains(strings.Join(u.logLines, "\n"), "[!]") {
		t.Error("warnings not logged")
	}
	if last := u.logLines[len(u.logLines)-1]; !strings.Contains(last, "Resumen: 56 ítems generados, 54 advertencias") {
		t.Errorf("last log line = %q", last)
	}
	if got := u.app.Preferences().String(prefOutputDir); got != out {
		t.Errorf("destination not saved: %q", got)
	}
	// Now the package exists: the status says it will be replaced.
	if !strings.Contains(u.status.Text, "Se reemplazará") {
		t.Errorf("status after build = %q", u.status.Text)
	}
}

func TestRunAsksBeforeReplacing(t *testing.T) {
	u, w := newTestUI(t)
	csv := writeCSV(t, "filename,dc.title\na.pdf,A\n")
	old := filepath.Join(filepath.Dir(csv), "SimpleArchiveFormat", "item_009")
	os.MkdirAll(old, 0o755)
	u.setCSV(csv)

	u.runBuild()
	if w.Canvas().Overlays().Top() == nil {
		t.Fatal("no confirmation dialog")
	}
	if u.building {
		t.Error("build started before confirming")
	}
	if _, err := os.Stat(old); err != nil {
		t.Error("existing package removed before confirming")
	}
}

func TestSetBuildingLocksForm(t *testing.T) {
	u, _ := newTestUI(t)
	u.setBuilding(true)
	for _, w := range u.editable {
		if !w.Disabled() {
			t.Errorf("%T still enabled during build", w)
		}
	}
	if !u.run.Disabled() {
		t.Error("run enabled during build")
	}
	u.setBuilding(false)
	if u.csvPath.Disabled() {
		t.Error("form not unlocked")
	}
}

func TestCapitalize(t *testing.T) {
	for in, want := range map[string]string{"": "", "abc": "Abc", "él": "Él", "X": "X"} {
		if got := capitalize(in); got != want {
			t.Errorf("capitalize(%q) = %q", in, got)
		}
	}
}

func TestFormLayout(t *testing.T) {
	objs := []fyne.CanvasObject{
		widget.NewLabel("Etiqueta larga:"), widget.NewEntry(), widget.NewButton("B", nil),
		widget.NewLabel("Corta:"), widget.NewEntry(), widget.NewButton("Botón ancho", nil),
	}
	l := formLayout{}
	min := l.MinSize(objs)
	l.Layout(objs, fyne.NewSize(800, min.Height))
	if objs[1].Position().X != objs[4].Position().X {
		t.Error("entries not aligned")
	}
	if objs[1].Size().Width <= 0 || objs[1].Position().X+objs[1].Size().Width > objs[2].Position().X {
		t.Error("entry overlaps the button")
	}
	if objs[3].Position().Y <= objs[0].Position().Y {
		t.Error("rows not stacked")
	}
}

// fakePicker answers choosers in tests and records how it was called.
type fakePicker struct {
	path   string
	err    error
	calls  int
	title  string
	start  string
	folder bool
}

func (f *fakePicker) pick(title, start string, folder bool) (string, error) {
	f.calls++
	f.title, f.start, f.folder = title, start, folder
	return f.path, f.err
}

// answer runs one chooser click with the fake picker and waits for it.
func answer(t *testing.T, u *ui, f *fakePicker, click func()) {
	t.Helper()
	u.pick = f.pick
	u.pickDone = make(chan struct{})
	click()
	select {
	case <-u.pickDone:
	case <-time.After(5 * time.Second):
		t.Fatal("chooser did not return")
	}
}

func TestBrowseCSVNative(t *testing.T) {
	u, w := newTestUI(t)
	csv := writeCSV(t, "filename,dc.title\na.pdf,A\n")
	f := &fakePicker{path: csv}
	answer(t, u, f, u.browseCSV)

	if f.folder || !strings.Contains(f.title, "CSV") {
		t.Errorf("called as folder=%v title=%q", f.folder, f.title)
	}
	if u.csvPath.Text != csv || u.run.Disabled() {
		t.Errorf("CSV not loaded: %q / %q", u.csvPath.Text, u.status.Text)
	}
	if w.Canvas().Overlays().Top() != nil {
		t.Error("the Fyne fallback must not open when the native dialog works")
	}
	if u.app.Preferences().String(prefLastDir) != filepath.Dir(csv) {
		t.Error("last folder not remembered")
	}

	// Next time the chooser starts in that folder.
	answer(t, u, f, u.browseCSV)
	if f.start != filepath.Dir(csv) {
		t.Errorf("start folder = %q", f.start)
	}
}

func TestBrowseDirNative(t *testing.T) {
	u, _ := newTestUI(t)
	u.setCSV(writeCSV(t, "filename,dc.title\na.pdf,A\n"))
	out := t.TempDir()
	f := &fakePicker{path: out}
	answer(t, u, f, func() { u.browseDir(u.outputDir, "Destino") })

	if !f.folder || f.title != "Destino" {
		t.Errorf("called as folder=%v title=%q", f.folder, f.title)
	}
	if u.outputDir.Text != out {
		t.Errorf("output folder = %q", u.outputDir.Text)
	}
}

func TestBrowseCancelKeepsValues(t *testing.T) {
	u, w := newTestUI(t)
	csv := writeCSV(t, "filename,dc.title\na.pdf,A\n")
	u.setCSV(csv)
	for _, f := range []*fakePicker{{err: zenity.ErrCanceled}, {path: ""}} {
		answer(t, u, f, u.browseCSV)
		answer(t, u, f, func() { u.browseDir(u.inputDir, "x") })
	}
	if u.csvPath.Text != csv || u.inputDir.Text != filepath.Dir(csv) {
		t.Error("cancel changed the form")
	}
	if w.Canvas().Overlays().Top() != nil {
		t.Error("cancel must not open the fallback dialog")
	}
}

func TestBrowseFallsBackToFyne(t *testing.T) {
	u, w := newTestUI(t)
	f := &fakePicker{err: errors.New("no native dialog")}
	answer(t, u, f, u.browseCSV)
	if w.Canvas().Overlays().Top() == nil {
		t.Fatal("no fallback dialog for the CSV")
	}
	w.Canvas().Overlays().Remove(w.Canvas().Overlays().Top())

	answer(t, u, f, func() { u.browseDir(u.outputDir, "x") })
	if w.Canvas().Overlays().Top() == nil {
		t.Fatal("no fallback dialog for the folder")
	}
}

func TestOnlyOneChooserAtATime(t *testing.T) {
	u, _ := newTestUI(t)
	release := make(chan struct{})
	calls := 0
	u.pick = func(string, string, bool) (string, error) {
		calls++
		<-release
		return "", zenity.ErrCanceled
	}
	u.pickDone = make(chan struct{})
	u.browseCSV()
	u.browseCSV() // ignored: a chooser is already open
	u.browseDir(u.inputDir, "x")
	close(release)
	<-u.pickDone
	if calls != 1 {
		t.Errorf("picker opened %d times", calls)
	}
	if u.choosing {
		t.Error("choosing flag not cleared")
	}
}

func TestStartDir(t *testing.T) {
	u, _ := newTestUI(t)
	dir := t.TempDir()
	last := t.TempDir()
	if got := u.startDir(""); got != "" {
		t.Errorf("no history: %q", got)
	}
	u.app.Preferences().SetString(prefLastDir, last)
	if got := u.startDir("/no/such/dir"); got != last {
		t.Errorf("fallback to last folder: %q", got)
	}
	if got := u.startDir(dir); got != dir {
		t.Errorf("current folder: %q", got)
	}
}

// Regression: loading a CSV with an extra short-valued column used to panic
// inside Fyne's text truncation (cells laid out before they had a width).
func TestPreviewManyShapesDoesNotPanic(t *testing.T) {
	u, _ := newTestUI(t)
	shapes := []string{
		"filename,dc.title,dc.contributor,dc.date.issued,dc.description,dc.format.extent,notas\n" +
			"a.pdf,Alabama,robert r. riley,12/14/1819,yellowhammer state,4447100,revisar\n",
		"filename\na.pdf\n",
		"filename,c1,c2,c3,c4,c5,c6,c7,c8,c9,c10,c11,c12\na.pdf,1,,x,yy,,z,,,,,,ñ\n",
		"filename,dc.title\na.pdf," + strings.Repeat("texto muy largo ", 40) + "\n",
		"filename,dc.title\na.pdf,x,extra,más extra\n",
	}
	for _, csv := range shapes {
		u.setCSV(writeCSV(t, csv)) // each one replaces the previous preview
	}
	u.setCSV(workspace(t, "AAA_batch-metadata.csv"))
	if len(u.tableData) != 57 {
		t.Errorf("rows = %d", len(u.tableData))
	}
}

// Regression with the exact data that crashed: the sample CSV plus a
// "notas" column, in the light theme.
func TestPreviewExtraColumnLightTheme(t *testing.T) {
	a := test.NewTempApp(t)
	a.Settings().SetTheme(theme.LightTheme())
	w := test.NewTempWindow(t, nil)
	u := newUI(a, w)
	u.noDebounce = true
	w.SetContent(u.build())
	w.Resize(fyne.NewSize(900, 720))

	csv := workspace(t, "AAA_batch-metadata.csv")
	addColumn(t, csv, "notas", "revisar")
	u.setCSV(csv)
	if len(u.tableData) != 57 || len(u.tableData[0]) != 8 {
		t.Errorf("preview = %d×%d", len(u.tableData), len(u.tableData[0]))
	}
}

// Regression: a cell holding a line break (Excel allows them inside quotes)
// crashed Fyne's text truncation in the preview table.
func TestPreviewCellWithLineBreaks(t *testing.T) {
	for name, cell := range map[string]string{"CR": "uno\rdos", "LF": "uno\ndos", "CRLF": "uno\r\ndos", "only CR": "\r"} {
		t.Run(name, func(t *testing.T) {
			u, _ := newTestUI(t)
			u.setCSV(writeCSV(t, "filename,dc.title,notas\na.pdf,T,\""+cell+"\"\n"))
			if len(u.tableData) != 2 {
				t.Fatalf("rows = %d", len(u.tableData))
			}
		})
	}
}

// Line breaks in header names reach the status label ("columns ignored").
func TestStatusWithLineBreakInHeader(t *testing.T) {
	u, _ := newTestUI(t)
	u.setCSV(writeCSV(t, "filename,dc.title,\"mal\rnombre\"\na.pdf,T,x\n"))
	if strings.Contains(u.status.Text, "\r") || !strings.Contains(u.status.Text, "ignorarán") {
		t.Errorf("status = %q", u.status.Text)
	}
}

func TestOneLine(t *testing.T) {
	for in, want := range map[string]string{"a": "a", "a\nb": "a ↵ b", "a\r\nb": "a ↵ b", "a\rb": "a ↵ b", "": ""} {
		if got := oneLine(in); got != want {
			t.Errorf("oneLine(%q) = %q", in, got)
		}
	}
	if got := noCR("a\r\nb\rc\nd"); got != "a\nb\nc\nd" {
		t.Errorf("noCR = %q", got)
	}
}

func optionsOpen(u *ui) bool { return u.options.Items[0].Open }

func TestOptionsClosedByDefault(t *testing.T) {
	u, _ := newTestUI(t)
	if optionsOpen(u) {
		t.Error("options must start closed")
	}
	if u.summary.Visible() {
		t.Error("summary must be hidden without a CSV")
	}
	u.setCSV(writeCSV(t, "filename,dc.title\na.pdf,A\n"))
	if optionsOpen(u) {
		t.Error("a valid CSV must not open the options")
	}
	if !u.summary.Visible() {
		t.Error("summary not shown")
	}
}

func TestOptionsOpenOnOptionErrors(t *testing.T) {
	cases := map[string]func(u *ui, csv string){
		"bad name":      func(u *ui, _ string) { u.outputName.SetText("../x") },
		"missing input": func(u *ui, _ string) { u.inputDir.SetText("/no/such/folder") },
		"non-SAF output": func(u *ui, csv string) {
			out := filepath.Join(filepath.Dir(csv), "Tesis")
			os.Mkdir(out, 0o755)
			os.WriteFile(filepath.Join(out, "x.docx"), nil, 0o644)
			u.outputName.SetText("Tesis")
		},
		"output is a file": func(u *ui, csv string) {
			os.WriteFile(filepath.Join(filepath.Dir(csv), "archivo"), nil, 0o644)
			u.outputName.SetText("archivo")
		},
		"output contains the CSV": func(u *ui, csv string) {
			u.outputDir.SetText(filepath.Dir(filepath.Dir(csv)))
			u.outputName.SetText(filepath.Base(filepath.Dir(csv)))
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			u, _ := newTestUI(t)
			csv := writeCSV(t, "filename,dc.title\na.pdf,A\n")
			u.setCSV(csv)
			setup(u, csv)
			u.validate()
			if !optionsOpen(u) {
				t.Errorf("options closed; status = %q", u.status.Text)
			}
			if !u.run.Disabled() {
				t.Error("run must be disabled")
			}
		})
	}
}

func TestCSVErrorKeepsOptionsClosed(t *testing.T) {
	u, _ := newTestUI(t)
	u.setCSV(workspace(t, "AAA_batch-metadata_8859.csv"))
	if optionsOpen(u) {
		t.Error("a CSV problem must not open the options")
	}
}

func TestSummaryText(t *testing.T) {
	csv := filepath.Join("/datos", "Tesis", "m.csv")
	cases := []struct {
		name string
		cfg  saf.Config
		want string
	}{
		{"defaults", saf.Config{CSVFile: csv},
			"Archivos: misma carpeta del CSV\nSe creará: " + filepath.Join("/datos", "Tesis", "SimpleArchiveFormat")},
		{"zip", saf.Config{CSVFile: csv, Zip: true},
			"Archivos: misma carpeta del CSV\nSe creará: " + filepath.Join("/datos", "Tesis", "SimpleArchiveFormat") + " y SimpleArchiveFormat.zip"},
		{"same folder written differently", saf.Config{CSVFile: csv, InputDir: filepath.Join("/datos", "Tesis") + string(filepath.Separator)},
			"Archivos: misma carpeta del CSV\nSe creará: " + filepath.Join("/datos", "Tesis", "SimpleArchiveFormat")},
		{"custom", saf.Config{CSVFile: csv, InputDir: "/pdfs", OutputDir: "/salida", OutputName: "Lote1", Zip: true},
			"Archivos: /pdfs\nSe creará: " + filepath.Join("/salida", "Lote1") + " y Lote1.zip"},
		{"invalid name shows no path", saf.Config{CSVFile: csv, OutputName: "../Paquete", Zip: true},
			"Archivos: misma carpeta del CSV"},
	}
	for _, c := range cases {
		if got := summaryText(c.cfg); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

func TestSummaryFollowsTheForm(t *testing.T) {
	u, _ := newTestUI(t)
	csv := writeCSV(t, "filename,dc.title\na.pdf,A\n")
	u.setCSV(csv)
	if !strings.Contains(u.summary.Text, "SimpleArchiveFormat.zip") {
		t.Errorf("summary = %q", u.summary.Text)
	}
	u.zip.SetChecked(false)
	u.outputName.SetText("Lote1")
	u.validate()
	if strings.Contains(u.summary.Text, ".zip") || !strings.Contains(u.summary.Text, filepath.Join(filepath.Dir(csv), "Lote1")) {
		t.Errorf("summary not updated: %q", u.summary.Text)
	}
	u.csvPath.SetText("")
	u.validate()
	if u.summary.Visible() {
		t.Error("summary must hide when the CSV is cleared")
	}
}

func TestForegroundRevalidates(t *testing.T) {
	u, _ := newTestUI(t)
	csv := writeCSV(t, "filename,dc.title\na.pdf,A\nb.pdf,B\n") // b.pdf missing
	u.setCSV(csv)
	if u.statusKind != widget.WarningImportance {
		t.Fatalf("status = %q", u.status.Text)
	}
	// The user copies the missing file and comes back to the window.
	os.WriteFile(filepath.Join(filepath.Dir(csv), "b.pdf"), []byte("B"), 0o644)
	u.onForeground()
	if u.statusKind != widget.SuccessImportance {
		t.Errorf("not revalidated: %q", u.status.Text)
	}
	// The preview follows a CSV edited outside the app.
	time.Sleep(10 * time.Millisecond) // a new mod time
	os.WriteFile(csv, []byte("filename,dc.title\na.pdf,A\nb.pdf,B\na.pdf,C\n"), 0o644)
	u.onForeground()
	if len(u.tableData) != 4 {
		t.Errorf("preview rows = %d, want 4", len(u.tableData))
	}
}

func TestForegroundIgnoredWhenIdleOrBusy(t *testing.T) {
	u, _ := newTestUI(t)
	u.onForeground() // no CSV: nothing happens
	if !strings.Contains(u.status.Text, "Seleccione") {
		t.Errorf("status = %q", u.status.Text)
	}
	u.setCSV(writeCSV(t, "filename,dc.title\na.pdf,A\n"))
	u.setBuilding(true)
	u.status.SetText("generando")
	u.onForeground()
	if u.status.Text != "generando" {
		t.Error("revalidated during a build")
	}
	u.setBuilding(false)
}

func TestForegroundHookRegistered(t *testing.T) {
	u, _ := newTestUI(t)
	csv := writeCSV(t, "filename,dc.title\na.pdf,A\nb.pdf,B\n")
	u.setCSV(csv)
	os.WriteFile(filepath.Join(filepath.Dir(csv), "b.pdf"), []byte("B"), 0o644)
	// Run the hook the app registered, as the driver does on focus.
	hook := u.app.Lifecycle().(interface{ OnEnteredForeground() func() }).OnEnteredForeground()
	if hook == nil {
		t.Fatal("no foreground hook registered")
	}
	hook()
	if u.statusKind != widget.SuccessImportance {
		t.Errorf("hook not registered: %q", u.status.Text)
	}
}

func TestCleanBuildKeepsLogClosed(t *testing.T) {
	u, _ := newTestUI(t)
	u.setCSV(writeCSV(t, "filename,dc.title\na.pdf,A\n"))
	u.buildDone = make(chan struct{})
	u.runBuild()
	waitBuild(t, u)
	if u.details.Items[0].Open {
		t.Error("a build without warnings must leave the log closed")
	}
	if len(u.logLines) == 0 {
		t.Error("the log must still be filled")
	}
}

func TestCellMarks(t *testing.T) {
	u, _ := newTestUI(t)
	// Row 1 fine; row 2 misses b.pdf and has a bad date; row 3 is blank.
	u.setCSV(writeCSV(t, "filename,dc.title,dc.date.issued,notas\na.pdf,A,2024-01-01,x\nb.pdf,B,3/12/24,y\n,,,\n"))
	if !strings.Contains(u.status.Text, "Las celdas marcadas") {
		t.Errorf("status = %q", u.status.Text)
	}
	draw := func(row, col int) (*canvas.Rectangle, *widget.Label) {
		cell := container.NewStack(canvas.NewRectangle(color.Transparent), widget.NewLabel(""))
		u.updateCell(widget.TableCellID{Row: row, Col: col}, cell)
		return cell.Objects[0].(*canvas.Rectangle), cell.Objects[1].(*widget.Label)
	}
	amber := withAlpha(u.themeColor(theme.ColorNameWarning), 0x50)
	if bg, _ := draw(2, 1); bg.FillColor != amber {
		t.Error("missing file cell not amber")
	}
	if bg, _ := draw(2, 3); bg.FillColor != amber {
		t.Error("bad date cell not amber")
	}
	if bg, _ := draw(1, 1); bg.FillColor != color.Transparent {
		t.Error("clean cell marked")
	}
	if _, l := draw(2, 0); !strings.HasPrefix(l.Text, "⚠ 2") {
		t.Errorf("row number = %q", l.Text)
	}
	if _, l := draw(0, 4); l.Importance != widget.LowImportance || strings.HasPrefix(l.Text, "⚠") {
		t.Errorf("ignored header = %q (%v)", l.Text, l.Importance)
	}
	if _, l := draw(1, 4); l.Importance != widget.LowImportance {
		t.Error("ignored column cells must be grey")
	}
	if _, l := draw(3, 2); l.Importance != widget.LowImportance {
		t.Error("blank row must be grey")
	}

	if !strings.Contains(u.cellInfo.Text, "Haga clic") {
		t.Errorf("hint = %q", u.cellInfo.Text)
	}
	u.showCell(widget.TableCellID{Row: 2, Col: 1})
	if !strings.Contains(u.cellInfo.Text, "Fila 2 · filename: b.pdf") || !strings.Contains(u.cellInfo.Text, "No se encontró b.pdf") {
		t.Errorf("cell info = %q", u.cellInfo.Text)
	}
	u.showCell(widget.TableCellID{Row: 2, Col: 0})
	if !strings.Contains(u.cellInfo.Text, "b.pdf") || !strings.Contains(u.cellInfo.Text, "3/12/24") {
		t.Errorf("row summary = %q", u.cellInfo.Text)
	}
	u.showCell(widget.TableCellID{Row: 1, Col: 2})
	if u.cellInfo.Text != "Fila 1 · dc.title: A" {
		t.Errorf("clean cell info = %q", u.cellInfo.Text)
	}

	// Copying the file in clears its mark.
	os.WriteFile(filepath.Join(filepath.Dir(u.csvPath.Text), "b.pdf"), []byte("B"), 0o644)
	u.validate()
	if bg, _ := draw(2, 1); bg.FillColor != color.Transparent {
		t.Error("mark kept after the file appeared")
	}
}

func TestNoFileFoundBlocksAndMarks(t *testing.T) {
	u, _ := newTestUI(t)
	csv := writeCSV(t, "filename,dc.title\nCM1.OPT.PDF,A\nCM2.OPT.PDF,B\n") // the folder only has a.pdf
	u.setCSV(csv)
	if !u.run.Disabled() || u.statusKind != widget.DangerImportance || !strings.Contains(u.status.Text, "ninguno de los 2 archivos") {
		t.Fatalf("status = %q", u.status.Text)
	}
	if !u.previewCard.Visible() || len(u.tableData) != 3 {
		t.Error("a readable CSV must stay in the preview to show what to fix")
	}
	if !u.options.Items[0].Open {
		t.Error("options must open: the files folder is the likely fix")
	}
	cell := container.NewStack(canvas.NewRectangle(color.Transparent), widget.NewLabel(""))
	u.updateCell(widget.TableCellID{Row: 1, Col: 1}, cell)
	if cell.Objects[0].(*canvas.Rectangle).FillColor != withAlpha(u.themeColor(theme.ColorNameError), 0x50) {
		t.Error("missing file must be red when none is found")
	}
	u.updateCell(widget.TableCellID{Row: 1, Col: 0}, cell)
	if l := cell.Objects[1].(*widget.Label); !strings.HasPrefix(l.Text, "✗ 1") {
		t.Errorf("row number = %q", l.Text)
	}

	// Pointing to the right folder fixes it.
	other := t.TempDir()
	os.WriteFile(filepath.Join(other, "CM1.OPT.PDF"), []byte("x"), 0o644)
	u.inputDir.SetText(other)
	u.validate()
	if u.run.Disabled() || u.statusKind != widget.WarningImportance {
		t.Errorf("one file found: status = %q", u.status.Text)
	}
}
