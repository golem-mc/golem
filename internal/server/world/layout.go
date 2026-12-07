package world

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

func DimensionDir(root, name string) string {
	namespace, path, ok := strings.Cut(name, ":")
	if !ok {
		namespace, path = "minecraft", name
	}
	return filepath.Join(root, "dimensions", namespace, path)
}

var legacyMoves = func() [][2]string {
	moves := [][2]string{
		{"advancements", filepath.Join("players", "advancements")},
		{"playerdata", filepath.Join("players", "data")},
		{"stats", filepath.Join("players", "stats")},
		{filepath.Join("data", "scoreboard.dat"), filepath.Join("data", "minecraft", "scoreboard.dat")},
		{filepath.Join("data", "stopwatches.dat"), filepath.Join("data", "minecraft", "stopwatches.dat")},
		{filepath.Join("data", "idcounts.dat"), filepath.Join("data", "minecraft", "maps", "last_id.dat")},
		{filepath.Join("data", "random_sequences.dat"), filepath.Join("data", "minecraft", "random_sequences.dat")},
	}
	for _, d := range []struct{ old, name string }{
		{"", DimensionName}, {"DIM-1", NetherName}, {"DIM1", EndName},
	} {
		dst := DimensionDir("", d.name)
		for _, folder := range []string{"region", "entities", "poi"} {
			moves = append(moves, [2]string{filepath.Join(d.old, folder), filepath.Join(dst, folder)})
		}
		for _, file := range [][2]string{
			{"chunks.dat", "chunk_tickets.dat"},
			{"raids.dat", "raids.dat"},
			{"raids_end.dat", "raids.dat"},
			{"world_border.dat", "world_border.dat"},
		} {
			moves = append(moves, [2]string{
				filepath.Join(d.old, "data", file[0]),
				filepath.Join(dst, "data", "minecraft", file[1]),
			})
		}
	}
	return moves
}()

func legacyDataMoves(root string) ([][2]string, error) {
	entries, err := os.ReadDir(filepath.Join(root, "data"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var moves [][2]string
	for _, entry := range entries {
		name := entry.Name()
		if namespace, ok := strings.CutPrefix(name, "command_storage_"); ok {
			if namespace, ok := strings.CutSuffix(namespace, ".dat"); ok && namespaceName(namespace) {
				moves = append(moves, [2]string{
					filepath.Join("data", name),
					filepath.Join("data", namespace, "command_storage.dat"),
				})
			}
			continue
		}
		if number, ok := strings.CutPrefix(name, "map_"); ok {
			if number, ok := strings.CutSuffix(number, ".dat"); ok && mapNumber(number) {
				moves = append(moves, [2]string{
					filepath.Join("data", name),
					filepath.Join("data", "minecraft", "maps", number+".dat"),
				})
			}
		}
	}
	return moves, nil
}

func namespaceName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' && r != '.' && r != '-' {
			return false
		}
	}
	return true
}

func mapNumber(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func legacyDimensionDataMoves(root string) ([][2]string, error) {
	namespaces, err := os.ReadDir(filepath.Join(root, "dimensions"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var moves [][2]string
	for _, ns := range namespaces {
		if !ns.IsDir() {
			continue
		}
		dims, err := os.ReadDir(filepath.Join(root, "dimensions", ns.Name()))
		if err != nil {
			return nil, err
		}
		for _, dim := range dims {
			if !dim.IsDir() {
				continue
			}
			dataDir := filepath.Join("dimensions", ns.Name(), dim.Name(), "data")
			for _, file := range [][2]string{
				{"chunks.dat", "chunk_tickets.dat"},
				{"raids.dat", "raids.dat"},
				{"world_border.dat", "world_border.dat"},
			} {
				moves = append(moves, [2]string{
					filepath.Join(dataDir, file[0]),
					filepath.Join(dataDir, "minecraft", file[1]),
				})
			}
		}
	}
	return moves, nil
}

func legacyGeneratedMoves(root string) ([][2]string, error) {
	entries, err := os.ReadDir(filepath.Join(root, "generated"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var moves [][2]string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		moves = append(moves, [2]string{
			filepath.Join("generated", entry.Name(), "structures"),
			filepath.Join("generated", entry.Name(), "structure"),
		})
	}
	return moves, nil
}

func MigrateLayout(root string) error {
	for _, scan := range []func(string) ([][2]string, error){
		legacyDimensionDataMoves,
		func(string) ([][2]string, error) { return legacyMoves, nil },
		legacyDataMoves,
		legacyGeneratedMoves,
	} {
		moves, err := scan(root)
		if err != nil {
			return fmt.Errorf("migrate the world layout: %w", err)
		}
		for _, move := range moves {
			if err := moveLegacy(root, move[0], move[1]); err != nil {
				return err
			}
		}
	}
	for _, dir := range []string{"DIM-1/data", "DIM1/data", "DIM-1", "DIM1"} {
		if err := os.Remove(filepath.Join(root, dir)); err == nil {
			slog.Info("removed an emptied folder of the old world layout", "dir", filepath.Join(root, dir))
		}
	}
	return nil
}

func moveLegacy(root, from, to string) error {
	from, to = filepath.Join(root, from), filepath.Join(root, to)
	if _, err := os.Lstat(from); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("migrate the world layout: %w", err)
	}
	if _, err := os.Lstat(to); err == nil {
		slog.Warn("not moving a file of the old world layout, its new place is taken",
			"from", from, "to", to)
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("migrate the world layout: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return fmt.Errorf("migrate the world layout: %w", err)
	}
	if err := os.Rename(from, to); err != nil {
		return fmt.Errorf("migrate the world layout: %w", err)
	}
	slog.Info("moved to the current world layout", "from", from, "to", to)
	return nil
}
