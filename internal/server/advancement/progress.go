package advancement

import (
	"github.com/golem-mc/golem/internal/server/rules"
	"slices"
	"sync"
	"time"
)

type Progress struct {
	mu            sync.Mutex
	tree          *Tree
	obtained      []map[string]time.Time
	visible       []bool
	changed       map[*Node]struct{}
	rootsToUpdate map[*Node]struct{}
	first         bool
	selectedTab   *Node
	unknown       map[string][]byte
	completed     []*Node
	held          int
	// veto and playerContext run under the progress lock and must not call back into Progress.
	veto          func(n *Node, criterion string) bool
	playerContext func() (*rules.LootContext, rules.LootRand)
}

func (p *Progress) SetPlayerContext(f func() (*rules.LootContext, rules.LootRand)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.playerContext = f
}

func (p *Progress) SetVeto(veto func(n *Node, criterion string) bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.veto = veto
}

func NewProgress(tree *Tree) *Progress {
	return &Progress{
		tree:          tree,
		obtained:      make([]map[string]time.Time, len(tree.nodes)),
		visible:       make([]bool, len(tree.nodes)),
		changed:       map[*Node]struct{}{},
		rootsToUpdate: map[*Node]struct{}{},
		first:         true,
	}
}

func (p *Progress) isDone(n *Node) bool {
	if len(n.Requirements) == 0 {
		return false
	}
	got := p.obtained[n.index]
	for _, group := range n.Requirements {
		found := false
		for _, name := range group {
			if _, ok := got[name]; ok {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func hasCriterion(n *Node, name string) bool {
	for _, group := range n.Requirements {
		if slices.Contains(group, name) {
			return true
		}
	}
	return false
}

func (p *Progress) Award(n *Node, criterion string, at time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.award(n, criterion, at)
}

func (p *Progress) award(n *Node, criterion string, at time.Time) bool {
	if !hasCriterion(n, criterion) {
		return false
	}
	got := p.obtained[n.index]
	if _, ok := got[criterion]; ok {
		return false
	}
	if p.veto != nil && p.veto(n, criterion) {
		return false
	}
	wasDone := p.isDone(n)
	if got == nil {
		got = map[string]time.Time{}
		p.obtained[n.index] = got
	}
	got[criterion] = at
	p.changed[n] = struct{}{}
	if !wasDone && p.isDone(n) {
		p.rootsToUpdate[n.Root()] = struct{}{}
		p.completed = append(p.completed, n)
	}
	return true
}

func (p *Progress) Revoke(n *Node, criterion string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	got := p.obtained[n.index]
	if _, ok := got[criterion]; !ok {
		return false
	}
	wasDone := p.isDone(n)
	delete(got, criterion)
	p.changed[n] = struct{}{}
	if wasDone && !p.isDone(n) {
		p.rootsToUpdate[n.Root()] = struct{}{}
	}
	return true
}

func (p *Progress) SetAwarded(n *Node, criteria []string, at time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(criteria) == 0 && len(p.obtained[n.index]) == 0 {
		return
	}
	wasDone := p.isDone(n)
	want := map[string]time.Time{}
	for _, c := range criteria {
		if !hasCriterion(n, c) {
			continue
		}
		t, ok := p.obtained[n.index][c]
		if !ok {
			t = at
		}
		want[c] = t
	}
	if len(want) == len(p.obtained[n.index]) {
		same := true
		for c := range want {
			if _, ok := p.obtained[n.index][c]; !ok {
				same = false
			}
		}
		if same {
			return
		}
	}
	if len(want) == 0 {
		p.obtained[n.index] = nil
	} else {
		p.obtained[n.index] = want
	}
	p.changed[n] = struct{}{}
	if wasDone != p.isDone(n) {
		p.rootsToUpdate[n.Root()] = struct{}{}
	}
}

func (p *Progress) TakeCompleted() []*Node {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := p.completed
	p.completed = nil
	return out
}

func (p *Progress) Obtained(n *Node, criterion string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, ok := p.obtained[n.index][criterion]
	return ok
}

func (p *Progress) Remaining(n *Node) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []string
	for _, group := range n.Requirements {
		for _, name := range group {
			if _, ok := p.obtained[n.index][name]; !ok {
				out = append(out, name)
			}
		}
	}
	return out
}

func (p *Progress) HasProgress(n *Node) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.obtained[n.index]) > 0
}

func (p *Progress) Completed(n *Node) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []string
	for _, group := range n.Requirements {
		for _, name := range group {
			if _, ok := p.obtained[n.index][name]; ok {
				out = append(out, name)
			}
		}
	}
	return out
}

func (p *Progress) Done(n *Node) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.isDone(n)
}

type CriterionState struct {
	Name     string
	Obtained time.Time
}

type NodeProgress struct {
	Node     *Node
	Criteria []CriterionState
}

type Update struct {
	Reset    bool
	Show     bool
	Added    []*Node
	Removed  []string
	Progress []NodeProgress
}

func (u Update) Sends() bool {
	return len(u.Added) > 0 || len(u.Removed) > 0 || len(u.Progress) > 0
}

func (p *Progress) Flush() (Update, bool) { return p.FlushShow(true) }

func (p *Progress) FlushShow(show bool) (Update, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.flushLocked(show)
}

func (p *Progress) Hold() (release func()) {
	p.mu.Lock()
	p.held++
	p.mu.Unlock()
	return func() {
		p.mu.Lock()
		p.held--
		p.mu.Unlock()
	}
}

func (p *Progress) FlushTick() (Update, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.held > 0 {
		return Update{}, false
	}
	return p.flushLocked(true)
}

func (p *Progress) flushLocked(show bool) (Update, bool) {
	if !p.first && len(p.rootsToUpdate) == 0 && len(p.changed) == 0 {
		return Update{}, false
	}
	u := Update{Reset: p.first, Show: show}
	p.first = false
	for _, root := range p.tree.roots {
		if _, ok := p.rootsToUpdate[root]; !ok {
			continue
		}
		p.evaluateVisibility(root, func(n *Node, show bool) {
			switch {
			case show && !p.visible[n.index]:
				p.visible[n.index] = true
				u.Added = append(u.Added, n)
				p.changed[n] = struct{}{}
			case !show && p.visible[n.index]:
				p.visible[n.index] = false
				u.Removed = append(u.Removed, n.ID)
			}
		})
	}
	clear(p.rootsToUpdate)
	for _, n := range p.tree.nodes {
		if _, ok := p.changed[n]; !ok || !p.visible[n.index] {
			continue
		}
		np := NodeProgress{Node: n}
		for _, group := range n.Requirements {
			for _, name := range group {
				np.Criteria = append(np.Criteria, CriterionState{Name: name, Obtained: p.obtained[n.index][name]})
			}
		}
		u.Progress = append(u.Progress, np)
	}
	clear(p.changed)
	return u, u.Sends()
}

func (p *Progress) SelectTab(n *Node) (tab *Node, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if n != nil && (n.ParentNode != nil || n.Display == nil) {
		n = nil
	}
	if n == p.selectedTab {
		return nil, false
	}
	p.selectedTab = n
	return n, true
}

type visibilityRule int8

const (
	ruleNoChange visibilityRule = iota
	ruleShow
	ruleHide
)

const visibilityDepth = 2

func (p *Progress) ruleOf(n *Node, done bool) visibilityRule {
	switch {
	case n.Display == nil:
		return ruleHide
	case done:
		return ruleShow
	case n.Display.Hidden:
		return ruleHide
	}
	return ruleNoChange
}

func (p *Progress) evaluateVisibility(root *Node, out func(n *Node, show bool)) {
	stack := make([]visibilityRule, visibilityDepth+1, 16)
	var walk func(n *Node) bool
	walk = func(n *Node) bool {
		done := p.isDone(n)
		stack = append(stack, p.ruleOf(n, done))
		doneBelow := done
		for _, child := range n.Children {
			if walk(child) {
				doneBelow = true
			}
		}
		show := doneBelow
		if !show {
			for i := 0; i <= visibilityDepth; i++ {
				if r := stack[len(stack)-1-i]; r != ruleNoChange {
					show = r == ruleShow
					break
				}
			}
		}
		stack = stack[:len(stack)-1]
		out(n, show)
		return doneBelow
	}
	walk(root)
}
