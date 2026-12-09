package saf

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// maxFilegroupBytes caps what one .tgz may extract, so a crafted archive
// cannot fill the disk. A variable so tests can lower it.
var maxFilegroupBytes int64 = 8 << 30

// copyFilegroup extracts the files found one folder deep in a .tgz archive
// ("folder/file", skipping .htaccess) into the item, in reverse natural
// order, and adds a contents line for each.
func (it *itemFiles) copyFilegroup(archiveName, params string) error {
	archiveName = strings.TrimSpace(archiveName)
	src, err := resolveInside(it.inputDir, archiveName)
	switch {
	case errors.Is(err, errNotFound):
		it.warnings = append(it.warnings, "archivo filegroup no encontrado: "+filepath.Join(it.inputDir, archiveName))
		return nil
	case err != nil:
		it.warnings = append(it.warnings, "no se usó el filegroup "+strings.Map(visible, archiveName)+": "+err.Error())
		return nil
	}
	params = it.safeParams(params, archiveName)
	f, err := os.Open(src)
	if err != nil {
		return err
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
	budget := maxFilegroupBytes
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
		if !safeEntryName(base) {
			// "folder/..\..\x.exe" would leave the item folder on Windows.
			it.warnings = append(it.warnings, fmt.Sprintf("%s: se omitió %q (nombre no válido)", archiveName, strings.Map(visible, hdr.Name)))
			continue
		}
		if !it.add(base, archiveName+":"+clean) {
			continue
		}
		out, err := os.Create(filepath.Join(it.dir, base))
		if err != nil {
			return err
		}
		n, cpErr := io.Copy(out, io.LimitReader(tr, budget+1))
		if cerr := out.Close(); cpErr == nil {
			cpErr = cerr
		}
		if budget -= n; budget < 0 {
			return fmt.Errorf("%s descomprime más de %d MB; revise el archivo", archiveName, maxFilegroupBytes>>20)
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
