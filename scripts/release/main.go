// Command release builds rise for every system and packs it into dist:
//
//	go run ./scripts/release v1.0.0
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

var targets = []struct{ os, arch, name string }{
	{"windows", "amd64", "windows-x64"},
	{"windows", "arm64", "windows-arm64"},
	{"darwin", "arm64", "macos-apple-silicon"},
	{"darwin", "amd64", "macos-intel"},
	{"linux", "amd64", "linux-x64"},
	{"linux", "arm64", "linux-arm64"},
}

const (
	dist = "dist"
	site = "https://github.com/SAUNAK-RAMIYA-SEBASAN/rise"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 1 || !regexp.MustCompile(`^v\d+\.\d+\.\d+[-.\w]*$`).MatchString(args[0]) {
		return errors.New("give a version such as v1.0.0")
	}
	version := args[0]
	if err := os.MkdirAll(dist, 0o755); err != nil {
		return err
	}
	notices, err := licenses()
	if err != nil {
		return err
	}
	var sums strings.Builder
	for _, t := range targets {
		program := "rise"
		if t.os == "windows" {
			program += ".exe"
		}
		built := filepath.Join(dist, "build-"+t.name)
		if _, err := goTool(t.os, t.arch, "build", "-trimpath", "-ldflags", "-s -w -X main.version="+version, "-o", built, "."); err != nil {
			return err
		}
		data, err := os.ReadFile(built)
		if err != nil {
			return err
		}
		if err := os.Remove(built); err != nil {
			return err
		}
		readme, err := os.ReadFile("README.md")
		if err != nil {
			return err
		}
		// The pictures and the guide are not in the download, so point to GitHub.
		readme = []byte(strings.NewReplacer("](assets/", "]("+site+"/raw/main/assets/", "](docs/", "]("+site+"/blob/main/docs/").Replace(string(readme)))
		files := []file{{program, data, 0o755}, {"README.md", readme, 0o644}, {"THIRD-PARTY-LICENSES.txt", notices, 0o644}}
		if license, err := os.ReadFile("LICENSE"); err == nil {
			files = append(files, file{"LICENSE", license, 0o644})
		}
		name, pack := "rise-"+version+"-"+t.name+".tar.gz", packTar
		if t.os == "windows" {
			name, pack = "rise-"+version+"-"+t.name+".zip", packZip
		}
		var b bytes.Buffer
		if err := pack(&b, files); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dist, name), b.Bytes(), 0o644); err != nil {
			return err
		}
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(b.Bytes()), name)
		fmt.Printf("%s  %.1f MB\n", name, float64(b.Len())/(1<<20))
	}
	return os.WriteFile(filepath.Join(dist, "checksums.txt"), []byte(sums.String()), 0o644)
}

func goTool(goos, goarch string, args ...string) (string, error) {
	cmd := exec.Command("go", args...)
	cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED=0")
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	return string(out), err
}

// licenses collects the license of every module that ends up in a program,
// which most of them ask for.
func licenses() ([]byte, error) {
	var modules []string
	for _, t := range targets {
		out, err := goTool(t.os, t.arch, "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}\t{{.Dir}}{{end}}{{end}}", ".")
		if err != nil {
			return nil, err
		}
		modules = append(modules, strings.Split(strings.ReplaceAll(out, "\r", ""), "\n")...)
	}
	root, err := goTool("", "", "env", "GOROOT")
	if err != nil {
		return nil, err
	}
	modules = append(modules, "The Go standard library\t"+strings.TrimSpace(root))
	slices.Sort(modules)
	var b bytes.Buffer
	b.WriteString("rise contains the following software.\n")
	for _, m := range slices.Compact(modules) {
		name, dir, ok := strings.Cut(m, "\t")
		if !ok {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		found := false
		for _, e := range entries {
			upper := strings.ToUpper(e.Name())
			if e.IsDir() || !strings.HasPrefix(upper, "LICEN") && !strings.HasPrefix(upper, "COPYING") && !strings.HasPrefix(upper, "NOTICE") {
				continue
			}
			text, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				return nil, err
			}
			fmt.Fprintf(&b, "\n%s\n%s\n\n%s\n", strings.Repeat("=", 72), name, strings.TrimSpace(strings.ReplaceAll(string(text), "\r\n", "\n")))
			found = true
		}
		if !found {
			return nil, fmt.Errorf("%s has no license file", name)
		}
	}
	return b.Bytes(), nil
}

type file struct {
	name string
	data []byte
	mode int64
}

func packZip(w io.Writer, files []file) error {
	z := zip.NewWriter(w)
	for _, f := range files {
		h := &zip.FileHeader{Name: f.name, Method: zip.Deflate, Modified: time.Now()}
		h.SetMode(os.FileMode(f.mode))
		part, err := z.CreateHeader(h)
		if err != nil {
			return err
		}
		if _, err := part.Write(f.data); err != nil {
			return err
		}
	}
	return z.Close()
}

func packTar(w io.Writer, files []file) error {
	g := gzip.NewWriter(w)
	t := tar.NewWriter(g)
	for _, f := range files {
		if err := t.WriteHeader(&tar.Header{Name: f.name, Mode: f.mode, Size: int64(len(f.data)), ModTime: time.Now()}); err != nil {
			return err
		}
		if _, err := t.Write(f.data); err != nil {
			return err
		}
	}
	if err := t.Close(); err != nil {
		return err
	}
	return g.Close()
}
