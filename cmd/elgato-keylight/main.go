package main

import (
	"os"

	"github.com/skyrex23/elgato-keylight/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
