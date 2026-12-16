// temple-sbx runs AI agents in libkrun microVMs.
package main

import (
	"log"
	"os"

	"github.com/giuliog97/temple-sbx/internal/cli"
)

func main() {
	log.SetFlags(0)
	log.SetPrefix("[temple-sbx] ")

	if err := cli.Execute(); err != nil {
		os.Exit(1)
	}
}
