package command

import (
	"log/slog"
	"runtime/debug"
)

func RunSafe(cmd Command, src Source, input string, args []string) (err error) {
	defer recoverCommand(src, input, &err)
	return cmd.Run(src, input, args)
}

func ExecSafe(cmd Command, src Source, input string, args []string) (result int32, err error) {
	defer recoverCommand(src, input, &err)
	return cmd.Exec(src, input, args)
}

func recoverCommand(src Source, input string, err *error) {
	p := recover()
	if p == nil {
		return
	}
	slog.Error("command panicked", "input", input, "panic", p, "stack", string(debug.Stack()))
	*err = refuse(src, "command.failed")
}
