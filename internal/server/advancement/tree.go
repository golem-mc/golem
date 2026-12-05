package advancement

import (
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/golem-mc/golem/registry"
)

type Node struct {
	*registry.Advancement
	ParentNode *Node
	Children   []*Node
	X, Y       float32
	index      int
}

func (n *Node) Root() *Node {
	for n.ParentNode != nil {
		n = n.ParentNode
	}
	return n
}

func (n *Node) HasCriterion(name string) bool { return hasCriterion(n, name) }

type Tree struct {
	nodes      []*Node
	byID       map[string]*Node
	roots      []*Node
	byTrigger  map[string][]criterionRef
	heldBy     map[int32][]criterionRef
	heldAny    []criterionRef
	stackTests bool
}

type criterionRef struct {
	n *Node
	i int
}

var vanilla = sync.OnceValue(func() *Tree { return NewTree(registry.Advancements) })

func Vanilla() *Tree { return vanilla() }

var packed atomic.Pointer[Tree]

func Current() *Tree {
	if t := packed.Load(); t != nil {
		return t
	}
	return Vanilla()
}

func ApplyPack(pack []registry.Advancement) *Tree { return ApplyPackHiding(pack, nil) }

func ApplyPackHiding(pack []registry.Advancement, hidden map[string]bool) *Tree {
	if len(pack) == 0 && len(hidden) == 0 {
		packed.Store(nil)
		return Vanilla()
	}
	byID := make(map[string]registry.Advancement, len(registry.Advancements)+len(pack))
	for _, a := range registry.Advancements {
		if !hidden[a.ID] {
			byID[a.ID] = a
		}
	}
	for _, a := range pack {
		byID[a.ID] = a
	}
	merged := make([]registry.Advancement, 0, len(byID))
	for _, a := range byID {
		merged = append(merged, a)
	}
	slices.SortFunc(merged, func(a, b registry.Advancement) int { return strings.Compare(a.ID, b.ID) })
	t := NewTree(merged)
	packed.Store(t)
	return t
}

func NewTree(advancements []registry.Advancement) *Tree {
	t := &Tree{byID: map[string]*Node{}, byTrigger: map[string][]criterionRef{}, heldBy: map[int32][]criterionRef{}}
	pending := make([]*registry.Advancement, len(advancements))
	for i := range advancements {
		pending[i] = &advancements[i]
	}
	for len(pending) > 0 {
		rest := pending[:0]
		for _, a := range pending {
			var parent *Node
			if a.Parent != "" {
				if parent = t.byID[a.Parent]; parent == nil {
					rest = append(rest, a)
					continue
				}
			}
			n := &Node{Advancement: a, ParentNode: parent, index: len(t.nodes)}
			t.nodes = append(t.nodes, n)
			t.byID[a.ID] = n
			if parent == nil {
				t.roots = append(t.roots, n)
			} else {
				parent.Children = append(parent.Children, n)
			}
		}
		if len(rest) == len(pending) {
			ids := make([]string, len(rest))
			for i, a := range rest {
				ids[i] = a.ID
			}
			slog.Error("Couldn't load advancements, their parents are missing or form a cycle", "advancements", ids)
			break
		}
		pending = rest
	}
	for _, n := range t.nodes {
		for i, c := range n.Criteria {
			ref := criterionRef{n, i}
			switch {
			case c.Unmodelled:
			case c.Trigger == TriggerInventoryChanged && c.ItemTests != nil:
				t.heldAny = append(t.heldAny, ref)
				t.stackTests = true
			case c.Trigger == TriggerInventoryChanged && len(c.Items) == 1:
				for _, item := range c.Items[0] {
					if refs := t.heldBy[item]; len(refs) == 0 || refs[len(refs)-1] != ref {
						t.heldBy[item] = append(refs, ref)
					}
				}
			case c.Trigger == TriggerInventoryChanged:
				t.heldAny = append(t.heldAny, ref)
			default:
				t.byTrigger[c.Trigger] = append(t.byTrigger[c.Trigger], ref)
			}
		}
	}
	for _, n := range t.nodes {
		slices.SortFunc(n.Children, func(a, b *Node) int { return strings.Compare(a.ID, b.ID) })
	}
	for _, root := range t.roots {
		if root.Display != nil {
			layout(root)
		}
	}
	return t
}

func (t *Tree) Get(id string) *Node { return t.byID[id] }

func (t *Tree) Roots() []*Node { return t.roots }

func (t *Tree) All() []*Node { return t.nodes }

func (t *Tree) Len() int { return len(t.nodes) }
