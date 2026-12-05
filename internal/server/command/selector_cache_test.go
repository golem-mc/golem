package command

import (
	"fmt"
	"testing"
)

func TestParsedSelectorCache(t *testing.T) {
	selectorCache.Lock()
	clear(selectorCache.entries)
	selectorCache.Unlock()

	first, err := parsedSelector("@s", true)
	if err != nil {
		t.Fatal(err)
	}
	again, err := parsedSelector("@s", true)
	if err != nil || again != first {
		t.Fatal("successful parse was not reused")
	}
	if _, err := parsedSelector("@s", false); err == nil || err.Key != keySelectorNotAllowed {
		t.Fatalf("cached privileged selector bypassed permission: %v", err)
	}
	for range 2 {
		if _, err := parsedSelector("@e[", true); err == nil {
			t.Fatal("invalid selector parsed")
		}
	}
	selectorCache.Lock()
	n := len(selectorCache.entries)
	selectorCache.Unlock()
	if n != 1 {
		t.Fatalf("failed parses entered cache: %d entries", n)
	}
	for i := range 1024 {
		if _, err := parsedSelector(fmt.Sprintf("player%d", i), false); err != nil {
			t.Fatal(err)
		}
	}
	selectorCache.Lock()
	n = len(selectorCache.entries)
	selectorCache.Unlock()
	if n != 0 {
		t.Fatalf("cache not emptied past 1024 entries: %d", n)
	}
}
