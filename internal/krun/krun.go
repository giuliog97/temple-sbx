// Package krun boots a microVM via libkrun.
//
// Based on the guidelines (vm-lifecycle.md), each libkrun VM is built by:
//
//	Payload       the guest kernel (bundled in libkrunfw)
//	FsOverlay     extra files injected into the guest filesystem
//	InitConfig    configures krun-init, PID 1, which mounts things and executes programs
//	FsDevice      a host directory shared with the guest over virtiofs
//	device mgr    the list of virtio devices (console, fs, rng, balloon)
//	VmmBuilder    vCPUs + RAM + payload + devices  ->  Vmm
//	Vmm.Run       boots the guest; when it powers off, libkrun exits the process
//
// API reference: deps/libkrun/include/libkrun.h, libkrun_init.h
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

import (
	"fmt"
	"os"
)

type Config struct {
	RootfsDir string   // host directory that becomes the guest's "/"
	Args      []string // program (and its arguments) to run inside the guest
	VCPUs     uint8
	RAMMiB    uint32
}

// Run builds and boots the VM. It only returns if setup fails
func Run(cfg Config) error {
	var e C.KrunError      // filled in by libkrun calls that fail
	var ie C.KrunInitError // same, for libkrun_init calls

	payload := C.krun_payload_load_krunfw(&e)
	if payload == nil {
		return vmmErr("load kernel", 0, e)
	}

	initBuilder := C.krun_init_config_builder()
	for _, a := range cfg.Args {
		C.krun_init_builder_arg(&initBuilder, str(a))
	}

	C.krun_init_builder_workdir(&initBuilder, str("/"))
	initConfig := C.krun_init_builder_build(&initBuilder)

	overlay := C.krun_fs_overlay_new()
	if r := C.krun_init_config_apply(initConfig, overlay, payload, &ie); r != C.KRUN_RESULT_SUCCESS {
		return initErr("apply init config", r, ie)
	}

	rootfs := C.krun_fs_device_new(str("/dev/root"), str(cfg.RootfsDir), &e)
	if rootfs == nil {
		return vmmErr("create rootfs device", 0, e)
	}
	C.krun_fs_device_set_overlay(rootfs, overlay)

	consoleBuilder := C.krun_console_device_builder()
	r := C.krun_console_builder_add_default_console(consoleBuilder,
		C.int(os.Stdin.Fd()), C.int(os.Stdout.Fd()), C.int(os.Stderr.Fd()), &e)
	if r != C.KRUN_RESULT_SUCCESS {
		return vmmErr("configure console", r, e)
	}
	console := C.krun_console_builder_build(consoleBuilder, &e)
	if console == nil {
		return vmmErr("create console", 0, e)
	}

	rng := C.krun_rng_device_new(&e)
	if rng == nil {
		return vmmErr("create rng device", 0, e)
	}
	balloon := C.krun_balloon_device_new(&e)
	if balloon == nil {
		return vmmErr("create balloon device", 0, e)
	}

	// 6. Put all devices on the virtio-mmio bus.
	devices := C.krun_mmio_device_manager_new()
	C.krun_mmio_device_manager_add(devices, C.KrunAttachDevice(console))
	C.krun_mmio_device_manager_add(devices, C.KrunAttachDevice(rootfs))
	C.krun_mmio_device_manager_add(devices, C.KrunAttachDevice(rng))
	C.krun_mmio_device_manager_add(devices, C.KrunAttachDevice(balloon))

	// 7. Describe the machine and build it.
	builder := C.krun_vmm_builder_new()
	if r := C.krun_vmm_builder_vcpus(&builder, C.uint8_t(cfg.VCPUs), &e); r != C.KRUN_RESULT_SUCCESS {
		return vmmErr("set vCPUs", r, e)
	}
	if r := C.krun_vmm_builder_ram_mib(&builder, C.uint32_t(cfg.RAMMiB), &e); r != C.KRUN_RESULT_SUCCESS {
		return vmmErr("set RAM", r, e)
	}
	if r := C.krun_vmm_builder_split_irqchip(&builder, false, &e); r != C.KRUN_RESULT_SUCCESS {
		return vmmErr("set irqchip mode", r, e)
	}
	C.krun_vmm_builder_payload(&builder, payload)
	C.krun_vmm_builder_devices(&builder, C.KrunDeviceManager(devices))

	vmm := C.krun_vmm_builder_build(&builder, &e)
	if vmm == nil {
		return vmmErr("build VM", 0, e)
	}

	C.krun_vmm_run(vmm)
	return nil
}

// str copies a Go string into C memory as a KrunStr. It is never freed
// because libkrun may keep pointing at it until the VM (and process) exits.
func str(s string) C.KrunStr {
	return C.KrunStr{data: C.CString(s), len: C.size_t(len(s))}
}

// vmmErr turns a failed libkrun call into a Go error. libkrun reports a
// failure either as a non-zero result code, or as a nil return value plus
// an error object e that holds the code.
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

// initErr is vmmErr for libkrun_init calls, which use their own error type.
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
