package command

import (
	"slices"
	"strconv"

	"github.com/golem-mc/golem/nbt"
)

const maxNesting = 512

type nbtPlace struct {
	get nbt.Tag
	set func(nbt.Tag)
}

func (p nbtPath) hasRootMatch() bool {
	if len(p.nodes) == 0 {
		return false
	}
	_, ok := p.nodes[0].(matchRootObjectNode)
	return ok
}

func (p nbtPath) existingTarget(root nbt.CompoundTag, allowIndex bool) nbt.Tag {
	var tag nbt.Tag = root
	for _, node := range p.nodes {
		switch n := node.(type) {
		case compoundChildNode:
			compound, ok := tag.(nbt.CompoundTag)
			if !ok {
				return nil
			}
			tag = compound.Entries()[n.name]
		case indexedElementNode:
			list, ok := tag.(nbt.List)
			if !allowIndex || !ok {
				return nil
			}
			index, in := n.resolveIndex(len(list.Items))
			if !in {
				return nil
			}
			tag = list.Items[index]
		default:
			return nil
		}
	}
	return tag
}

func (p nbtPath) canSetLive(root nbt.CompoundTag) bool {
	return p.existingTarget(root, true) != nil
}

func (p nbtPath) canInsertLive(root nbt.CompoundTag) bool {
	_, ok := p.existingTarget(root, false).(nbt.List)
	return ok
}

func (p nbtPath) canRemoveLive(root nbt.CompoundTag) bool {
	if len(p.nodes) == 0 {
		return false
	}
	if _, ok := p.nodes[len(p.nodes)-1].(indexedElementNode); !ok {
		return false
	}
	p.nodes = p.nodes[:len(p.nodes)-1]
	return p.canInsertLive(root)
}

func (p nbtPath) rootKey() (string, bool) {
	nodes := p.nodes
	if len(nodes) > 0 {
		if _, ok := nodes[0].(matchRootObjectNode); ok {
			nodes = nodes[1:]
		}
	}
	if len(nodes) > 0 {
		switch node := nodes[0].(type) {
		case compoundChildNode:
			return node.name, true
		case matchObjectNode:
			return node.name, true
		}
	}
	return "", false
}

func (p nbtPlace) replace(tag nbt.Tag) {
	if p.set != nil {
		p.set(tag)
	}
}

func (p nbtPath) get(root nbt.Tag) ([]nbt.Tag, *pathError) {
	current := []nbt.Tag{root}
	for i, node := range p.nodes {
		var next []nbt.Tag
		for _, tag := range current {
			next = node.getTag(tag, next)
		}
		if len(next) == 0 {
			return nil, pathRefusal(pathNothingFoundKey, p.original[:p.elementEnd(i)])
		}
		current = next
	}
	return current, nil
}

func (p nbtPath) countMatching(root nbt.Tag) int {
	current := []nbt.Tag{root}
	for _, node := range p.nodes {
		var next []nbt.Tag
		for _, tag := range current {
			next = node.getTag(tag, next)
		}
		if len(next) == 0 {
			return 0
		}
		current = next
	}
	return len(current)
}

func (p nbtPath) elementEnd(index int) int {
	if index < len(p.ends) {
		return p.ends[index]
	}
	return len(p.original)
}

func (p nbtPath) placesCreated(root nbt.Tag, last func() nbt.Tag) ([]nbtPlace, *pathError) {
	current := []nbtPlace{{get: root}}
	for i, node := range p.nodes {
		var preferred func() nbt.Tag
		if i+1 < len(p.nodes) {
			preferred = p.nodes[i+1].preferredParent
		} else {
			preferred = last
		}
		var next []nbtPlace
		for _, place := range current {
			next = node.places(place, preferred, next)
		}
		if len(next) == 0 {
			return nil, pathRefusal(pathNothingFoundKey, p.original[:p.elementEnd(i)])
		}
		current = next
	}
	return current, nil
}

func (p nbtPath) placesFound(root nbt.Tag) []nbtPlace {
	if len(p.nodes) == 0 {
		return []nbtPlace{{get: root}}
	}
	current := []nbtPlace{{get: root}}
	for _, node := range p.nodes[:len(p.nodes)-1] {
		var next []nbtPlace
		for _, place := range current {
			next = node.found(place, next)
		}
		current = next
	}
	return current
}

func (p nbtPath) set(root nbt.Tag, value nbt.Tag) (int, *pathError) {
	if nbtTooDeep(value, len(p.nodes)) {
		return 0, pathRefusal(pathTooDeepKey)
	}
	if len(p.nodes) == 0 {
		return 0, nil
	}
	firstCopy := nbt.OrderedCopy(value)
	current := []nbtPlace{{get: root}}
	for i, node := range p.nodes[:len(p.nodes)-1] {
		var next []nbtPlace
		for _, place := range current {
			next = node.places(place, p.nodes[i+1].preferredParent, next)
		}
		if len(next) == 0 {
			return 0, pathRefusal(pathNothingFoundKey, p.original[:p.elementEnd(i)])
		}
		current = next
	}
	changed, usedFirst := 0, false
	nextValue := func() nbt.Tag {
		if !usedFirst {
			usedFirst = true
			return firstCopy
		}
		return nbt.OrderedCopy(firstCopy)
	}
	last := p.nodes[len(p.nodes)-1]
	for _, place := range current {
		changed += last.setTagAt(place, nextValue)
	}
	return changed, nil
}

func (p nbtPath) insert(index int, root nbt.Tag, values []nbt.Tag) (int, *pathError) {
	ins := make([]nbt.Tag, len(values))
	for i, value := range values {
		if nbtTooDeep(value, len(p.nodes)) {
			return 0, pathRefusal(pathTooDeepKey)
		}
		ins[i] = nbt.OrderedCopy(value)
	}
	places, err := p.placesCreated(root, func() nbt.Tag { return nbt.List{} })
	if err != nil {
		return 0, err
	}
	changed, shared := 0, false
	for _, place := range places {
		if list, ok := place.get.(nbt.List); ok {
			pos := index
			if index < 0 {
				pos = len(list.Items) + index + 1
			}
			moved := false
			for _, value := range ins {
				v := value
				if shared {
					v = nbt.OrderedCopy(value)
				}
				if pos < 0 || pos > len(list.Items) {
					return 0, pathRefusal(dataInvalidIndexKey, strconv.Itoa(pos))
				}
				insertListTag(&list, pos, v)
				pos++
				moved = true
			}
			shared = true
			place.replace(list)
			if moved {
				changed++
			}
			continue
		}
		if elements, kind, isArray := arrayElements(place.get); isArray {
			pos := index
			if index < 0 {
				pos = len(elements) + index + 1
			}
			moved := false
			for _, value := range ins {
				narrowed, ok := arrayNarrow(kind, value)
				if !ok {
					continue
				}
				if pos < 0 || pos > len(elements) {
					return 0, pathRefusal(dataInvalidIndexKey, strconv.Itoa(pos))
				}
				elements = slices.Insert(elements, pos, narrowed)
				pos++
				moved = true
			}
			if moved {
				if tag, ok := arrayOfKind(kind, elements); ok {
					place.replace(tag)
					changed++
				}
			}
			continue
		}
		return 0, pathRefusal(dataExpectedListKey, nbt.Stringify(place.get))
	}
	return changed, nil
}

func insertListTag(list *nbt.List, pos int, value nbt.Tag) {
	items := slices.Insert(list.Items, pos, value)
	if value.Type() == nbt.TypeCompound {
		*list = nbt.List{Elem: nbt.TypeCompound, Items: items}
		return
	}
	*list = nbt.ListOf(items)
}

func (p nbtPath) remove(root nbt.Tag) int {
	if len(p.nodes) == 0 {
		return 0
	}
	removed := 0
	last := p.nodes[len(p.nodes)-1]
	for _, place := range p.placesFound(root) {
		removed += last.removeAt(place)
	}
	return removed
}

func nbtTooDeep(tag nbt.Tag, depth int) bool {
	if depth >= maxNesting {
		return true
	}
	switch v := tag.(type) {
	case nbt.CompoundTag:
		for _, child := range v.Entries() {
			if nbtTooDeep(child, depth+1) {
				return true
			}
		}
	case nbt.List:
		for _, child := range v.Items {
			if nbtTooDeep(child, depth+1) {
				return true
			}
		}
	}
	return false
}

type nbtPathNode interface {
	getTag(tag nbt.Tag, results []nbt.Tag) []nbt.Tag
	places(parent nbtPlace, preferred func() nbt.Tag, out []nbtPlace) []nbtPlace
	found(parent nbtPlace, out []nbtPlace) []nbtPlace
	preferredParent() nbt.Tag
	setTagAt(parent nbtPlace, value func() nbt.Tag) int
	removeAt(parent nbtPlace) int
}

type compoundChildNode struct{ name string }

func (n compoundChildNode) getTag(tag nbt.Tag, results []nbt.Tag) []nbt.Tag {
	if c, ok := tag.(nbt.CompoundTag); ok {
		if child, ok := c.Entries()[n.name]; ok {
			return append(results, child)
		}
	}
	return results
}

func (n compoundChildNode) places(parent nbtPlace, preferred func() nbt.Tag, out []nbtPlace) []nbtPlace {
	c, ok := parent.get.(nbt.CompoundTag)
	if !ok {
		return out
	}
	child, ok := c.Entries()[n.name]
	if !ok {
		child = preferred()
		c.Set(n.name, child)
	}
	return append(out, nbtPlace{get: child, set: func(t nbt.Tag) { c.Set(n.name, t) }})
}

func (n compoundChildNode) found(parent nbtPlace, out []nbtPlace) []nbtPlace {
	c, ok := parent.get.(nbt.CompoundTag)
	if !ok {
		return out
	}
	if child, ok := c.Entries()[n.name]; ok {
		out = append(out, nbtPlace{get: child, set: func(t nbt.Tag) { c.Set(n.name, t) }})
	}
	return out
}

func (compoundChildNode) preferredParent() nbt.Tag { return &nbt.OrderedCompound{} }

func (n compoundChildNode) setTagAt(parent nbtPlace, value func() nbt.Tag) int {
	c, ok := parent.get.(nbt.CompoundTag)
	if !ok {
		return 0
	}
	next := value()
	if existing, ok := c.Entries()[n.name]; ok && nbt.Equal(existing, next) {
		return 0
	}
	c.Set(n.name, next)
	return 1
}

func (n compoundChildNode) removeAt(parent nbtPlace) int {
	c, ok := parent.get.(nbt.CompoundTag)
	if !ok {
		return 0
	}
	if _, ok := c.Entries()[n.name]; !ok {
		return 0
	}
	c.Delete(n.name)
	return 1
}

type indexedElementNode struct{ index int }

func (n indexedElementNode) resolveIndex(size int) (int, bool) {
	index := n.index
	if index < 0 {
		index += size
	}
	return index, index >= 0 && index < size
}

func (n indexedElementNode) getTag(tag nbt.Tag, results []nbt.Tag) []nbt.Tag {
	elements, ok := collectionElements(tag)
	if !ok {
		return results
	}
	if index, ok := n.resolveIndex(len(elements)); ok {
		return append(results, elements[index])
	}
	return results
}

func arrayElementSetter(parent nbtPlace, kind nbt.Type, elements []nbt.Tag, index int) func(nbt.Tag) {
	return func(t nbt.Tag) {
		narrowed, ok := arrayNarrow(kind, t)
		if !ok {
			return
		}
		replaced := slices.Clone(elements)
		replaced[index] = narrowed
		if tag, ok := arrayOfKind(kind, replaced); ok {
			parent.replace(tag)
		}
	}
}

func (n indexedElementNode) places(parent nbtPlace, preferred func() nbt.Tag, out []nbtPlace) []nbtPlace {
	return n.found(parent, out)
}

func (n indexedElementNode) found(parent nbtPlace, out []nbtPlace) []nbtPlace {
	if list, ok := parent.get.(nbt.List); ok {
		if index, in := n.resolveIndex(len(list.Items)); in {
			items := list.Items
			out = append(out, nbtPlace{get: items[index], set: func(t nbt.Tag) { items[index] = t }})
		}
		return out
	}
	if elements, kind, isArray := arrayElements(parent.get); isArray {
		if index, in := n.resolveIndex(len(elements)); in {
			out = append(out, nbtPlace{get: elements[index], set: arrayElementSetter(parent, kind, elements, index)})
		}
	}
	return out
}

func (indexedElementNode) preferredParent() nbt.Tag { return nbt.List{} }

func (n indexedElementNode) setTagAt(parent nbtPlace, value func() nbt.Tag) int {
	if list, ok := parent.get.(nbt.List); ok {
		index, in := n.resolveIndex(len(list.Items))
		if !in {
			return 0
		}
		next := value()
		if nbt.Equal(list.Items[index], next) {
			return 0
		}
		list.Items[index] = next
		parent.replace(list)
		return 1
	}
	if elements, kind, isArray := arrayElements(parent.get); isArray {
		index, in := n.resolveIndex(len(elements))
		if !in || nbt.Equal(elements[index], value()) {
			return 0
		}
		narrowed, ok := arrayNarrow(kind, value())
		if !ok {
			return 0
		}
		replaced := slices.Clone(elements)
		replaced[index] = narrowed
		if tag, ok := arrayOfKind(kind, replaced); ok {
			parent.replace(tag)
			return 1
		}
	}
	return 0
}

func (n indexedElementNode) removeAt(parent nbtPlace) int {
	if list, ok := parent.get.(nbt.List); ok {
		index, in := n.resolveIndex(len(list.Items))
		if !in {
			return 0
		}
		list.Items = slices.Delete(list.Items, index, index+1)
		parent.replace(list)
		return 1
	}
	if elements, kind, isArray := arrayElements(parent.get); isArray {
		index, in := n.resolveIndex(len(elements))
		if !in {
			return 0
		}
		if tag, ok := arrayOfKind(kind, slices.Delete(slices.Clone(elements), index, index+1)); ok {
			parent.replace(tag)
			return 1
		}
	}
	return 0
}

type allElementsNode struct{}

func (allElementsNode) getTag(tag nbt.Tag, results []nbt.Tag) []nbt.Tag {
	elements, ok := collectionElements(tag)
	if !ok {
		return results
	}
	return append(results, elements...)
}

func (allElementsNode) places(parent nbtPlace, preferred func() nbt.Tag, out []nbtPlace) []nbtPlace {
	if list, ok := parent.get.(nbt.List); ok {
		if len(list.Items) == 0 {
			created := preferred()
			insertListTag(&list, 0, created)
			parent.replace(list)
			return append(out, nbtPlace{get: created, set: func(t nbt.Tag) {
				list.Items[0] = t
				parent.replace(list)
			}})
		}
		items := list.Items
		for i := range items {
			index := i
			out = append(out, nbtPlace{get: items[index], set: func(t nbt.Tag) { items[index] = t }})
		}
		return out
	}
	if elements, kind, isArray := arrayElements(parent.get); isArray {
		if len(elements) == 0 {
			narrowed, ok := arrayNarrow(kind, preferred())
			if !ok {
				return out
			}
			if tag, ok := arrayOfKind(kind, []nbt.Tag{narrowed}); ok {
				parent.replace(tag)
			}
			return append(out, nbtPlace{get: narrowed, set: func(t nbt.Tag) {
				next, ok := arrayNarrow(kind, t)
				if !ok {
					return
				}
				if tag, ok := arrayOfKind(kind, []nbt.Tag{next}); ok {
					parent.replace(tag)
				}
			}})
		}
		for i := range elements {
			index := i
			out = append(out, nbtPlace{get: elements[index], set: arrayElementSetter(parent, kind, elements, index)})
		}
	}
	return out
}

func (allElementsNode) found(parent nbtPlace, out []nbtPlace) []nbtPlace {
	if list, ok := parent.get.(nbt.List); ok {
		items := list.Items
		for i := range items {
			index := i
			out = append(out, nbtPlace{get: items[index], set: func(t nbt.Tag) { items[index] = t }})
		}
		return out
	}
	if elements, kind, isArray := arrayElements(parent.get); isArray {
		for i := range elements {
			index := i
			out = append(out, nbtPlace{get: elements[index], set: arrayElementSetter(parent, kind, elements, index)})
		}
	}
	return out
}

func (allElementsNode) preferredParent() nbt.Tag { return nbt.List{} }

func (allElementsNode) setTagAt(parent nbtPlace, value func() nbt.Tag) int {
	if list, ok := parent.get.(nbt.List); ok {
		if len(list.Items) == 0 {
			insertListTag(&list, 0, value())
			parent.replace(list)
			return 1
		}
		v := value()
		changed := len(list.Items)
		for _, element := range list.Items {
			if nbt.Equal(element, v) {
				changed--
			}
		}
		if changed == 0 {
			return 0
		}
		list.Items[0] = v
		for i := 1; i < len(list.Items); i++ {
			list.Items[i] = value()
		}
		list.Elem = v.Type()
		parent.replace(list)
		return changed
	}
	if elements, kind, isArray := arrayElements(parent.get); isArray {
		if len(elements) == 0 {
			if narrowed, ok := arrayNarrow(kind, value()); ok {
				if tag, ok := arrayOfKind(kind, []nbt.Tag{narrowed}); ok {
					parent.replace(tag)
				}
			}
			return 1
		}
		v := value()
		changed := len(elements)
		for _, element := range elements {
			if nbt.Equal(element, v) {
				changed--
			}
		}
		if changed == 0 {
			return 0
		}
		narrowed, ok := arrayNarrow(kind, v)
		if !ok {
			return 0
		}
		replaced := make([]nbt.Tag, len(elements))
		for i := range replaced {
			replaced[i] = narrowed
		}
		if tag, ok := arrayOfKind(kind, replaced); ok {
			parent.replace(tag)
			return changed
		}
	}
	return 0
}

func (allElementsNode) removeAt(parent nbtPlace) int {
	if list, ok := parent.get.(nbt.List); ok {
		if len(list.Items) == 0 {
			return 0
		}
		removed := len(list.Items)
		list.Items, list.Elem = nil, nbt.TypeEnd
		parent.replace(list)
		return removed
	}
	if elements, kind, isArray := arrayElements(parent.get); isArray && len(elements) > 0 {
		if tag, ok := arrayOfKind(kind, nil); ok {
			parent.replace(tag)
			return len(elements)
		}
	}
	return 0
}

type matchElementNode struct{ pattern nbt.CompoundTag }

func (n matchElementNode) getTag(tag nbt.Tag, results []nbt.Tag) []nbt.Tag {
	elements, ok := collectionElements(tag)
	if !ok {
		return results
	}
	for _, element := range elements {
		if tagsMatchPattern(n.pattern, element) {
			results = append(results, element)
		}
	}
	return results
}

func (n matchElementNode) places(parent nbtPlace, preferred func() nbt.Tag, out []nbtPlace) []nbtPlace {
	found := n.found(parent, out)
	if len(found) > len(out) {
		return found
	}
	list, ok := parent.get.(nbt.List)
	if !ok {
		return out
	}
	created := nbt.OrderedCopy(n.pattern)
	index := len(list.Items)
	insertListTag(&list, index, created)
	parent.replace(list)
	return append(out, nbtPlace{get: created, set: func(t nbt.Tag) {
		list.Items[index] = t
		parent.replace(list)
	}})
}

func (n matchElementNode) found(parent nbtPlace, out []nbtPlace) []nbtPlace {
	list, ok := parent.get.(nbt.List)
	if !ok {
		return out
	}
	items := list.Items
	for i := range items {
		index := i
		if !tagsMatchPattern(n.pattern, items[index]) {
			continue
		}
		out = append(out, nbtPlace{get: items[index], set: func(t nbt.Tag) { items[index] = t }})
	}
	return out
}

func (matchElementNode) preferredParent() nbt.Tag { return nbt.List{} }

func (n matchElementNode) setTagAt(parent nbtPlace, value func() nbt.Tag) int {
	list, ok := parent.get.(nbt.List)
	if !ok {
		return 0
	}
	if len(list.Items) == 0 {
		insertListTag(&list, 0, value())
		parent.replace(list)
		return 1
	}
	changed := 0
	for i, element := range list.Items {
		if !tagsMatchPattern(n.pattern, element) {
			continue
		}
		next := value()
		if nbt.Equal(element, next) {
			continue
		}
		list.Items[i] = next
		changed++
	}
	if changed > 0 {
		parent.replace(list)
	}
	return changed
}

func (n matchElementNode) removeAt(parent nbtPlace) int {
	list, ok := parent.get.(nbt.List)
	if !ok {
		return 0
	}
	removed := 0
	for i, v := range slices.Backward(list.Items) {
		if !tagsMatchPattern(n.pattern, v) {
			continue
		}
		list.Items = slices.Delete(list.Items, i, i+1)
		removed++
	}
	if removed > 0 {
		parent.replace(list)
	}
	return removed
}

type matchObjectNode struct {
	name    string
	pattern nbt.CompoundTag
}

func (n matchObjectNode) getTag(tag nbt.Tag, results []nbt.Tag) []nbt.Tag {
	c, ok := tag.(nbt.CompoundTag)
	if !ok {
		return results
	}
	if child, ok := c.Entries()[n.name]; ok && tagsMatchPattern(n.pattern, child) {
		return append(results, child)
	}
	return results
}

func (n matchObjectNode) places(parent nbtPlace, preferred func() nbt.Tag, out []nbtPlace) []nbtPlace {
	c, ok := parent.get.(nbt.CompoundTag)
	if !ok {
		return out
	}
	child, ok := c.Entries()[n.name]
	if !ok {
		child = nbt.OrderedCopy(n.pattern)
		c.Set(n.name, child)
	} else if !tagsMatchPattern(n.pattern, child) {
		return out
	}
	return append(out, nbtPlace{get: child, set: func(t nbt.Tag) { c.Set(n.name, t) }})
}

func (n matchObjectNode) found(parent nbtPlace, out []nbtPlace) []nbtPlace {
	c, ok := parent.get.(nbt.CompoundTag)
	if !ok {
		return out
	}
	if child, ok := c.Entries()[n.name]; ok && tagsMatchPattern(n.pattern, child) {
		out = append(out, nbtPlace{get: child, set: func(t nbt.Tag) { c.Set(n.name, t) }})
	}
	return out
}

func (matchObjectNode) preferredParent() nbt.Tag { return &nbt.OrderedCompound{} }

func (n matchObjectNode) setTagAt(parent nbtPlace, value func() nbt.Tag) int {
	c, ok := parent.get.(nbt.CompoundTag)
	if !ok {
		return 0
	}
	if child, ok := c.Entries()[n.name]; ok && tagsMatchPattern(n.pattern, child) {
		next := value()
		if nbt.Equal(child, next) {
			return 0
		}
		c.Set(n.name, next)
		return 1
	}
	return 0
}

func (n matchObjectNode) removeAt(parent nbtPlace) int {
	c, ok := parent.get.(nbt.CompoundTag)
	if !ok {
		return 0
	}
	if child, ok := c.Entries()[n.name]; ok && tagsMatchPattern(n.pattern, child) {
		c.Delete(n.name)
		return 1
	}
	return 0
}

type matchRootObjectNode struct{ pattern nbt.CompoundTag }

func (n matchRootObjectNode) getTag(tag nbt.Tag, results []nbt.Tag) []nbt.Tag {
	if tagsMatchPattern(n.pattern, tag) {
		return append(results, tag)
	}
	return results
}

func (n matchRootObjectNode) places(parent nbtPlace, preferred func() nbt.Tag, out []nbtPlace) []nbtPlace {
	return n.found(parent, out)
}

func (n matchRootObjectNode) found(parent nbtPlace, out []nbtPlace) []nbtPlace {
	if tagsMatchPattern(n.pattern, parent.get) {
		out = append(out, parent)
	}
	return out
}

func (matchRootObjectNode) preferredParent() nbt.Tag { return &nbt.OrderedCompound{} }

func (matchRootObjectNode) setTagAt(nbtPlace, func() nbt.Tag) int { return 0 }

func (matchRootObjectNode) removeAt(nbtPlace) int { return 0 }
