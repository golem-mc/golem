package player

import (
	"slices"
	"testing"
)

func TestSetTagsDropsDuplicates(t *testing.T) {
	t.Parallel()
	var p Player
	p.SetTags([]string{"a", "a", "b", "a"})
	if got := p.Tags(); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("SetTags kept %v, want a and b", got)
	}
}
