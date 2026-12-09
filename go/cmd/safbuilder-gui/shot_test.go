package main

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// TestScreenshots renders the window in each state the user manual shows
// and writes the PNGs to $SHOTS (normally docs/img):
//
//	SHOTS=$PWD/docs/img go test ./cmd/safbuilder-gui -run Screenshots -count=1
//
// The demo files live in /tmp/Repositorio so the paths in the pictures are
// short and contain no personal folder names.
func TestScreenshots(t *testing.T) {
	outDir := os.Getenv("SHOTS")
	if outDir == "" {
		t.Skip("set SHOTS to the output folder")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}

	root := "/tmp/Repositorio"
	os.RemoveAll(root)
	t.Cleanup(func() { os.RemoveAll(root) })
	tesis := demoFolder(t, filepath.Join(root, "Tesis2024"), "AAA_batch-metadata.csv", "metadatos.csv", nil)
	isoDates(t, tesis) // a clean batch; Revistas keeps the sample's M/D/YYYY dates and #N/A
	escaneos := filepath.Join(root, "Escaneos")
	os.MkdirAll(escaneos, 0o755)
	os.WriteFile(filepath.Join(escaneos, "CM46176_OPT.PDF"), []byte("x"), 0o644)
	sinArchivos := filepath.Join(escaneos, "documentos.csv")
	os.WriteFile(sinArchivos, []byte("filename,dc.title\nCM46176.OPT.PDF,Acta 1952\nCM46592.OPT.PDF,Acta 1953\nCM48212.OPT.PDF,Acta 1954\n"), 0o644)
	revistas := demoFolder(t, filepath.Join(root, "Revistas"), "AAA_batch-metadata.csv", "metadatos.csv",
		[]string{"Texas.pdf", "Utah.pdf", "Ohio.pdf"})
	addColumn(t, revistas, "notas", "revisar")
	latin := demoFolder(t, filepath.Join(root, "Antiguo"), "AAA_batch-metadata_8859.csv", "metadatos.csv", nil)

	shot := func(name string, setup func(u *ui, w fyne.Window)) {
		t.Helper()
		a := test.NewTempApp(t)
		a.Settings().SetTheme(theme.LightTheme())
		w := test.NewTempWindow(t, nil)
		u := newUI(a, w)
		u.noDebounce = true
		w.SetContent(u.build())
		w.Resize(fyne.NewSize(900, 720))
		setup(u, w)
		// The real driver re-lays out when a minimum size changes (e.g. the
		// options open); the test canvas needs a nudge.
		w.Resize(fyne.NewSize(901, 720))
		w.Resize(fyne.NewSize(900, 720))
		f, err := os.Create(filepath.Join(outDir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		png.Encode(f, w.Canvas().Capture())
		f.Close()
	}
	build := func(u *ui) {
		u.buildDone = make(chan struct{})
		u.runBuild()
		select {
		case <-u.buildDone:
		case <-time.After(30 * time.Second):
			t.Fatal("build did not finish")
		}
	}

	shot("01-inicio", func(u *ui, w fyne.Window) {})

	shot("02-csv-valido", func(u *ui, w fyne.Window) { u.setCSV(tesis) })

	shot("03-advertencias", func(u *ui, w fyne.Window) { u.setCSV(revistas) })

	shot("11-celda-marcada", func(u *ui, w fyne.Window) {
		u.setCSV(revistas)
		u.table.Select(widget.TableCellID{Row: 39, Col: 1})   // Ohio.pdf, missing
		u.table.ScrollTo(widget.TableCellID{Row: 45, Col: 0}) // Ohio mid-view, not at the edge
	})

	shot("12-error-sin-archivos", func(u *ui, w fyne.Window) {
		u.setCSV(sinArchivos)
		u.table.Select(widget.TableCellID{Row: 1, Col: 1}) // suggests CM46176_OPT.PDF
	})

	shot("04-error-utf8", func(u *ui, w fyne.Window) { u.setCSV(latin) })

	shot("05-nombre-invalido", func(u *ui, w fyne.Window) {
		u.setCSV(tesis)
		u.outputName.SetText("../Paquete")
		u.validate()
	})

	shot("06-generando", func(u *ui, w fyne.Window) {
		u.setCSV(tesis)
		u.setBuilding(true)
		u.progress.SetValue(52)
		for _, l := range []string{
			" - Iniciando procesamiento de metadatos.csv",
			" - Detectando charset del CSV…",
			" - Escaneando archivos en el directorio de entrada…",
			" - Preparando directorio de salida: SimpleArchiveFormat",
			" - Procesando filas del CSV…",
			" - Procesando ítem 25 de 56",
			" - Procesando ítem 26 de 56",
		} {
			u.appendLog(l)
		}
	})

	shot("07-completado", func(u *ui, w fyne.Window) {
		u.setCSV(tesis)
		build(u)
	})

	shot("08-confirmar-reemplazo", func(u *ui, w fyne.Window) {
		u.setCSV(tesis)
		u.runBuild() // the package from 07 exists: asks first
	})

	shot("10-opciones", func(u *ui, w fyne.Window) {
		out := filepath.Join(root, "Paquetes")
		os.MkdirAll(out, 0o755)
		u.setCSV(tesis)
		u.openOptions()
		u.outputDir.SetText(out)
		u.outputName.SetText("Tesis2024")
		u.validate()
	})

	shot("09-log-advertencias", func(u *ui, w fyne.Window) {
		u.setCSV(revistas)
		build(u)
		w.Canvas().Overlays().Remove(w.Canvas().Overlays().Top())
		for i, l := range u.logLines { // show the first warning
			if strings.Contains(l, "[!]") {
				u.logList.ScrollTo(i)
				break
			}
		}
	})
}

// demoFolder copies a sample CSV (renamed) and its PDFs, minus skip, into dir.
func demoFolder(t *testing.T, dir, sampleCSV, csvName string, skip []string) string {
	t.Helper()
	os.MkdirAll(dir, 0o755)
	entries, err := os.ReadDir(sampleDir)
	if err != nil {
		t.Fatal(err)
	}
	skipped := map[string]bool{}
	for _, s := range skip {
		skipped[s] = true
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".pdf") || skipped[e.Name()] {
			continue
		}
		b, _ := os.ReadFile(filepath.Join(sampleDir, e.Name()))
		os.WriteFile(filepath.Join(dir, e.Name()), b, 0o644)
	}
	b, err := os.ReadFile(filepath.Join(sampleDir, sampleCSV))
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, csvName)
	os.WriteFile(p, b, 0o644)
	return p
}

// isoDates rewrites the sample's M/D/YYYY (or M/D/YY) dates as YYYY-MM-DD
// and empties its "None" and "#N/A" cells.
func isoDates(t *testing.T, csv string) {
	t.Helper()
	b, _ := os.ReadFile(csv)
	b = regexp.MustCompile(`,(None|#N/A)(\r?\n|,)`).ReplaceAll(b, []byte(",$2"))
	re := regexp.MustCompile(`,(\d{1,2})/(\d{1,2})/(\d{2,4}),`)
	out := re.ReplaceAllStringFunc(string(b), func(m string) string {
		p := re.FindStringSubmatch(m)
		y := p[3]
		if len(y) == 2 {
			y = "19" + y
		}
		return fmt.Sprintf(",%s-%02s-%02s,", y, p[1], p[2])
	})
	os.WriteFile(csv, []byte(out), 0o644)
}

// addColumn appends a column with the same value in every row.
func addColumn(t *testing.T, csv, header, value string) {
	t.Helper()
	b, _ := os.ReadFile(csv)
	text := strings.ReplaceAll(string(b), "\r\n", "\n") // the samples use CRLF
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	lines[0] += "," + header
	for i := 1; i < len(lines); i++ {
		lines[i] += "," + value
	}
	os.WriteFile(csv, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}
