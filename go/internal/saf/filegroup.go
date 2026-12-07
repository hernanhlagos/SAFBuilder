package saf

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// copyFilegroup extracts the files found one folder deep in a .tgz archive
// ("folder/file", skipping .htaccess) into the item, in reverse natural
// order, and adds a contents line for each.
func (it *itemFiles) copyFilegroup(archiveName, params string) error {
	archiveName = strings.TrimSpace(archiveName)
	src := filepath.Join(it.inputDir, archiveName)
	f, err := os.Open(src)
	if err != nil {
		it.warnings = append(it.warnings, "archivo filegroup no encontrado: "+src)
		return nil
	}
	defer f.Close()
	it.usage[archiveName]++
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("%s no es un .tgz válido: %w", src, err)
	}
	defer gz.Close()

	// Extract first, then sort the names for the contents file.
	var names []string
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("error leyendo %s: %w", src, err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		clean := strings.TrimPrefix(path.Clean(strings.TrimPrefix(hdr.Name, "./")), "/")
		parts := strings.Split(clean, "/")
		if len(parts) != 2 || parts[1] == ".htaccess" {
			continue
		}
		base := parts[1]
		if !it.add(base, archiveName+":"+clean) {
			continue
		}
		out, err := os.Create(filepath.Join(it.dir, base))
		if err != nil {
			return err
		}
		_, cpErr := io.Copy(out, tr)
		if cerr := out.Close(); cpErr == nil {
			cpErr = cerr
		}
		if cpErr != nil {
			return fmt.Errorf("error extrayendo %s de %s: %w", base, archiveName, cpErr)
		}
		names = append(names, base)
	}

	sort.SliceStable(names, func(i, j int) bool { return alphanumLess(names[j], names[i]) })
	for _, base := range names {
		if err := it.writeContents(base, "", params); err != nil {
			return err
		}
	}
	return nil
}
