package command

import (
	"strconv"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
)

var Tps = Command{
	Name:  "tps",
	Level: PermLevelModerators,
	Build: func() *Node {
		return &Node{Type: NodeLiteral, Name: "tps", Executable: true, Required: PermLevelModerators}
	},
	Run: runTps,
}

func runTps(src Source, input string, args []string) (int32, error) {
	m := src.Metrics()
	values := protocol.Text{}
	for i, w := range []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute} {
		if i > 0 {
			values.Extra = append(values.Extra, protocol.Text{Text: ", "})
		}
		values.Extra = append(values.Extra, tpsText(m.TPS(w)))
	}
	return resultOf(1, src.Message(protocol.Text{Extra: []protocol.Text{
		{Text: "TPS from last 1m, 5m, 15m: ", Color: "gold"},
		values,
	}}))
}

func tpsText(tps float64) protocol.Text {
	color := "red"
	switch {
	case tps > 18:
		color = "green"
	case tps > 16:
		color = "yellow"
	}
	return protocol.Text{Text: strconv.FormatFloat(tps, 'f', 1, 64), Color: color}
}
