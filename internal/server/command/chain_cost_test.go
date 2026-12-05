package command

import (
	"strings"
	"testing"
)

// longExecuteChain is an execute of about 32k characters, the most a chat
// command carries, that chains as @s until it runs a say.
func longExecuteChain() string {
	return "execute " + strings.Repeat("as @s ", 32700/6) + "run say hi"
}

// BenchmarkMatchLongExecuteChain is the walk of the longest chained execute.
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

// BenchmarkSuggestLongExecuteChain completes the targets of the last as in
// the longest chained execute.
func BenchmarkSuggestLongExecuteChain(b *testing.B) {
	tree := ForLevel(PermLevelGamemasters)
	input := longExecuteChain()
	partial := "/" + input[:strings.LastIndex(input, " as ")+len(" as ")]
	b.ReportAllocs()
	for b.Loop() {
		Suggest(tree, partial, nil)
	}
}
