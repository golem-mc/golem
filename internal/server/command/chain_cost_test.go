package command

import (
	"strings"
	"testing"
)

func longExecuteChain() string {
	return "execute " + strings.Repeat("as @s ", 32700/6) + "run say hi"
}

func BenchmarkMatchLongExecuteChain(b *testing.B) {
	tree := ForLevel(PermLevelGamemasters)
	input := longExecuteChain()
	tokens := Tokenize(input)
	b.ReportAllocs()
	for b.Loop() {
		if node, _ := Match(tree, input, tokens, true); node == nil {
			b.Fatal("no match")
		}
	}
}

func BenchmarkSuggestLongExecuteChain(b *testing.B) {
	tree := ForLevel(PermLevelGamemasters)
	input := longExecuteChain()
	partial := "/" + input[:strings.LastIndex(input, " as ")+len(" as ")]
	b.ReportAllocs()
	for b.Loop() {
		Suggest(tree, partial, nil)
	}
}
