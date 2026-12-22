package feed

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/michaelquigley/df/dd"
)

const buildRecordName = "build.json"

var fullCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

// buildRecord is the build.json a project's CI packs beside its binary.
type buildRecord struct {
	Version string `dd:",+required"`
	Commit  string `dd:",+required"`
	Ref     string `dd:",+required"`
	Target  string `dd:",+required"`
}

// verify checks the record against the ref GitHub says the build came from.
func (b *buildRecord) verify(ref string) error {
	if b.Target != feedTarget {
		return fmt.Errorf("the build is for '%s', not '%s'", b.Target, feedTarget)
	}
	if !strings.HasPrefix(b.Version, "v") || strings.Contains(b.Version, "[developer build]") {
		return fmt.Errorf("the version '%s' is not a stamp", b.Version)
	}
	if !fullCommit.MatchString(b.Commit) {
		return fmt.Errorf("'%s' is not a full commit", b.Commit)
	}
	if b.Ref != ref {
		return fmt.Errorf("the build is of '%s', not '%s'", b.Ref, ref)
	}
	if tag, ok := strings.CutPrefix(b.Ref, "refs/tags/"); ok && b.Version != tag {
		return fmt.Errorf("the version '%s' is not the tag '%s'", b.Version, tag)
	}
	return nil
}

// extractFromZip is extractFromTarball for the ZIP that GitHub wraps around an Actions artifact.
func extractFromZip(zipPath, tarballName, binary, dst string) (*buildRecord, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	var tarball *zip.File
	for _, f := range zr.File {
		if f.Name != tarballName {
			continue
		}
		if tarball != nil {
			return nil, fmt.Errorf("the artifact has two entries named '%s'", tarballName)
		}
		if !f.Mode().IsRegular() {
			return nil, fmt.Errorf("the artifact's '%s' is not a regular file", tarballName)
		}
		tarball = f
	}
	if tarball == nil {
		return nil, fmt.Errorf("the artifact has no '%s'", tarballName)
	}
	r, err := tarball.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return extractFromTarball(r, binary, dst)
}

// extractFromTarball writes the named binary to dst and returns the build record beside it. Every
// other entry is ignored, and no name from the archive is used as a path.
func extractFromTarball(r io.Reader, binary, dst string) (*buildRecord, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("reading the archive: %w", err)
	}
	defer gz.Close()

	record := &buildRecord{}
	seen := make(map[string]bool)
	tr := tar.NewReader(gz)
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("reading the archive: %w", err)
		}
		if header.Name != binary && header.Name != buildRecordName {
			continue
		}
		if seen[header.Name] {
			return nil, fmt.Errorf("the archive has two entries named '%s'", header.Name)
		}
		seen[header.Name] = true
		if header.Typeflag != tar.TypeReg {
			return nil, fmt.Errorf("the archive's '%s' is not a regular file", header.Name)
		}
		if header.Name == binary {
			err = writeStaged(dst, tr)
		} else {
			err = dd.BindJSONReader(record, tr)
		}
		if err != nil {
			return nil, fmt.Errorf("reading '%s' from the archive: %w", header.Name, err)
		}
	}
	for _, name := range []string{binary, buildRecordName} {
		if !seen[name] {
			return nil, fmt.Errorf("the archive has no '%s'", name)
		}
	}
	return record, nil
}

func writeStaged(dst string, r io.Reader) error {
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
