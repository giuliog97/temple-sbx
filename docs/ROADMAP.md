# temple-sbx roadmap

VM-based coding-agent sandbox. Linux first; macOS in v0.8. See [DESIGN.md](DESIGN.md) for the architecture.

| Version | Goal |
| --- | --- |
| [v0.1](#v01-run-an-agent-in-a-vm) | Agent in a VM, no guest networking |
| [v0.2](#v02-network-and-credentials) | Filtered networking and host-side credentials |
| [v0.3](#v03-persistent-sandboxes) | Detached, persistent sandboxes |
| [v0.4](#v04-host-isolation) | Host process confinement |
| [v0.5](#v05-sandbox-management) | Sandbox and image management |
| [v0.6](#v06-ports-and-local-models) | Port forwarding and local inference |
| [v0.7](#v07-tui) | Terminal dashboard |
| [v0.8](#v08-macos) | Apple Silicon support |
| [v1.0](#v10-stable) | Stable, installable release |

## v0.1: Run an agent in a VM

`temple-sbx run codex --dir ~/demo` launches Codex in a foreground VM without networking.

### VM and CLI

- [x] **VM boot.** Boot the bundled kernel with krun-init as PID 1.
- [x] **OCI images.** Pull images and cache extracted root filesystems by digest.
- [ ] **OCI startup configuration.** Replace the hardcoded shell in `main.go` with `Entrypoint`, `Cmd`, `Env` and `WorkingDir` from `img.ConfigFile()`.
  - Use `krun_init_builder_args`, `_env` and `_workdir`. `from_oci_json` expects an OCI runtime config. Retain the init config for the VM lifetime.
- [ ] **Run command.** Add Cobra `run <image> [-- command]`. Arguments after `--` replace `Cmd`, retaining `Entrypoint`. Map `--cpus` and `--memory` to `krun.Config`; accept `--dir` for folder sharing.
- [ ] **Preflight checks.** Report missing or inaccessible `/dev/kvm` and missing libkrun/libkrunfw. Verify loader diagnostics; add a launcher only if needed for actionable library errors.

### Agent rootfs and identity

- [ ] **Rootfs ownership.** Preserve image UID/GID ownership during extraction and VM execution using a rootless user namespace (`/etc/subuid`, `/etc/subgid`, `newuidmap`, `newgidmap`). Prevent archive extraction outside the rootfs.
- [ ] **Base image.** Select Fedora or Debian slim with a shell, CA certificates, git and util-linux (`setpriv`).
- [ ] **Codex image.** Verify and install the Linux release binary at `/usr/local/bin/codex`. Create `agent` (1000:1000, `/home/agent`). Set `Entrypoint` to `setpriv --reuid=1000 --regid=1000 --init-groups` and `Cmd` to `codex`, so `-- /bin/sh` also runs as `agent`. Cache by base image digest and Codex version; keep the cache immutable during execution.
- [ ] **Guest identity.** Run the workload as `agent` rather than root. krun-init has no setting for the workload's user and always starts it as root, so the `setpriv` entrypoint drops privileges. v0.3 replaces this by starting the agent through the control channel with UID/GID 1000.

### Shared folder

- [ ] **Folder mount.** Attach a second virtio-fs device for `--dir` at `/home/agent/<folder name>` (`krun_fs_device_new`, `krun_init_builder_mount`). Omit the device without `--dir`.
- [ ] **Folder ownership.** Present shared files as 1000:1000 in the guest and keep host-user ownership of guest-created files (`krun_fs_device_set_permission_semantics` with `LinuxSimplifiedFixedOwner`, `krun_fs_device_set_fixed_owner`). Verify it works inside the user namespace. `krun_init_builder_mount` takes no mount options, so there's no `nosuid`; with owner 1000 a setuid file only runs as `agent`.

**Release check:** `temple-sbx run codex --dir ~/demo -- /bin/sh` runs as `agent`, `/etc/shadow` is root-owned, and `/home/agent/demo` is writable with correct host ownership. Default execution starts Codex; exit stops the VM. Subsequent runs reuse the cached image. Missing host prerequisites produce clear errors.

**References:** [VM lifecycle][lifecycle], [krun-init][init], [OCI pipeline][goarch], [Preflight][preflight], [libkrun headers][headers].

## v0.2: Network and credentials

Codex and Claude Code reach their APIs without exposing real credentials to the guest.

- [ ] **VMM subprocess.** Run libkrun in a hidden `temple-sbx vmm` subcommand, because `krun_vmm_run` exits the process when the VM stops. The `run` process stays in the foreground, runs the network stack (it becomes the helper in v0.3) and returns the VM's exit status. Reference: go-microvm's two-process architecture.
- [ ] **Initial confinement.** Confine the `vmm` process in user and mount namespaces before using real credentials. Restrict filesystem access to the rootfs, shared folder, `/dev/kvm` and the libkrun/libkrunfw libraries. The `run` process, which handles guest traffic, stays unconfined until v0.4.
- [ ] **Virtual networking.** Connect virtio-net to gvisor-tap-vsock in the `run` process via a Unix socket pair (`krun_net_device_new_unixstream_fd`). Enable guest DHCP (`krun_init_builder_dhcp`). Attach no vsock device with TSI flags, so there's no second way out.
- [ ] **Egress allowlist.** Default-deny outbound traffic; allow agent API hosts and `--allow` entries. Enforce hostname policy, validate destination IPs against DNS, and reject direct-IP connections.
- [ ] **Private destinations.** Block loopback, private, link-local and metadata addresses over IPv4 and IPv6. Validate the actual upstream destination regardless of DNS results.
- [ ] **Network logs.** Record DNS queries and connections with timestamp, destination and allow/block result. Write per-run logs; stream with `--log-network`. Exclude credentials.
- [ ] **Credential proxy.** Use a per-sandbox CA trusted by the guest. Terminate TLS for agent API hosts, replace placeholder credentials on the host and validate upstream certificates. Pass other allowed TLS traffic through without decryption.
- [ ] **Agent logins.** Support existing host credentials and `temple-sbx login codex` for API keys and ChatGPT accounts. Refresh tokens on the host; verify subscription-token refresh through the proxy.
- [ ] **Guest login setup.** Inject the CA, placeholder login files and permitted agent settings using `krun_fs_overlay_add_file`. Keep real credentials out of guest files, environments and logs.
- [ ] **Claude Code image.** Reuse the Codex image preparation pipeline with Claude Code, its API allowlist, API keys and subscription login.

**Release check:** Both agents work with API-key and subscription authentication. Requests to `example.com` are blocked and logged. No real credentials appear in guest files, environments or outbound traffic before host-side substitution.

**References:** [Networking][network], [Security model][security], [Network provider][gonet], [krun-init][init].

## v0.3: Persistent sandboxes

Docker-like lifecycle commands, persistent rootfs and reconnectable terminals.

- [ ] **Sandbox state.** Store settings, rootfs, control socket, logs and process metadata under `~/.local/share/temple-sbx/sandboxes/<name>/`.
- [ ] **Writable rootfs.** Copy the prepared rootfs on `create`; use reflinks on supported filesystems and fall back to a normal copy. Preserve the shared cache.
- [ ] **Detached helper.** Run the helper in a separate session (`setsid`) with file logging. Retain networking and the VM after terminal exit. Record the PID and handle stale state after crashes.
- [ ] **Guest control channel.** Add a vsock device with no TSI flags and expose krun-init's control server on it as a Unix socket only your user can open (`krun_init_builder_control_socket`, `krun_init_config_apply_with_vsock`).
- [ ] **Agent started by the helper.** krun-init's own workload only waits. The helper starts the agent with `krun_init_controller_exec_tty` as UID/GID 1000 (`krun_init_exec_request_uid`, `_gid`), replacing the v0.1 `setpriv` entrypoint, and keeps the pseudo-terminal it runs on.
- [ ] **Attach and detach.** `attach` connects your terminal to the agent's pseudo-terminal in the helper. Support terminal resizing (`SIGWINCH` through `krun_init_process_wait`) and Ctrl-P Ctrl-Q to detach.
- [ ] **Agent exit.** When `krun_init_process_wait` returns, the helper saves the exit status and stops the VM.
- [ ] **Agent activity.** Track `working` and `waiting for input` using Codex `notify` and Claude Code `Stop`/`Notification` hooks. Fall back to known lifecycle states when hooks are unavailable.
- [ ] **Stop and start.** On `stop`, send `SIGTERM` to the agent through `krun_init_process_wait`'s signal descriptor, wait a few seconds, then stop the VM. Restore saved configuration and rootfs on `start`.
- [ ] **List and remove.** Show name, image, folder and state with `ls`. Stop and delete sandboxes with `rm`.
- [ ] **Offline cache lookup.** Persist tag-to-digest mappings for registry-unavailable runs.

**Release check:** Create two sandboxes, attach to one, give it a task and detach. `ls` shows `working`, then `waiting for input`. Close the terminal; the agent keeps running. Install a package, stop and start the sandbox (also after a host reboot), and the package is still there. `rm` removes the sandbox directory.

**References:** [krun-init][init], [VM lifecycle][lifecycle], [Runner architecture][goarch], [Security model][security].

## v0.4: Host isolation

Complete and test confinement of the helper and VMM.

- [ ] **Process confinement.** Isolate both processes using user and mount namespaces with `pivot_root`. Restrict host filesystem access to the sandbox directory, its shared folder, `/dev/kvm` (VMM only) and the libkrun/libkrunfw libraries. Deny VMM network access; restrict helper egress to permitted upstream traffic.
- [ ] **Resource limits.** Limit descriptors, processes and memory using rlimits and systemd user cgroups where available.
- [ ] **Minimal devices.** Attach only required virtio devices. Verify RNG and balloon requirements in `internal/krun`.
- [ ] **Fail closed.** Refuse startup if required namespaces, UID mappings or resource limits cannot be established.

**Release check:** From inside each process's namespaces, list the visible files and try a network connection: only the sandbox's own files are visible, the VMM has no network, and the helper reaches only allowed hosts. Remove your `/etc/subuid` entry (or break another setup step) and the sandbox refuses to start.

**References:** [Security model][security], [VM lifecycle][lifecycle].

## v0.5: Sandbox management

- [ ] **Send a task.** Execute agent non-interactive commands via `send <name> "<task>"` and return output (`exec_pipes`).
- [ ] **Desktop notifications.** Notify when an agent waits for input via freedesktop D-Bus.
- [ ] **Live allowlist.** Apply and persist new allowed hosts via `allow <name> <host>` without restarting.
- [ ] **Update configuration.** Change CPUs, memory and shared folder for the next start.
- [ ] **Pause and resume.** Suspend and resume VM execution using `krun_vmm_handle`.
- [ ] **Image maintenance.** Prepare new Codex versions with `agent update codex`; remove unreferenced cached rootfs with `prune`.

**Release check:** Without attaching: send a task and get its output, get a desktop notification when the agent waits, allow a new host while it runs, change the memory and restart, pause and resume, update Codex and prune the old version.

**References:** [krun-init][init], [VM lifecycle][lifecycle], [Runner architecture][goarch].

## v0.6: Ports and local models

- [ ] **Port publishing.** Forward host loopback TCP ports to guest services via `--publish <host port>:<guest port>`. Report port conflicts.
- [ ] **Local model access.** Allow only the configured host endpoint via `--model-server <host:port>` and configure the agent's model provider. See [DESIGN.md](DESIGN.md#local-models).

**Release check:** Published guest services are accessible on host loopback. Codex uses a host Ollama model; other local destinations remain blocked.

**References:** [Networking][network], [Network provider][gonet].

## v0.7: TUI

- [ ] **Sandbox dashboard.** Launch a Bubble Tea dashboard when invoked without arguments. Reuse CLI application logic for listing, state, create, start, stop, remove, attach and network logs.

**Release check:** Sandbox lifecycle operations are available through both CLI and TUI.

## v0.8: macOS

- [ ] **Apple Silicon build.** Build against libkrun's HVF backend and sign with the Hypervisor entitlement.
- [ ] **macOS isolation.** Establish host process confinement using macOS-supported mechanisms. Preserve shared-folder ownership, network policy and credential isolation.

**Release check:** The v0.7 workflow works on Apple Silicon. Document the macOS security model in DESIGN.md.

**References:** [Building libkrun][build], [Security model][security], [libkrun headers][headers].

## v1.0: Stable

- [ ] **Bundled libraries.** Ship libkrun and libkrunfw alongside the binary (`$ORIGIN/lib` on Linux), without system-wide dependencies on those libraries.
- [ ] **`install.sh`.** `curl -fsSL <url>/install.sh | sh` detects OS/architecture, downloads and verifies the release, extracts it into `~/.local/lib/temple-sbx/<version>/` and points `~/.local/bin/temple-sbx` at it. Running it again upgrades. No root required; check Linux KVM access at the end.
- [ ] **Upgrade-safe sandboxes.** Running helpers keep using the version directory they started from until the sandbox restarts. Remove an old version directory once no running helper uses it.
- [ ] **Update notifications.** Check for newer releases at most daily and print the install/upgrade command.
- [ ] **Stable interfaces.** Freeze CLI and settings interfaces; migrate older settings files automatically.
- [ ] **Documentation.** Cover installation, first sandbox, logins, allowlists and troubleshooting.
- [ ] **Security review.** Review and regression-test shared folders, image extraction, host confinement, network policy, credential proxy and control sockets.

**Release check:** `curl -fsSL <url>/install.sh | sh` installs on a clean machine without libkrun. Upgrades preserve running sandboxes until restart. Security regression tests pass.

**References:** [Building libkrun][build], [Security model][security].

## Maybe later

- Automatic startup via systemd user units.
- Scoped credentials for private Git repositories.
- Disk images via virtio-blk (`krun_block_device_new`).
- Guest-local inference via virtio-gpu, subject to performance and security requirements.

## References

The vendored libkrun revision is authoritative for API availability. go-microvm is an architectural reference rather than a source of 2.x bindings.

[lifecycle]: ../deps/libkrun/docs/vm-lifecycle.md
[init]: ../deps/libkrun/docs/init.md
[network]: ../deps/libkrun/docs/networking.md
[security]: ../deps/libkrun/docs/security-model.md
[build]: ../deps/libkrun/docs/building.md
[headers]: ../deps/libkrun/include
[goarch]: https://github.com/stacklok/go-microvm/blob/main/docs/ARCHITECTURE.md
[preflight]: https://github.com/stacklok/go-microvm/tree/main/preflight
[gonet]: https://github.com/stacklok/go-microvm/tree/main/net
