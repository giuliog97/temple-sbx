// temple-sbx boots an Ubuntu container image as a libkrun microVM and runs a shell in it.
package main

import (
	"log"

	"github.com/giuliog97/temple-sbx/internal/image"
	"github.com/giuliog97/temple-sbx/internal/krun"
)

const ref = "docker.io/library/ubuntu:24.04"

func main() {
	log.SetFlags(0)
	log.SetPrefix("[temple-sbx] ")

	b, err := image.Pull(ref)
	if err != nil {
		log.Fatalf("Failed to prepare image: %v", err)
	}

	cfg := krun.Config{
		RootfsDir: b.Rootfs,
		Args:      []string{"/bin/bash"},
		Env:       b.Env,
		VCPUs:     2,
		RAMMiB:    1024,
	}

	log.Printf("Booting (%d vCPUs, %d MiB)...", cfg.VCPUs, cfg.RAMMiB)

	if err := krun.Run(cfg); err != nil {
		log.Fatalf("Failed to start VM: %v", err)
	}
}
