// Command safbuilder builds a DSpace Simple Archive Format package from a
// metadata CSV, from the command line.
//
//	safbuilder -c metadata.csv [-d files] [-D destination] [-o name] [-z]
//	safbuilder -c manifest.csv -m
package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/hernanhlagos/SAFBuilder/go/internal/saf"
)

var version = "dev" // set with -ldflags "-X main.version=..."

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("safbuilder", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var cfg saf.Config
	var manifest, help, showVersion bool
	str := func(p *string, short, long, def, usage string) {
		fs.StringVar(p, short, def, usage)
		fs.StringVar(p, long, def, usage)
	}
	boolean := func(p *bool, short, long, usage string) {
		fs.BoolVar(p, short, false, usage)
		fs.BoolVar(p, long, false, usage)
	}
	str(&cfg.CSVFile, "c", "csv", "", "Ruta al archivo CSV de metadatos.")
	str(&cfg.InputDir, "d", "directory", "", "Directorio de los archivos (PDF, etc.). Por defecto: carpeta del CSV.")
	str(&cfg.OutputDir, "D", "destination", "", "Directorio donde se guardan el SAF y el ZIP. Por defecto: carpeta del CSV.")
	str(&cfg.OutputName, "o", "output-name", saf.DefaultOutputName, "Nombre del directorio de salida.")
	boolean(&cfg.Zip, "z", "zip", "Comprime el paquete SAF en un ZIP.")
	boolean(&manifest, "m", "manifest", "Genera un CSV de manifiesto con los archivos de la carpeta del CSV.")
	boolean(&help, "h", "help", "Muestra esta ayuda.")
	boolean(&showVersion, "v", "version", "Muestra la versión.")
	fs.Usage = func() { printUsage(stderr) }

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 1
	}
	if showVersion {
		fmt.Fprintln(stdout, "safbuilder", version)
		return 0
	}
	if help || cfg.CSVFile == "" {
		printUsage(stdout)
		return 0
	}

	if manifest {
		n, err := saf.GenerateManifest(cfg.CSVFile)
		if err != nil {
			fmt.Fprintln(stderr, "Error generando manifiesto:", err)
			return 1
		}
		fmt.Fprintf(stdout, "Manifiesto creado en %s (%d archivos)\n", cfg.CSVFile, n)
		return 0
	}

	if _, err := cfg.Normalize(); err != nil {
		fmt.Fprintln(stderr, "Error en la configuración:", err)
		return 1
	}
	res := saf.Build(cfg, &console{out: stdout, err: stderr})
	if !res.Success {
		fmt.Fprintln(stderr, "El proceso terminó con errores.")
		return 2
	}
	if len(res.Warnings) > 0 {
		fmt.Fprintf(stdout, "\nAdvertencias (%d):\n", len(res.Warnings))
		for _, w := range res.Warnings {
			fmt.Fprintln(stdout, "  ⚠ "+w)
		}
	}
	fmt.Fprintf(stdout, "\nCompletado: %d ítems procesados en %d ms\n", res.ItemsProcessed, res.Duration().Milliseconds())
	fmt.Fprintln(stdout, "  SAF:", res.OutputDir)
	if res.ZipFile != "" {
		fmt.Fprintln(stdout, "  ZIP:", res.ZipFile)
	}
	return 0
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `Uso: safbuilder -c <metadata.csv> [opciones]

Opciones:
  -c, --csv <ruta>           Archivo CSV de metadatos (obligatorio).
  -d, --directory <ruta>     Directorio de los archivos. Por defecto: carpeta del CSV.
  -D, --destination <ruta>   Directorio de salida del SAF y el ZIP. Por defecto: carpeta del CSV.
  -o, --output-name <nombre> Nombre del directorio de salida (por defecto: SimpleArchiveFormat).
  -z, --zip                  Comprime el paquete SAF en un ZIP.
  -m, --manifest             Genera un CSV de manifiesto con los archivos de la carpeta del CSV.
  -v, --version              Muestra la versión.
  -h, --help                 Muestra esta ayuda.

Ejemplos:
  safbuilder -c /datos/metadata.csv -z
  safbuilder -c /datos/metadata.csv -d /datos/pdfs -D /salida -o MiPaquete -z
  safbuilder -c /datos/manifest.csv -m
`)
}

// console prints build progress to the terminal.
type console struct {
	out, err io.Writer
	last     int
}

func (c *console) OnProgress(msg string, pct int) {
	// Per-item messages are frequent: print them only every 10 %.
	if pct >= 20 && pct < 90 && pct-c.last < 10 {
		return
	}
	c.last = pct
	fmt.Fprintf(c.out, "[%3d%%] %s\n", pct, msg)
}
func (c *console) OnWarning(msg string)  { fmt.Fprintln(c.err, "  [!] "+msg) }
func (c *console) OnError(msg string)    { fmt.Fprintln(c.err, "  [X] "+msg) }
func (c *console) OnComplete(saf.Result) {}
