// Command chromestore packs the plugin for the Chrome Web Store:
//
//	go run ./cmd/chromestore FOLDER
//
// It writes swarm-chrome-VERSION.zip there and uploads nothing. In it is what Chrome loads from the folder chrome, but the
// manifest has no "key": the store signs with a key of its own, which makes another ID. See docs/chrome-store.md.
package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"unicode/utf8"

	plugin "swarm/chrome"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: go run ./cmd/chromestore FOLDER")
		os.Exit(2)
	}
	if err := pack(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "chromestore:", err)
		os.Exit(1)
	}
}

func pack(folder string) error {
	list, err := plugin.Files.ReadDir(".")
	if err != nil {
		return err
	}
	var version string
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for _, e := range list {
		b, err := plugin.Files.ReadFile(e.Name())
		if err == nil && e.Name() == "manifest.json" {
			b, version, err = manifest(b)
		}
		if err != nil {
			return err
		}
		f, err := z.Create(e.Name()) // without a date, so the same plugin always makes the same file
		if err == nil {
			_, err = f.Write(b)
		}
		if err != nil {
			return err
		}
	}
	if err := z.Close(); err != nil {
		return err
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	at := filepath.Join(folder, "swarm-chrome-"+version+".zip")
	if err := os.WriteFile(at, out.Bytes(), 0o644); err != nil {
		return err
	}
	fmt.Println(at)
	return nil
}

var key = regexp.MustCompile(`(?m)^\s*"key": "[^"]*",\n`)

// manifest takes the key out, and leaves all else as it is written.
func manifest(b []byte) (out []byte, version string, err error) {
	out = key.ReplaceAll(b, nil)
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		return nil, "", fmt.Errorf("manifest.json: %w", err)
	}
	if _, still := m["key"]; still {
		return nil, "", errors.New(`the "key" in manifest.json is not on a line of its own, so it could not be taken out`)
	}
	version, _ = m["version"].(string)
	about, _ := m["description"].(string)
	if n := utf8.RuneCountInString(about); version == "" || n == 0 || n > 132 {
		return nil, "", fmt.Errorf("manifest.json needs a version, and a description of at most 132 characters: it has %d", n)
	}
	return out, version, nil
}
