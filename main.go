// temple-sbx boots a Fedora container image as a microVM and runs /bin/sh in it.
//
// Image pull and cache: internal/image. VM setup: internal/krun.
package main

import (
	"log"

	"github.com/giuliog97/temple-sbx/internal/image"
	"github.com/giuliog97/temple-sbx/internal/krun"
)

const ref = "registry.fedoraproject.org/fedora:latest"

func main() {
	log.SetFlags(0)
	log.SetPrefix("[temple-sbx] ")

	rootfs, err := image.Pull(ref)
	if err != nil {
		log.Fatalf("Failed to prepare image: %v", err)
	}

	cfg := krun.Config{
		RootfsDir: rootfs,
		Args:      []string{"/bin/sh"},
		VCPUs:     2,
		RAMMiB:    1024}

	log.Printf("Booting (%d vCPUs, %d MiB)...", cfg.VCPUs, cfg.RAMMiB)

	if err := krun.Run(cfg); err != nil {
		log.Fatalf("Failed to start VM: %v", err)
	}

}
