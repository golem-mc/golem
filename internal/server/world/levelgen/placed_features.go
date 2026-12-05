package levelgen

import (
	_ "embed"
	"strings"
	"sync"
)

//go:embed placed_features.txt
var placedFeaturesData string

//go:embed sculk_features.txt
var sculkFeaturesData string

func PlacedFeatureJSON(name string) string {
	return placedFeatureTable()[strings.TrimPrefix(name, "minecraft:")]
}

var placedFeatureTable = sync.OnceValue(func() map[string]string {
	out := map[string]string{}
	for line := range strings.SplitSeq(placedFeaturesData+sculkFeaturesData, "\n") {
		if name, doc, ok := strings.Cut(line, "\t"); ok {
			out[name] = doc
		}
	}
	return out
})
