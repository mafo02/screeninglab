package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"screeninglab/lab-operator/internal/tui"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	var help strings.Builder
	config, err := tui.ParseConfig(args, &help)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(os.Stdout, help.String())
		return nil
	}
	if err != nil {
		return err
	}
	program := tea.NewProgram(tui.NewModel(config))
	_, err = program.Run()
	return err
}
