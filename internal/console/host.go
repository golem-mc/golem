package console

import "github.com/golem-mc/golem/internal/protocol"

type ConsoleHost interface {
	RunLine(line string) []protocol.Text

	Suggest(text string) (start int, matches []string)

	Stop()
}
