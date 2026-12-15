package main

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

type stats struct {
	Files      int   `json:"files"`
	Dirs       int   `json:"dirs"`
	Symlinks   int   `json:"symlinks"`
	Hardlinks  int   `json:"hardlinks"`
	Whiteouts  int   `json:"whiteouts"`
	OpaqueDirs int   `json:"opaque_dirs"`
	Bytes      int64 `json:"bytes"`
	Compressed int64 `json:"compressed"`
}

type inodeKey struct {
	dev uint64
	ino uint64
}

type exporter struct {
	tw           *tar.Writer
	seenInodes   map[inodeKey]string
	excludeDirs  []string
	excludeExact map[string]bool
	excludeParts []string
	st           stats
}

func main() {
	upper := flag.String("upper", "", "RootPV upper directory")
	output := flag.String("output", "", "output layer tar.gz")
	flag.Parse()
	if *upper == "" || *output == "" {
		fmt.Fprintln(os.Stderr, "usage: rpimage-export --upper DIR --output layer.tar.gz")
		os.Exit(2)
	}
	if err := run(*upper, *output); err != nil {
		fmt.Fprintf(os.Stderr, "export failed: %v\n", err)
		os.Exit(1)
	}
}

func run(upper, output string) error {
	fi, err := os.Stat(upper)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s is not a directory", upper)
	}
	out, err := os.Create(output)
	if err != nil {
		return err
	}
	defer out.Close()
	gz, err := gzip.NewWriterLevel(out, gzip.BestSpeed)
	if err != nil {
		return err
	}
	e := &exporter{
		tw:          tar.NewWriter(gz),
		seenInodes:  map[inodeKey]string{},
		excludeDirs: []string{"tmp", "run", "dev", "proc", "sys", "var/tmp", "var/log", "var/cache", "root/.ssh", "root/.cache", "lost+found"},
		excludeExact: map[string]bool{
			"root/.bash_history": true,
			"root/.zsh_history":  true,
			"etc/hostname":       true,
			"etc/hosts":          true,
			"etc/resolv.conf":    true,
		},
		excludeParts: []string{"etc/ssh/ssh_host_"},
	}
	if err := e.walk(upper, ""); err != nil {
		return err
	}
	if err := e.tw.Close(); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	if err := out.Sync(); err != nil {
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if fi, err := os.Stat(output); err == nil {
		e.st.Compressed = fi.Size()
	}
	b, _ := json.Marshal(e.st)
	fmt.Printf("RESULT %s\n", string(b))
	return nil
}

func (e *exporter) excluded(rel string) bool {
	if e.excludeExact[rel] {
		return true
	}
	for _, d := range e.excludeDirs {
		if rel == d || strings.HasPrefix(rel, d+"/") {
			return true
		}
	}
	for _, p := range e.excludeParts {
		if strings.HasPrefix(rel, p) || strings.Contains("/"+rel+"/", "/"+p+"/") {
			return true
		}
	}
	return false
}

func (e *exporter) walk(realDir, relDir string) error {
	entries, err := os.ReadDir(realDir)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, de := range entries {
		names = append(names, de.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		rel := name
		if relDir != "" {
			rel = path.Join(relDir, name)
		}
		if e.excluded(rel) {
			continue
		}
		real := filepath.Join(realDir, name)
		fi, err := os.Lstat(real)
		if err != nil {
			return err
		}
		xattrs, err := readXattrs(real)
		if err != nil {
			return fmt.Errorf("read xattrs %s: %w", rel, err)
		}
		if err := checkUnsupported(rel, xattrs); err != nil {
			return err
		}
		if isWhiteout(fi, xattrs) {
			if err := e.writeWhiteout(rel, fi.ModTime()); err != nil {
				return err
			}
			continue
		}
		mode := fi.Mode()
		if mode.IsDir() {
			if err := e.writeDir(rel, fi, xattrs); err != nil {
				return err
			}
			if isOpaque(xattrs) {
				if err := e.writeOpaque(rel, fi.ModTime()); err != nil {
					return err
				}
			}
			if err := e.walk(real, rel); err != nil {
				return err
			}
			continue
		}
		if mode&os.ModeSymlink != 0 {
			target, err := os.Readlink(real)
			if err != nil {
				return err
			}
			hdr, err := tar.FileInfoHeader(fi, target)
			if err != nil {
				return err
			}
			hdr.Name = rel
			hdr.Linkname = target
			hdr.Format = tar.FormatPAX
			setXattrs(hdr, xattrs)
			if err := e.tw.WriteHeader(hdr); err != nil {
				return err
			}
			e.st.Symlinks++
			continue
		}
		if mode.IsRegular() {
			if err := e.writeFile(real, rel, fi, xattrs); err != nil {
				return err
			}
			continue
		}
		// Skip sockets, fifos and other special files.
	}
	return nil
}

func (e *exporter) writeDir(rel string, fi os.FileInfo, xattrs map[string][]byte) error {
	hdr, err := tar.FileInfoHeader(fi, "")
	if err != nil {
		return err
	}
	hdr.Name = rel
	hdr.Format = tar.FormatPAX
	setXattrs(hdr, xattrs)
	if err := e.tw.WriteHeader(hdr); err != nil {
		return err
	}
	e.st.Dirs++
	return nil
}

func (e *exporter) writeWhiteout(rel string, mod time.Time) error {
	dir := path.Dir(rel)
	name := ".wh." + path.Base(rel)
	if dir == "." || dir == "/" {
		name = ".wh." + path.Base(rel)
	} else {
		name = path.Join(dir, name)
	}
	hdr := &tar.Header{Name: name, Mode: 0644, Size: 0, ModTime: mod, Typeflag: tar.TypeReg, Format: tar.FormatPAX}
	if err := e.tw.WriteHeader(hdr); err != nil {
		return err
	}
	e.st.Whiteouts++
	return nil
}

func (e *exporter) writeOpaque(rel string, mod time.Time) error {
	hdr := &tar.Header{Name: path.Join(rel, ".wh..wh..opq"), Mode: 0644, Size: 0, ModTime: mod, Typeflag: tar.TypeReg, Format: tar.FormatPAX}
	if err := e.tw.WriteHeader(hdr); err != nil {
		return err
	}
	e.st.OpaqueDirs++
	return nil
}

func (e *exporter) writeFile(real, rel string, fi os.FileInfo, xattrs map[string][]byte) error {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if ok {
		key := inodeKey{dev: uint64(st.Dev), ino: st.Ino}
		if prev, exists := e.seenInodes[key]; exists {
			hdr := &tar.Header{Name: rel, Typeflag: tar.TypeLink, Linkname: prev, Format: tar.FormatPAX}
			if err := e.tw.WriteHeader(hdr); err != nil {
				return err
			}
			e.st.Hardlinks++
			return nil
		}
		e.seenInodes[key] = rel
	}
	f, err := os.Open(real)
	if err != nil {
		return err
	}
	defer f.Close()
	hdr, err := tar.FileInfoHeader(fi, "")
	if err != nil {
		return err
	}
	hdr.Name = rel
	hdr.Format = tar.FormatPAX
	setXattrs(hdr, xattrs)
	if err := e.tw.WriteHeader(hdr); err != nil {
		return err
	}
	if _, err := io.Copy(e.tw, f); err != nil {
		return err
	}
	e.st.Files++
	e.st.Bytes += fi.Size()
	return nil
}

func isWhiteout(fi os.FileInfo, xattrs map[string][]byte) bool {
	if !fi.IsDir() && fi.Mode()&os.ModeCharDevice != 0 {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			if unix.Major(uint64(st.Rdev)) == 0 && unix.Minor(uint64(st.Rdev)) == 0 {
				return true
			}
		}
	}
	if _, ok := xattrs["trusted.overlay.whiteout"]; ok {
		return true
	}
	return false
}

func isOpaque(xattrs map[string][]byte) bool {
	v, ok := xattrs["trusted.overlay.opaque"]
	if !ok {
		return false
	}
	return len(v) > 0 && (v[0] == 'y' || v[0] == 'x')
}

func checkUnsupported(rel string, xattrs map[string][]byte) error {
	for _, k := range []string{"trusted.overlay.metacopy", "trusted.overlay.redirect"} {
		if _, ok := xattrs[k]; ok {
			return errors.New("unsupported overlay xattr " + k + " on " + rel)
		}
	}
	return nil
}

func readXattrs(p string) (map[string][]byte, error) {
	n, err := unix.Llistxattr(p, nil)
	if err != nil {
		if errors.Is(err, unix.ENOTSUP) {
			return map[string][]byte{}, nil
		}
		return nil, err
	}
	if n == 0 {
		return map[string][]byte{}, nil
	}
	buf := make([]byte, n)
	n, err = unix.Llistxattr(p, buf)
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	for _, name := range splitXattrNames(buf[:n]) {
		sz, err := unix.Lgetxattr(p, name, nil)
		if err != nil {
			return nil, err
		}
		if sz == 0 {
			out[name] = []byte{}
			continue
		}
		val := make([]byte, sz)
		sz, err = unix.Lgetxattr(p, name, val)
		if err != nil {
			return nil, err
		}
		out[name] = val[:sz]
	}
	return out, nil
}

func splitXattrNames(buf []byte) []string {
	var out []string
	start := 0
	for i, b := range buf {
		if b == 0 {
			if i > start {
				out = append(out, string(buf[start:i]))
			}
			start = i + 1
		}
	}
	return out
}

func setXattrs(hdr *tar.Header, xattrs map[string][]byte) {
	if len(xattrs) == 0 {
		return
	}
	if hdr.PAXRecords == nil {
		hdr.PAXRecords = map[string]string{}
	}
	for k, v := range xattrs {
		if strings.HasPrefix(k, "trusted.overlay.") {
			continue
		}
		hdr.PAXRecords["SCHILY.xattr."+k] = string(v)
	}
}
