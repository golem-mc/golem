package inventory

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
)

func namedDirt(t *testing.T, name string, count int32) protocol.ItemStack {
	t.Helper()
	stack := protocol.ItemStack{ItemID: itemID(t, "minecraft:dirt"), Count: count}
	text := protocol.Text{Text: name}
	stack.CustomName = &text
	return stack
}

func anvilCollectView(t *testing.T) View {
	t.Helper()
	base := protocol.ItemStack{ItemID: itemID(t, "minecraft:dirt"), Count: 5}
	return View{
		Kind:      KindAnvil,
		Menu:      []protocol.ItemStack{base, {}, namedDirt(t, "Bar", 5)},
		AnvilName: "Bar",
	}
}

func TestAnAnvilCollectTakesTheWholeResultOrNothing(t *testing.T) {
	t.Run("no room for the whole result", func(t *testing.T) {
		view := anvilCollectView(t)
		inv := &player.Inventory{}
		session := &Session{Carried: namedDirt(t, "Bar", 63)}
		var outcome Outcome

		session.Click(view, inv, protocol.ClickModeCollect, 0, 3, false, 10, &outcome)

		want := namedDirt(t, "Bar", 63)
		if got := session.Carried; !got.Equal(want) {
			t.Errorf("cursor = %+v, want the sixty-three left unjoined", got)
		}
		base := protocol.ItemStack{ItemID: itemID(t, "minecraft:dirt"), Count: 5}
		if got := view.Menu[0]; !got.Equal(base) {
			t.Errorf("the first input = %+v, want the five dirt untouched", got)
		}
		if got := view.Menu[AnvilResultSlot]; !got.Equal(namedDirt(t, "Bar", 5)) {
			t.Errorf("the result = %+v, want the whole result left", got)
		}
		if outcome.AnvilTaken {
			t.Error("the refused gather spent the anvil")
		}
	})

	t.Run("room for the whole result", func(t *testing.T) {
		view := anvilCollectView(t)
		inv := &player.Inventory{}
		session := &Session{Carried: namedDirt(t, "Bar", 58)}
		var outcome Outcome

		session.Click(view, inv, protocol.ClickModeCollect, 0, 3, false, 10, &outcome)

		want := namedDirt(t, "Bar", 63)
		if got := session.Carried; !got.Equal(want) {
			t.Errorf("cursor = %+v, want the whole result joined onto it", got)
		}
		if got := view.Menu[0]; !got.Empty() {
			t.Errorf("the first input = %+v, want the take to empty it", got)
		}
		if !outcome.AnvilTaken {
			t.Error("the gather did not spend the anvil")
		}
	})
}
