package command

var Me = Command{
	Name:  "me",
	Level: 0,
	Build: meNode,
	Run:   runMe,
}

func meNode() *Node {
	return &Node{
		Type: NodeLiteral,
		Name: "me",
		Children: []*Node{
			{
				Type:       NodeArgument,
				Name:       "action",
				Executable: true,
				Parser:     ParserMessage,
				Greedy:     true,
			},
		},
	}
}

func runMe(src Source, input string, args []string) (int32, error) {
	action, ok := greedyArgument(input, "me")
	if !ok {
		return 1, nil
	}
	src.BroadcastMe(src.ChatArgument("action"), resolveChatMessage(src, action))
	return 1, nil
}
