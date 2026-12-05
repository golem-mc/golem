package codeofconduct

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const DefaultDir = "codeofconduct"

type Texts map[string]string

var colorCodes = regexp.MustCompile(`(?i)\x{00A7}[0-9A-FK-OR]`)

func Load(dir string) (Texts, error) {
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("code of conduct folder does not exist: %s", dir)
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to read code of conduct folder: %w", err)
	}
	texts := Texts{}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".txt") {
			continue
		}
		real, err := filepath.EvalSymlinks(filepath.Join(dir, name))
		if err != nil {
			return nil, fmt.Errorf("failed to read code of conduct file %s: %w", name, err)
		}
		real, err = filepath.Abs(real)
		if err != nil {
			return nil, err
		}
		if filepath.Dir(real) != root {
			return nil, fmt.Errorf("failed to read code of conduct file %q because it links to a file outside the allowed directory", name)
		}
		data, err := os.ReadFile(real)
		if err != nil {
			return nil, fmt.Errorf("failed to read code of conduct file %s: %w", name, err)
		}
		lang := strings.ToLower(strings.TrimSuffix(name, ".txt"))
		texts[lang] = colorCodes.ReplaceAllString(joinLines(string(data)), "")
	}
	return texts, nil
}

func joinLines(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.TrimSuffix(s, "\n")
}

func (t Texts) Pick(language string) (string, bool) {
	if text, ok := t[strings.ToLower(language)]; ok {
		return text, true
	}
	if text, ok := t["en_us"]; ok {
		return text, true
	}
	var first string
	for lang := range t {
		if first == "" || lang < first {
			first = lang
		}
	}
	if first == "" {
		return "", false
	}
	return t[first], true
}
