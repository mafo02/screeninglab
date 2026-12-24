package main

import (
	"errors"
	"fmt"
	"os"
	"screeninglab/go-screening-node/internal/benchmark"
)

func main() {
	if err := benchmark.Main(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		var classified *benchmark.ExitError
		if errors.As(err, &classified) {
			os.Exit(classified.Code)
		}
		os.Exit(2)
	}
}
