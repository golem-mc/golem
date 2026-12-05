package command

import "sync"

type Command struct {
	Name  string
	Level int
	Build func() *Node
	// Run answers the command's return value, what an /execute store writes;
	// a refused or failed run answers 0.
	Run func(src Source, input string, args []string) (int32, error)
}

func resultOf(value int32, err error) (int32, error) {
	if err != nil {
		return 0, err
	}
	return value, nil
}

var registered []Command

func init() {
	registered = []Command{
		Advancement,
		Attribute,
		Execute,
		Bossbar,
		Clear,
		Clone,
		Compute,
		Damage,
		Data,
		DataPackCommand,
		DebugCommand,
		Defaultgamemode,
		Dialog,
		Difficulty,
		Effect,
		Me,
		Enchant,
		Experience,
		Xp,
		Fill,
		FillBiome,
		Forceload,
		FunctionCommand,
		Gamemode,
		Gamerule,
		Give,
		Item,
		Kick,
		Kill,
		List,
		Locate,
		Loot,
		Msg,
		Tell,
		W,
		Swing,
		Particle,
		Place,
		PlaySound,
		PostEffect,
		Random,
		Reload,
		Recipe,
		FetchProfile,
		Return,
		Ride,
		Rotate,
		Say,
		ScheduleCommand,
		ScoreboardCommand,
		Seed,
		Version,
		Setblock,
		Spawnpoint,
		Setworldspawn,
		Spectate,
		Spreadplayers,
		Stopsound,
		Stopwatch,
		Summon,
		Tag,
		TeamCommand,
		TeamMsg,
		Tm,
		Teleport,
		Tp,
		Tellraw,
		Test,
		Tick,
		Time,
		Title,
		Trigger,
		Waypoint,
		Weather,
		Worldborder,
		BanIP,
		BanList,
		Ban,
		Deop,
		Op,
		Pardon,
		PardonIP,
		JfrCommand,
		PerfCommand,
		SaveAll,
		SaveOff,
		SaveOn,
		SetIdleTimeout,
		Stop,
		Transfer,
		Whitelist,
		Tps,
		Mspt,
		Metrics,
	}
}

func Lookup(name string) (Command, bool) {
	byName.once.Do(func() {
		byName.index = make(map[string]int, len(registered))
		for i, cmd := range registered {
			if _, dup := byName.index[cmd.Name]; !dup {
				byName.index[cmd.Name] = i
			}
		}
	})
	if i, ok := byName.index[name]; ok {
		return registered[i], true
	}
	return Command{}, false
}

var byName struct {
	once  sync.Once
	index map[string]int
}

func ForLevel(level int) *Node {
	if level < 0 || level >= len(levelTrees) {
		return buildForLevel(level)
	}
	cached := &levelTrees[level]
	cached.once.Do(func() { cached.tree = buildForLevel(level) })
	return cached.tree
}

var levelTrees [PermLevelOwners + 1]struct {
	once sync.Once
	tree *Node
}

func buildForLevel(level int) *Node {
	root := &Node{Type: NodeRoot}
	for _, cmd := range registered {
		if cmd.Level > level {
			continue
		}
		root.Children = append(root.Children, pruneNodes(cmd.Build(), level))
	}
	for _, child := range root.Children {
		if child.RedirectName != "" {
			child.Redirect = FindLiteralChild(root, child.RedirectName)
		}
		wireRedirectRoot(child, root)
	}
	indexLiterals(root)
	return root
}

func pruneNodes(node *Node, level int) *Node {
	if node.Required > level {
		return nil
	}
	if len(node.Children) == 0 {
		return node
	}
	children := node.Children[:0]
	for _, child := range node.Children {
		if pruned := pruneNodes(child, level); pruned != nil {
			children = append(children, pruned)
		}
	}
	node.Children = children
	return node
}

func wireRedirectRoot(node *Node, root *Node) {
	if node.RedirectRoot {
		node.Redirect = root
	}
	for _, child := range node.Children {
		wireRedirectRoot(child, root)
	}
}
