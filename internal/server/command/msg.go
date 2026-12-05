package command

import (
	"strings"
)

var Msg = Command{
	Name:   "msg",
	Level:  0,
	Build:  msgNode,
	Run:    discardResult(runMsg),
	Result: runMsg,
}

var (
	Tell = Command{
		Name:  "tell",
		Level: 0,
		Build: tellNode,
	}
	W = Command{
		Name:  "w",
		Level: 0,
		Build: wNode,
	}
)

func msgNode() *Node {
	return &Node{
		Type: NodeLiteral,
		Name: "msg",
		Children: []*Node{
			entityArg("targets", &EntityArg{PlayersOnly: true}, []*Node{
				{
					Type:       NodeArgument,
					Name:       "message",
					Executable: true,
					Parser:     ParserMessage,
					Greedy:     true,
				},
			}...),
		},
	}
}

func tellNode() *Node {
	return &Node{
		Type:         NodeLiteral,
		Name:         "tell",
		RedirectName: "msg",
	}
}

func wNode() *Node {
	return &Node{
		Type:         NodeLiteral,
		Name:         "w",
		RedirectName: "msg",
	}
}

func runMsg(src Source, input string, args []string) (int32, error) {
	if len(args) < 2 {
		src.Debug("incomplete msg command")
		return 0, nil
	}
	word, _ := splitTargets(input, args)
	targets, err := resolvePlayers(src, word)
	if err != nil {
		return 0, err
	}
	tokens := Tokenize(input)
	span, _ := selectorScan(args)
	if len(tokens) < 2+span {
		src.Debug("incomplete msg command")
		return 0, nil
	}
	message := input[tokens[span].Start+len(tokens[span].Text)+1:]
	resolved := resolveChatMessage(src, message)
	from := src.DisplayName()
	argument := src.ChatArgument("message")

	for _, target := range targets {
		src.OutgoingMessage(from, argument, target.DisplayName(), resolved)
		target.IncomingMessage(from, argument, resolved)
	}
	return int32(len(targets)), nil
}

func greedyArgument(input string, fixed ...string) (string, bool) {
	for _, word := range fixed {
		space := strings.IndexByte(input, ' ')
		if space < 0 || input[:space] != word {
			return "", false
		}
		input = input[space+1:]
	}
	if input == "" {
		return "", false
	}
	return input, true
}
