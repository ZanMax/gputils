package main

import (
	"fmt"
	"os"

	"github.com/maxzanoga/gputils/cmd/gputils/cmd"
)

func main() {
	if err := cmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
