# temple-sbx roadmap

What each version of temple-sbx should include. A general overview and description of its functionality is in [DESIGN.md](DESIGN.md). libkrun functions in brackets are declared in `deps/libkrun/include/libkrun.h` and `libkrun_init.h`. Currently pointing to the libkrun 2.x API (unreleased).

| Version | Goal |
|---|---|
| [v0.1](#v01-run-an-agent-in-a-vm) | Run an agent in a VM |
| [v0.2](#v02-network-and-credentials) | Network and credentials |
| [v0.3](#v03-sandboxes-that-keep-running) | Sandboxes that keep running |
| [v0.4](#v04-lock-down-the-host-processes) | Lock down the host processes |
| [v0.5](#v05-managing-sandboxes) | Managing sandboxes |
| [v0.6](#v06-ports-and-local-models) | Ports and local models |
| [v0.7](#v07-tui) | TUI |
| [v0.8](#v08-macos) | macOS |
| [v1.0](#v10-stable) | Stable |

---

## v0.1: Run an agent in a VM

`temple-sbx run codex --dir <folder>` starts Codex inside a VM, in the foreground. Codex can't reach its API yet; that will come in v0.2. Like `docker run`, a command after `--` replaces the image's default command, which is how you get a shell in the VM to check things.

Done when: `temple-sbx run codex --dir ~/demo -- /bin/sh` gives a shell where `id` shows the `agent` user, `ls -l /etc/shadow` shows `root` as owner, and `ls ~/demo` lists your folder; a file created there shows up on the host owned by you. Without `--`, Codex starts, and when you quit it the VM stops and the command returns. A second run starts right away without preparing Codex again. Without `/dev/kvm` access or libkrun, the command says so clearly.

- [x] Boot a VM with libkrun's bundled kernel and krun-init as PID 1 (`krun_payload_load_krunfw`, `krun_init_config_apply`)
- [x] Pull an OCI image and cache its root filesystem by digest
- [ ] Use the image's own start settings instead of the hardcoded `/bin/sh` in `main.go`. Read them from the image config (`img.ConfigFile()` in go-containerregistry: `Entrypoint`, `Cmd`, `Env`, `WorkingDir`), build the command line as `Entrypoint` + `Cmd`, and pass it to krun-init together with the environment and working directory (`krun_init_builder_args`, `krun_init_builder_env`, `krun_init_builder_workdir`). `krun_init_builder_from_oci_json` doesn't fit here: it expects an OCI runtime `config.json`, not an image config
- [ ] Add the Cobra command `temple-sbx run <image> [-- command]`. A command after `--` replaces the image's `Cmd`, like `docker run`. Flags: `--dir <folder>`, `--cpus <n>` and `--memory <MiB>`, which go to `krun.Config` (`krun_vmm_builder_vcpus`, `krun_vmm_builder_ram_mib`)
- [ ] Check before booting that `/dev/kvm` exists and is readable and writable by the user, and print what to do if not (e.g. add the user to the `kvm` group). Same for a missing libkrun or libkrunfw: print which library wasn't found
- [ ] Keep the image's file owners when extracting it. Today `tar` runs as you, so every file in the root filesystem belongs to you, and inside the VM nothing is owned by `root` anymore. libkrun's Linux virtio-fs passes real host owners through (it has no override-xattr on Linux, only on macOS and Windows), so this needs a user namespace with subordinate UIDs from `/etc/subuid`, like rootless Podman: extract the image inside it and later run the VM in the same namespace
- [ ] Choose the base image for agent root filesystems, e.g. `fedora:latest` or `debian:stable-slim`. It needs a shell, `ca-certificates` and `git`
- [ ] Prepare the `codex` root filesystem on the host: take the base image's root filesystem, download Codex's Linux release binary from `github.com/openai/codex/releases` and check its checksum, copy it to `/usr/local/bin/codex`, add an `agent` user (uid 1000) to `/etc/passwd` and `/etc/group` with a home directory `/home/agent`, and set `codex` as the entrypoint. Store the result in the cache under the base image digest and Codex version, so the next run reuses it
- [ ] Start the agent as the `agent` user instead of root. krun-init takes the user from the configuration it is given; find the right builder call in `libkrun_init.h` or set it through the OCI JSON
- [ ] Share the folder given with `--dir` into the VM: a second virtio-fs device whose tag is the folder name, mounted by krun-init at `/home/agent/<folder name>` (`krun_fs_device_new`, `krun_mmio_device_manager_add`, `krun_init_builder_mount(…, "virtiofs", tag)`). Without `--dir`, no second device is added
- [ ] Make files in the shared folder appear owned by `agent` inside the VM, while new files are created on the host as you. Set the folder's device to `LinuxSimplifiedFixedOwner` with owner 1000:1000 (`krun_fs_device_set_permission_semantics`, `krun_fs_device_set_fixed_owner`) and mount it with `nosuid`. Check first whether libkrun allows this mode on Linux; its header only rules out `LinuxSimplified` there

## v0.2: Network and credentials

Codex actually works: it reaches its API through a filtered network, logged in with your account, without any real secret inside the VM. Claude Code works the same way.

Done when: Codex works with an API key and with a ChatGPT login, using either the login from your host or one made with `temple-sbx login`. `curl https://example.com` inside the VM fails, and the network log shows it as blocked next to the allowed API requests. Searching the VM's files and every process's environment for the real token finds nothing. The same checks pass for Claude Code.

- [ ] Move libkrun into its own process. `temple-sbx run` starts itself again as a hidden subcommand (e.g. `temple-sbx vmm`) that only builds and runs the VM, because `krun_vmm_run` blocks and then ends the process it runs in. The parent process stays alive for the network stack and waits for the child to exit
- [ ] Give the VM a network card: create a Unix socket pair, pass one end to the child for a virtio-net device (`krun_net_device_new_unixstream_fd`) and connect the other end to a gvisor-tap-vsock virtual network in the parent. Turn on DHCP in krun-init so the guest configures its interface (`krun_init_builder_dhcp`)
- [ ] Allowlist: the virtual network's DNS server only answers for allowed host names and returns "not found" for the rest; outgoing connections are only allowed to IP addresses that an allowed name resolved to. The default list contains only the agent's API hosts; `--allow <host>` adds more
- [ ] Always refuse connections to local and private addresses (127.0.0.0/8, 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, 169.254.0.0/16 including cloud metadata, and the IPv6 equivalents), even if a name on the allowlist resolves to one
- [ ] Network log: one line per connection or DNS query with time, host, port and allowed or blocked. Write it to a file next to the run's other files, and print it to the terminal with `--log-network`
- [ ] Credential proxy: create a certificate authority per sandbox, and let connections to the agent's API hosts end in a TLS proxy in the parent process instead of going straight out. The proxy replaces the placeholder token in the `Authorization` header with the real one and forwards the request over a normal TLS connection
- [ ] Logins: by default, read the agent's existing login on the host (Codex: `~/.codex/auth.json` or `OPENAI_API_KEY`). With `temple-sbx login codex`, temple-sbx runs its own login and stores it in its own config directory instead. Support API keys and ChatGPT logins; for ChatGPT logins, refresh the access token on the host when it expires
- [ ] Prepare the VM side of the login without writing anything to the host disk: add the CA certificate to the guest's trust store, a placeholder login file (e.g. `/home/agent/.codex/auth.json` with fake tokens) and allowed agent settings as overlay files (`krun_fs_overlay_add_file`)
- [ ] Claude Code: a `claude` root filesystem prepared like `codex` (Claude Code's native Linux binary), its API hosts as the default allowlist, and its logins: `ANTHROPIC_API_KEY` or the Claude subscription login

## v0.3: Sandboxes that keep running

`create`, `start`, `attach`, `stop`, `rm` and `ls`, like Docker containers, with the agent's state shown in `ls`.

Done when: you create two sandboxes, attach to Codex in one, give it a task and detach. `ls` shows it as `working`, then `waiting for input` when the task is done. Closing the terminal doesn't stop it. When you quit Codex, the sandbox shows as `exited`. After `stop` and `start`, or a reboot, what was installed in it is still there. `rm` deletes it.

- [ ] Sandbox directory: `~/.local/share/temple-sbx/sandboxes/<name>/` holding the settings given at `create` (image, folder, CPUs, memory, allowlist) as a JSON file, the root filesystem, the control socket, logs and the helper's PID
- [ ] At `create`, copy the prepared root filesystem into the sandbox directory. Use reflinks (`cp --reflink=auto` or the `FICLONE` ioctl) so the copy is instant on Btrfs and XFS, and fall back to a normal copy elsewhere
- [ ] Helper process: `create` and `start` launch the parent process from v0.2 detached from the terminal (`setsid`, output to a log file) as a hidden subcommand, e.g. `temple-sbx helper <name>`. It writes its PID to the sandbox directory, runs the network stack and the libkrun child process, and keeps running after the CLI exits
- [ ] Control channel: add a vsock device with TSI turned off (TSI flags 0) and tell krun-init to expose its control server as a Unix socket in the sandbox directory (`krun_vsock_device_new`, `krun_init_builder_control_socket`, `krun_init_config_apply_with_vsock`)
- [ ] Attach and detach: the helper starts the agent through the control channel with a terminal (`krun_init_controller_open`, `krun_init_controller_exec_tty`) and keeps that terminal open. `temple-sbx attach` connects your terminal to it through a socket of the helper; a key combination (e.g. Ctrl-P Ctrl-Q like Docker) detaches without stopping the agent
- [ ] When the agent process exits, the helper powers off the VM, exits itself and records `exited` with the agent's exit code in the sandbox directory
- [ ] Agent state: configure the agent's turn-complete hook (Codex `notify` in `config.toml`, Claude Code `Stop` and `Notification` hooks) to run a small command in the VM that tells the helper over the control channel. `ls` shows `working`, `waiting for input`, `exited` or `stopped`
- [ ] `stop`: send SIGTERM to the agent (`krun_init_controller_signal_entrypoint`), wait a few seconds, then end the helper and the VM. `start` launches the helper again with the saved settings
- [ ] `ls` lists the sandbox directories with name, image, folder and state; `rm` stops a running sandbox and deletes its directory
- [ ] When the registry can't be reached, use the newest cached digest for the image's tag instead of failing. This needs the cache to also remember which tag pointed to which digest

## v0.4: Lock down the host processes

Protect the host against bugs in libkrun's devices and in the network stack. This covers both host processes of a sandbox: the helper and the VM's process, which runs the virtio devices.

Done when: `ls /proc/<pid>/root` for the helper and for the VM's process shows only the sandbox's own files. With user namespaces turned off on the host, `temple-sbx start` refuses with a clear error instead of starting.

- [ ] Start the helper and the VM's process in their own user and mount namespaces, bind-mount only the sandbox directory and the shared folder into a new root, and `pivot_root` into it, so a compromised process can't reach any other host file (libkrun `docs/security-model.md`)
- [ ] Put limits on both processes with `setrlimit` (open files, processes) and a cgroup through systemd's user manager for memory
- [ ] Attach only the devices a sandbox uses. Check whether the balloon and RNG devices that `newDevices` in `internal/krun` adds today are needed
- [ ] If any of the above can't be set up (namespaces disabled, no subordinate UIDs, cgroup not available), stop with an error that says what's missing, and never start the sandbox with less isolation

## v0.5: Managing sandboxes

Done when: `temple-sbx send` gives a task to a sandbox without attaching and you get a desktop notification when it's waiting for input. `temple-sbx allow` lets a blocked host through on a running sandbox. A sandbox's limits and folder can be changed, it can be paused and resumed, and a new Codex version can be installed while unused cached root filesystems are deleted.

- [ ] `temple-sbx send <name> "<task>"` runs the agent's non-interactive mode in the VM (e.g. `codex exec "<task>"`) through the control channel without a terminal, and prints its output (`krun_init_controller_exec_pipes`)
- [ ] When the helper learns that the agent is waiting for input, it shows a desktop notification on the host (through the freedesktop notification D-Bus API)
- [ ] `temple-sbx allow <name> <host>` adds a host to a running sandbox's allowlist: the CLI tells the helper over its socket and saves it in the sandbox settings
- [ ] `temple-sbx update <name>` changes the CPUs, memory or folder of a sandbox; the new settings apply at the next start
- [ ] `temple-sbx pause` and `resume` freeze and continue a running VM (`krun_vmm_handle`, `krun_vmm_handle_pause`, `krun_vmm_handle_resume`)
- [ ] `temple-sbx agent update codex` prepares a root filesystem with the latest Codex release; `temple-sbx prune` deletes cached images and prepared root filesystems that no sandbox uses

## v0.6: Ports and local models

Done when: a web server started in the VM opens in the host browser, and Codex works with a model served by Ollama on the host while every other local address stays blocked.

- [ ] `--publish <host port>:<guest port>` forwards a port on the host's localhost to the guest, using the port forwarding of the gvisor-tap-vsock network
- [ ] Local models: `--model-server <host:port>` lets the sandbox reach exactly that address on the host as an exception to the local-address block, and sets the agent up to use it (for Codex its local-model provider settings). See [DESIGN.md](DESIGN.md#local-models)

## v0.7: TUI

Done when: everything the CLI does with sandboxes can also be done from the dashboard.

- [ ] Running `temple-sbx` without arguments opens a Bubble Tea dashboard that calls the same Go code as the CLI commands: a list of sandboxes with their state, create, start, stop and remove, the network log of the selected sandbox, and attach

## v0.8: macOS

Done when: v0.7 works on an Apple Silicon Mac.

- [ ] Build on macOS and sign the binary with the Hypervisor entitlement from `deps/libkrun/hvf-entitlements.plist`, otherwise the VM can't start
- [ ] macOS has no user or mount namespaces: find another way to confine the helper and the VM's process (e.g. a sandbox profile with `sandbox-exec`), and use libkrun's macOS virtio-fs ownership mode for the shared folder

## v1.0: Stable

Done when: someone else installs a release on a machine without libkrun and uses it without help, and `temple-sbx upgrade` moves it to a newer release.

- [ ] Load libkrun and libkrunfw from a folder next to the binary (e.g. `../lib/temple-sbx/`, set as the binary's rpath), so a release works without installing libkrun system-wide
- [ ] `temple-sbx upgrade` downloads the latest release, checks its checksum and replaces the binary and its libraries
- [ ] Freeze the command line and the format of the sandbox settings file, so later versions stay compatible with existing sandboxes
- [ ] User documentation: install, first sandbox, logins, allowlist, troubleshooting
- [ ] Security review of the shared folder, the network filter and the credential proxy

## Maybe later

- Start sandboxes automatically after a reboot (systemd user unit).
- Access to private git repos, with a token for one repo added by the proxy.
- Disk images (virtio-blk) instead of virtio-fs (`krun_block_device_new`).
- Run a local model inside the VM on libkrun's virtual GPU (`krun_gpu_device_new`). Vulkan only, slower than on the host, and a lot of extra attack surface, so only for trusted setups.
