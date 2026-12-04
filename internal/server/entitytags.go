package server

import (
	"log/slog"
	"slices"

	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func tagsOfTag(compound nbt.Compound) []string {
	list, ok := nbt.Get[nbt.List](compound, "Tags")
	if !ok || list.Elem != nbt.TypeString {
		return nil
	}
	if len(list.Items) > player.TagCap {
		return nil
	}
	var tags []string
	for _, item := range list.Items {
		s, ok := item.(nbt.String)
		if !ok {
			continue
		}
		if tag := string(s); !slices.Contains(tags, tag) {
			tags = append(tags, tag)
		}
	}
	return tags
}

func putTags(tag nbt.CompoundTag, tags []string) {
	if len(tags) == 0 {
		return
	}
	items := make([]nbt.Tag, len(tags))
	for i, t := range tags {
		items[i] = nbt.String(t)
	}
	tag.Set("Tags", nbt.List{Elem: nbt.TypeString, Items: items})
}

type tagTeam struct {
	identity uuid.UUID
	tag      nbt.Compound
}

// Broadcast with no entity lock held.
func (s *Server) joinTagTeam(t tagTeam) {
	if team, joined := command.JoinTagTeam(s.scoreboard, t.identity, t.tag); team != "" && !joined {
		slog.Warn("unable to add entity to team (that team probably doesn't exist)", "team", team, "uuid", t.identity)
	}
}

func (r *wakeResult) collectTeams(compound nbt.Compound, known map[uuid.UUID]bool) {
	r.collectTeam(compound)
	list, _ := nbt.Get[nbt.List](compound, "Passengers")
	for _, item := range list.Items {
		if c, ok := nbt.CompoundView(item); ok {
			if identity, ok := entityUUIDOfTag(c); !ok || !known[identity] {
				r.collectTeams(c, known)
			}
		}
	}
}

func (r *wakeResult) collectTeam(compound nbt.Compound) {
	if team, ok := compound["Team"]; ok {
		if identity, ok := entityUUIDOfTag(compound); ok {
			r.teams = append(r.teams, tagTeam{identity: identity, tag: nbt.Compound{"Team": team}})
		}
	}
}

func withoutTeam(compound nbt.CompoundTag) nbt.CompoundTag {
	compound.Delete("Team")
	if id, ok := nbt.Get[nbt.String](compound.Entries(), "id"); ok {
		compound.Set("id", nbt.String(registry.Qualify(string(id))))
	}
	list, _ := nbt.Get[nbt.List](compound.Entries(), "Passengers")
	for _, item := range list.Items {
		if c, ok := item.(nbt.CompoundTag); ok {
			withoutTeam(c)
		}
	}
	return compound
}

func rejectsEntityTags(q *command.EntityQuery, tags nbt.StringSet) bool {
	return q.RejectsTags(tags.Len(), tags.Contains)
}
