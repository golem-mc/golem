package servertest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/golem-mc/golem/registry"
)

func PackEnchantments(t *testing.T, files map[string]string) string {
	t.Helper()
	t.Cleanup(func() { registry.ApplyPackRegistries(nil); registry.ApplyPackEnchantments(nil) })
	dir := t.TempDir()
	pack := filepath.Join(dir, "datapacks", "p")
	files["pack.mcmeta"] = `{"pack":{"description":"p"}}`
	for file, body := range files {
		path := filepath.Join(pack, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}
