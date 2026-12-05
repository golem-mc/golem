package command

var Say = Command{
	Name:  "say",
	Level: PermLevelGamemasters,
	Build: sayNode,
	Run:   runSay,
}

func sayNode() *Node {
	return &Node{
		Type:     NodeLiteral,
		Name:     "say",
		Required: PermLevelGamemasters,
		Children: []*Node{
			{
				Type:       NodeArgument,
				Name:       "message",
				Executable: true,
				Parser:     ParserMessage,
				Greedy:     true,
			},
		},
	}
}

func runSay(src Source, input string, args []string) error {
	message, ok := greedyArgument(input, "say")
	if !ok {
		src.Debug("incomplete say command")
		return nil
	}
	src.Debug("say", "message", message)
	src.BroadcastSay(src.ChatArgument("message"), resolveChatMessage(src, message))
	return nil
}
