package registry

var gameEventsByName = func() map[string]GameEvent {
	ids := make(map[string]GameEvent, GameEventCount-1)
	for id := 1; id < GameEventCount; id++ {
		ids[gameEventNames[id]] = GameEvent(id)
	}
	return ids
}()

// GameEventByName resolves a qualified registry key at a serialization boundary, or returns GameEventNone.
func GameEventByName(name string) GameEvent { return gameEventsByName[name] }

// Name returns the event's registry key, or empty for an unregistered event.
func (e GameEvent) Name() string {
	if int(e) >= len(gameEventNames) {
		return ""
	}
	return gameEventNames[e]
}

// GameEventTagID indexes a game event tag, with built-in IDs stable across reloads.
type GameEventTagID uint16

var baseGameEventTagNames = builtinTagNames("minecraft:game_event")

func gameEventTagIDs(builtin []BuiltinTaggedRegistry) map[string][]int32 {
	raw := builtinTagIDs(builtin, "minecraft:game_event")
	out := make(map[string][]int32, len(raw))
	for name, ids := range raw {
		shifted := make([]int32, len(ids))
		for i, id := range ids {
			shifted[i] = id + 1
		}
		out[name] = shifted
	}
	return out
}

// GameEventTagOf returns the ID of a game event tag or an ID with no members for an unknown name.
func GameEventTagOf(tag string) GameEventTagID { return tagsNow.Load().gameEventTable.id(tag) }

// InTag reports whether the game event belongs to the tag.
func (e GameEvent) InTag(tag GameEventTagID) bool {
	return tagsNow.Load().gameEventTable.InTag(e, tag)
}

// Typed IDs of the built-in game event tags.
var (
	GameEventTagIDAllayCanListen           = mustGameEventTag("minecraft:allay_can_listen")
	GameEventTagIDIgnoreVibrationsSneaking = mustGameEventTag("minecraft:ignore_vibrations_sneaking")
	GameEventTagIDShriekerCanListen        = mustGameEventTag("minecraft:shrieker_can_listen")
	GameEventTagIDVibrations               = mustGameEventTag("minecraft:vibrations")
	GameEventTagIDWardenCanListen          = mustGameEventTag("minecraft:warden_can_listen")
)

func mustGameEventTag(tag string) GameEventTagID {
	id := GameEventTagOf(tag)
	if id == unknownTag {
		panic("registry: unknown game event tag " + tag)
	}
	return id
}
