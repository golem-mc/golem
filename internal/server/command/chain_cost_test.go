package command

import (
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
)

func longExecuteChain() string {
	return "execute " + strings.Repeat("as @s ", 32700/6) + "run say hi"
}

type forkSource struct {
	Source
	bodies []Entity
	limit  int32
	views  int
}

func (s *forkSource) InContext(Context) (Source, bool)  { s.views++; return s, true }
func (s *forkSource) IntRule(world.GameRuleIndex) int32 { return s.limit }
func (s *forkSource) PermLevel() int                    { return PermLevelOwners }
func (s *forkSource) Entities(q EntityQuery) []Entity {
	if q.Limit > 0 {
		return filterUpTo(s.bodies, q.Accept, q.Limit)
	}
	return s.bodies
}
func (s *forkSource) OnlineTargets() []Target   { return nil }
func (s *forkSource) Position() player.Position { return player.Position{} }
func (s *forkSource) DimensionName() string     { return world.DimensionName }

type forkBody struct{ Entity }

func (forkBody) Position() player.Position { return player.Position{} }
func (forkBody) DimensionName() string     { return world.DimensionName }
func (forkBody) Alive() bool               { return true }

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
