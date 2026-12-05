package vanilla

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
)

const (
	langPath       = "assets/minecraft/lang/en_us.json"
	deprecatedPath = "assets/minecraft/lang/deprecated.json"
)

var unsupportedFormat = regexp.MustCompile(`%(\d+\$)?[\d.]*[df]`)

func LoadClientLanguage(jarPath string) (map[string]string, error) {
	zr, err := zip.OpenReader(jarPath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	read := func(name string) ([]byte, error) {
		f, err := zr.Open(name)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return io.ReadAll(f)
	}
	raw, err := read(langPath)
	if err != nil {
		return nil, err
	}
	var entries map[string]string
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, fmt.Errorf("%s: %w", langPath, err)
	}
	for k, v := range entries {
		entries[k] = unsupportedFormat.ReplaceAllString(v, "%${1}s")
	}
	raw, err = read(deprecatedPath)
	if err != nil {
		return nil, err
	}
	var deprecated struct {
		Removed []string        `json:"removed"`
		Renamed Ordered[string] `json:"renamed"`
	}
	if err := json.Unmarshal(raw, &deprecated); err != nil {
		return nil, fmt.Errorf("%s: %w", deprecatedPath, err)
	}
	for _, key := range deprecated.Removed {
		delete(entries, key)
	}
	for source, destination := range deprecated.Renamed.All() {
		if value, ok := entries[source]; ok {
			delete(entries, source)
			entries[destination] = value
		} else {
			delete(entries, destination)
		}
	}
	return entries, nil
}
