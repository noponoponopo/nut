package main

import (
	"os"

	"github.com/noponoponopo/nut/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}
