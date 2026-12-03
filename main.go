// temple-sbx boots a host directory as a microVM and runs a command inside it.
//
// Usage: temple-sbx [rootfs-dir] [command] [args...]
// Defaults to ./rootfs_fedora and /bin/sh.
//
// The VM setup lives in internal/krun/krun.go (krun.Run).
package main

import (
	"log"
	"os"
	"path/filepath"

	"github.com/giuliog97/temple-sbx/internal/krun"
)

func main() {
	log.SetFlags(0)
	log.SetPrefix("[temple-sbx] ")

	rootfs := "./rootfs_fedora"
	args := []string{"/bin/sh"}
	if len(os.Args) > 1 {
		rootfs = os.Args[1]
	}
	if len(os.Args) > 2 {
		args = os.Args[2:]
	}

	rootfs, err := filepath.Abs(rootfs)
	if err != nil {
		log.Fatalf("Invalid rootfs path: %v", err)
	}

	log.Printf("Booting %s, running %v (2 vCPUs, 1024 MiB)", rootfs, args)

	err = krun.Run(krun.Config{
		RootfsDir: rootfs,
		Args:      args,
		VCPUs:     2,
		RAMMiB:    1024,
	})

	if err != nil {
		log.Fatalf("Failed to start VM: %v", err)
	}
}
