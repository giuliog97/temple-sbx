// Package krun assembles and boots a microVM with libkrun.
//
// API reference: deps/libkrun/include/libkrun.h, libkrun_init.h.
package krun

/*
#cgo pkg-config: libkrun libkrun_init

#include <libkrun.h>
#include <libkrun_init.h>
*/
import "C"

import "fmt"

// Config describes the VM to boot and the command to run inside it.
type Config struct {
	RootfsDir string
	Args      []string
	Env       []string
	VCPUs     uint8
	RAMMiB    uint32
}

// Run builds and boots the VM. It only returns on error.
func Run(cfg Config) error {
	payload, err := loadPayload()
	if err != nil {
		return err
	}

	overlay, err := setupInit(cfg, payload)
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

	return runVMM(vmm)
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

// setupInit injects krun-init (args and env) into a new overlay and the payload's cmdline.
func setupInit(cfg Config, payload C.KrunPayload) (C.KrunFsOverlay, error) {
	var ie C.KrunInitError
	b := C.krun_init_config_builder()

	for _, a := range cfg.Args {
		C.krun_init_builder_arg(b, str(a))
	}

	for _, v := range cfg.Env {
		C.krun_init_builder_env_var(b, str(v))
	}

	C.krun_init_builder_workdir(b, path("/"))
	initConfig := C.krun_init_builder_build(b)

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
	rootfs := C.krun_fs_device_new(str("/dev/root"), path(rootfsDir), &e)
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
	if r := C.krun_vmm_builder_vcpus(b, C.uint8_t(cfg.VCPUs), &e); r != C.KRUN_RESULT_SUCCESS {
		return nil, vmmErr("set vCPUs", r, e)
	}
	if r := C.krun_vmm_builder_ram_mib(b, C.uint32_t(cfg.RAMMiB), &e); r != C.KRUN_RESULT_SUCCESS {
		return nil, vmmErr("set RAM", r, e)
	}
	C.krun_vmm_builder_payload(b, payload)
	C.krun_vmm_builder_devices(b, C.KrunDeviceManager(devices))

	vmm := C.krun_vmm_builder_build(b, &e)
	if vmm == nil {
		return nil, vmmErr("build VM", 0, e)
	}

	return vmm, nil
}

// runVMM boots the VM and exits the process when the guest stops (it returns if the VM fails to start).
func runVMM(vmm C.KrunVmm) error {
	var e C.KrunError
	if r := C.krun_vmm_run_and_exit(vmm, &e); r != C.KRUN_RESULT_SUCCESS {
		return vmmErr("run VM", r, e)
	}
	return nil
}

// str converts a Go string to a KrunStr (never freed!).
func str(s string) C.KrunStr {
	return C.KrunStr{data: C.CString(s), len: C.size_t(len(s))}
}

// path converts a Go string to a KrunPath (never freed!).
func path(s string) C.KrunPath {
	return C.KrunPath{data: (*C.uint8_t)(C.CBytes([]byte(s))), len: C.size_t(len(s))}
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
