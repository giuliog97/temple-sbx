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

func Pull(ref string) (string, error) {
	p := &v1.Platform{
		OS:           "linux",
		Architecture: runtime.GOARCH,
	}

	log.Printf("Resolving %s...", ref)
	img, err := crane.Pull(ref, crane.WithPlatform(p))
	if err != nil {
		return "", err
	}

	rootfs, err := cachePath(img)
	if err != nil {
		return "", err
	}

	if _, err := os.Stat(rootfs); err == nil {
		log.Printf("Using cached %s", rootfs)
		return rootfs, nil
	}

	return rootfs, extract(img, rootfs)
}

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
