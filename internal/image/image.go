// Package image pulls container images and extracts their root filesystems.
package image

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/google/go-containerregistry/pkg/crane"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
)

// Bundle is an unpacked container image.
type Bundle struct {
	Rootfs string
	Env    []string // env vars, format "KEY=value"
}

// Pull resolves ref, unpacks it into the cache (on first use) and returns its bundle.
func Pull(ref string) (Bundle, error) {
	p := &v1.Platform{
		OS:           "linux",
		Architecture: runtime.GOARCH,
	}

	log.Printf("Resolving %s...", ref)
	img, err := crane.Pull(ref, crane.WithPlatform(p))
	if err != nil {
		return Bundle{}, err
	}

	cfg, err := img.ConfigFile()
	if err != nil {
		return Bundle{}, err
	}

	rootfs, err := cachePath(img)
	if err != nil {
		return Bundle{}, err
	}

	b := Bundle{
		Rootfs: rootfs,
		Env:    cfg.Config.Env,
	}

	if _, err := os.Stat(rootfs); err == nil {
		log.Printf("Using cached %s", rootfs)
		return b, nil
	}

	if err := extract(img, rootfs); err != nil {
		return Bundle{}, err
	}

	return b, nil
}

// cachePath returns the path to the cached rootfs for a given image, from the image's digest and located in the user's cache directory.
func cachePath(img v1.Image) (string, error) {
	digest, err := img.Digest()
	if err != nil {
		return "", err
	}

	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}

	const cacheSubdir = "temple-sbx/images"
	imgName := digest.Algorithm + "-" + digest.Hex // sha256-...
	return filepath.Join(cache, cacheSubdir, imgName, "rootfs"), nil
}

// extract extracts the rootfs from a container image and saves it to the given directory; then calls tar to extract the filesystem.
func extract(img v1.Image, dst string) error {
	tmp := dst + ".tmp"
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}

	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return err
	}

	r := mutate.Extract(img)
	defer r.Close()

	tar := exec.Command("tar", "-xf", "-", "-C", tmp)
	tar.Stdin = r
	tar.Stderr = os.Stderr
	log.Printf("Pulling to %s...", dst)
	if err := tar.Run(); err != nil {
		return err
	}

	return os.Rename(tmp, dst)
}
