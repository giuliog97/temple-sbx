// Package krun assembles and boots a microVM with libkrun.
//
// Run follows the steps in deps/libkrun/docs/vm-lifecycle.md.
// If the guest powers off, libkrun exits the whole process.
//
// API reference: deps/libkrun/include/libkrun.h, libkrun_init.h.
package krun

/*
#cgo CFLAGS: -I${SRCDIR}/../../deps/libkrun/include
#cgo pkg-config: libkrun
#cgo LDFLAGS: -lkrun_init

#include <stdlib.h>
#include <libkrun.h>
#include <libkrun_init.h>
*/
import "C"

import "fmt"

// Config describes the VM to boot and the command to run inside it.
type Config struct {
	RootfsDir string   // host directory that becomes the guest's "/"
	Args      []string // program (and its arguments) to run inside the guest
	VCPUs     uint8
	RAMMiB    uint32
}

// Run builds and boots the VM. It only returns if setup fails.
func Run(cfg Config) error {
	payload, err := loadPayload()
	if err != nil {
		return err
	}

	overlay, err := setupInit(cfg.Args, payload)
	if err != nil {
		return err
	}

	devices, err := newDevices(cfg.RootfsDir, overlay)
	if err != nil {
		return err
	}

	vmm, err := buildVMM(cfg, payload, devices)
	if err != nil {
		return err
	}

	C.krun_vmm_run(vmm)
	return nil
}

// loadPayload loads the guest kernel bundled in libkrunfw.
func loadPayload() (C.KrunPayload, error) {
	var e C.KrunError
	payload := C.krun_payload_load_krunfw(&e)
	if payload == nil {
		return nil, vmmErr("load kernel", 0, e)
	}
	return payload, nil
}

// setupInit injects krun-init (running args) into a new overlay and the payload's cmdline.
func setupInit(args []string, payload C.KrunPayload) (C.KrunFsOverlay, error) {
	var ie C.KrunInitError
	b := C.krun_init_config_builder()
	for _, a := range args {
		C.krun_init_builder_arg(&b, str(a))
	}
	C.krun_init_builder_workdir(&b, str("/"))
	initConfig := C.krun_init_builder_build(&b)

	overlay := C.krun_fs_overlay_new()
	if r := C.krun_init_config_apply(initConfig, overlay, payload, &ie); r != C.KRUN_RESULT_SUCCESS {
		return nil, initErr("apply init config", r, ie)
	}

	return overlay, nil
}

// newConsole wires the guest console to the host's stdin, stdout and stderr.
func newConsole() (C.KrunConsoleDevice, error) {
	const stdin, stdout, stderr = 0, 1, 2
	var e C.KrunError

	b := C.krun_console_device_builder()
	if r := C.krun_console_builder_add_default_console(b, stdin, stdout, stderr, &e); r != C.KRUN_RESULT_SUCCESS {
		return nil, vmmErr("configure console", r, e)
	}

	console := C.krun_console_builder_build(b, &e)
	if console == nil {
		return nil, vmmErr("create console", 0, e)
	}

	return console, nil
}

// newDevices creates the virtio devices for the VM: console, rootfs, rng and balloon.
func newDevices(rootfsDir string, overlay C.KrunFsOverlay) (C.KrunMmioDeviceManager, error) {
	var e C.KrunError
	rootfs := C.krun_fs_device_new(str("/dev/root"), str(rootfsDir), &e)
	if rootfs == nil {
		return nil, vmmErr("create rootfs device", 0, e)
	}
	C.krun_fs_device_set_overlay(rootfs, overlay)

	console, err := newConsole()
	if err != nil {
		return nil, err
	}

	rng := C.krun_rng_device_new(&e)
	if rng == nil {
		return nil, vmmErr("create rng device", 0, e)
	}

	balloon := C.krun_balloon_device_new(&e)
	if balloon == nil {
		return nil, vmmErr("create balloon device", 0, e)
	}

	devices := C.krun_mmio_device_manager_new()
	for _, d := range []C.KrunAttachDevice{
		C.KrunAttachDevice(console),
		C.KrunAttachDevice(rootfs),
		C.KrunAttachDevice(rng),
		C.KrunAttachDevice(balloon),
	} {
		C.krun_mmio_device_manager_add(devices, d)
	}

	return devices, nil
}

// buildVMM assembles the VM. Building it puts the host terminal in raw mode.
func buildVMM(cfg Config, payload C.KrunPayload, devices C.KrunMmioDeviceManager) (C.KrunVmm, error) {
	var e C.KrunError
	b := C.krun_vmm_builder_new()
	if r := C.krun_vmm_builder_vcpus(&b, C.uint8_t(cfg.VCPUs), &e); r != C.KRUN_RESULT_SUCCESS {
		return nil, vmmErr("set vCPUs", r, e)
	}
	if r := C.krun_vmm_builder_ram_mib(&b, C.uint32_t(cfg.RAMMiB), &e); r != C.KRUN_RESULT_SUCCESS {
		return nil, vmmErr("set RAM", r, e)
	}
	C.krun_vmm_builder_payload(&b, payload)
	C.krun_vmm_builder_devices(&b, C.KrunDeviceManager(devices))

	vmm := C.krun_vmm_builder_build(&b, &e)
	if vmm == nil {
		return nil, vmmErr("build VM", 0, e)
	}

	return vmm, nil
}

// str converts a Go string to a KrunStr (never freed; libkrun copies it).
func str(s string) C.KrunStr {
	return C.KrunStr{data: C.CString(s), len: C.size_t(len(s))}
}

// vmmErr turns a failed libkrun call into a Go error and destroys e.
func vmmErr(step string, r C.KrunResult, e C.KrunError) error {
	if e != nil {
		r = C.KrunResult(C.krun_error_result(e))
		C.krun_error_destroy(e)
	}
	if r == C.KRUN_RESULT_SUCCESS {
		return fmt.Errorf("%s: unknown libkrun error", step)
	}
	return fmt.Errorf("%s: %s", step, C.GoString(C.krun_result_name_cstr(r)))
}

// initErr is vmmErr for libkrun_init, which has its own error type.
func initErr(step string, r C.KrunResult, e C.KrunInitError) error {
	if e != nil {
		r = C.KrunResult(C.krun_init_error_result(e))
		C.krun_init_error_destroy(e)
	}
	if r == C.KRUN_RESULT_SUCCESS {
		return fmt.Errorf("%s: unknown libkrun_init error", step)
	}
	return fmt.Errorf("%s: %s", step, C.GoString(C.krun_init_result_name_cstr(r)))
}
