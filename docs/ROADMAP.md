# temple-sbx roadmap

An open-source alternative to Docker Sandboxes that runs coding agents in `libkrun` microVMs. Linux first; macOS after 1.0. See [DESIGN.md](DESIGN.md) for the target design.

Each version is a small step that works end to end; harder hardening comes once something runs. Early versions are previews: v0.3 gives the agent its real API key (fixed in v0.4), and `run` and `vmm` are only confined from v0.6.

| Version | Goal |
| --- | --- |
| [v0.1](#v01-shell-on-disk-images) | Ubuntu shell in a VM, booted from disk images with a copied workspace |
| [v0.2](#v02-keep-your-work) | Sandboxes that keep their disks, with `cp`, `ls` and `rm` |
| [v0.3](#v03-codex-and-network-preview) | Codex with network access (preview: real API key in the guest) |
| [v0.4](#v04-allowlist-and-secrets) | Network allowlist and host-side secrets |
| [v0.5](#v05-background-sandboxes) | Background sandboxes with activity states, `stop` and `exec` |
| [v0.6](#v06-host-isolation) | Full confinement of `run` and `vmm` |
| [v0.7](#v07-claude-code-and-logins) | Claude Code and ChatGPT/Claude subscription logins |
| [v0.8](#v08-ports-and-local-models) | Port publishing and host model servers |
| [v0.9](#v09-notifications-and-tui) | Notifications and a Bubble Tea dashboard |
| [v1.0](#v10-stable) | `install.sh` release and security review |

## v0.1: Shell on disk images

`temple-sbx run shell ~/demo` boots the official `ubuntu:24.04` image from a disk, with a copy of `~/demo` in `/home/agent/workspace` and no networking. Nothing on the host is mounted into the guest. Preview: the workspace is thrown away when the shell exits (v0.2 keeps it).

- [x] VM boot | Boot the bundled kernel with krun-init as PID 1 (`internal/krun`).
- [x] OCI images | Pull images and cache extracted root filesystems by digest under `os.UserCacheDir()` (`internal/image`).
- [x] Ubuntu image | Switch `main.go` from `fedora:latest` to `docker.io/library/ubuntu:24.04`, run `/bin/bash`, and pass the image's `Env` to krun-init (`krun_init_builder_env_var`) so `PATH` is set.
- [ ] Run command | Replace `main.go` with Cobra `run <target> [path]`, where the `shell` target is the Ubuntu image above, plus `--cpus` and `--memory`. Still boots from the virtio-fs root for now.
- [ ] Disk-only boot | Build `rootfs.img` from the extracted root with a plain `mke2fs -t ext4 -d <dir>` (sparse file with a few GiB free) and boot from it: an empty root (`krun_fs_device_new_null`) carries only the krun-init overlay, `rootfs.img` is attached with `krun_block_device_new`, and krun-init switches to it (`krun_init_builder_set_root_disk_remount`). Do this early: it proves the bundled kernel can boot ext4 from virtio-blk.
- [ ] Root disk ownership | Set owner, group and mode (including setuid bits) of every file from the tar headers with a generated `debugfs -w` script, skip device nodes, and reject path and symlink escapes while extracting. Cache `rootfs.img` by image digest; the extracted folder becomes temporary. Unit-test the path checks and the script generation.
- [ ] Guest user | Add `agent` (`1000:1000`, home `/home/agent`) to `/etc/passwd` and `/etc/group` before building the disk, and start the shell as `agent` with `setpriv --reuid=1000 --regid=1000 --init-groups`, since krun-init always starts its workload as root (replaced in v0.5).
- [ ] Workspace disk | Copy the given path (or `.`, refusing `~` and `/`) into `workspace.img`, owned by `1000:1000` with a few GiB free, skipping `.git/hooks`, `.env*`, `*.pem`, `*.key` and `id_*` SSH keys. Mount it at `/home/agent/workspace` (`krun_init_builder_mount`) and start the shell there. Unit-test the skip list.
- [ ] Preflight checks | Clear errors before booting when `/dev/kvm` is missing or not accessible, or `mke2fs` or `debugfs` isn't installed.

**Release check:** `temple-sbx run shell ~/demo` boots offline; `id` shows `agent`; `/etc/shadow` is owned by `0:0`; `/home/agent/workspace` holds the files from `~/demo` (without `.env`) owned by `agent`, and changing them leaves `~/demo` untouched. `run shell` from `~` is refused. A second run reuses the cached root disk.

**References:** [VM lifecycle][lifecycle], [krun-init][init], [Building libkrun][build], [libkrun headers][headers].

## v0.2: Keep your work

Running the same folder again gets you back into the same sandbox, with your files and changes, and `cp` brings results back to the host.

- [ ] Sandbox state | The first `run` of a folder creates a sandbox named after it (`demo`, or `demo-2` if taken) under `~/.local/share/temple-sbx/sandboxes/<name>/`, with its settings (target, host path), its own copy of `rootfs.img` (reflink with `FICLONE` on Btrfs/XFS, sparse copy elsewhere) and its `workspace.img`. The folder is copied only at creation; running the same folder again reuses the sandbox.
- [ ] ls and rm | `ls` shows each sandbox's name, folder and whether it's running. `rm <name>` deletes a sandbox that isn't running, and `run --rm` deletes it when the shell exits.
- [ ] One boot per sandbox | A lock (`flock`) in the sandbox directory makes a second `run` of a running sandbox fail with a clear message.
- [ ] Control channel | Attach a vsock device without TSI and expose krun-init's control server as a Unix socket in a `0700` directory inside the sandbox (`krun_init_builder_control_socket`, `krun_init_config_apply_with_vsock`).
- [ ] cp | `cp <name>:<path> <host path>` and the reverse move a tar stream through `exec_pipes`, running as `agent`. If the sandbox isn't running, `cp` boots it with krun-init's workload only waiting, copies, and powers it off with `krun_init_controller_signal_entrypoint`; the disk is never mounted on the host. Reject path and symlink escapes and skip `.git/hooks` in both directions, reusing the v0.1 path checks.

**Release check:** `run shell ~/demo`, create a file in the workspace and one in `/home/agent`, exit. `ls` shows `demo`. `run shell ~/demo` again: both files are still there, and new files in the host's `~/demo` are not copied in. A second `run shell ~/demo` while it runs is refused. `cp demo:/home/agent/workspace ./review` works both while running and after exit, without `.git/hooks`. `run --rm shell ~/tmp` leaves nothing behind, and `rm demo` removes the sandbox.

**References:** [krun-init][init], [VM lifecycle][lifecycle].

## v0.3: Codex and network (preview)

`temple-sbx run codex ~/demo` runs Codex with internet access. Not safe yet: the guest sees the real API key and can reach any public host.

- [ ] Base image | Add `images/base/Dockerfile` (`ubuntu:24.04` with `sudo`, `git`, `ca-certificates`, `curl`, `ripgrep`, `jq`, and `agent` `1000:1000` with passwordless `sudo`), publish it to `ghcr.io` for `amd64` and `arm64`, and switch `shell` to it.
- [ ] VMM child | `run` starts libkrun in a hidden `temple-sbx vmm` child, because `krun_vmm_run` ends its process when the VM stops. `run` keeps the network stack and returns the exit code; if either process dies, the other exits (`PR_SET_PDEATHSIG`).
- [ ] Virtual networking | Connect virtio-net to gvisor-tap-vsock in `run` through a socket pair (`krun_net_device_new_unixstream_fd`) and enable guest DHCP (`krun_init_builder_dhcp`). TCP and DNS only, IPv4 only, no TSI. Check first that gvisor-tap-vsock lets you filter outgoing connections.
- [ ] Private destinations | Always block loopback, private, link-local and cloud metadata addresses on every upstream connection, whatever DNS returns.
- [ ] API key | `secret set openai` stores the key on the host (mode `0600`) and passes it to Codex (`OPENAI_API_KEY`, or `~/.codex/auth.json` if Codex needs it). v0.4 replaces it with a placeholder token.
- [ ] Codex image | On creation, download the latest Codex release, check it against the SHA256 GitHub publishes, and add it to the base image's tar stream at `/usr/local/bin/codex`. Cache by base digest and Codex version. Start it with `codex --dangerously-bypass-approvals-and-sandbox`.

**Release check:** `sudo` works in `run shell`. After `secret set openai`, `run codex ~/demo` works, Codex edits files in `/home/agent/workspace`, and `cp` brings them back. `curl https://example.com` works; `curl http://127.0.0.1` and `curl http://169.254.169.254` are blocked. Killing `run` also stops `vmm`.

**References:** [Networking][network], [Network provider][gonet], [krun-init][init].

## v0.4: Allowlist and secrets

The same `run codex`, now with all traffic except the agent's API blocked and the API key kept on the host.

- [ ] Network allowlist | Block everything except the target's API host and hosts added with `policy allow network <pattern> [--sandbox <name>]` (all sandboxes, or one). Patterns: `example.com`, `*.example.com`, `**.example.com`, optional `:port`. Only allow IPs that temple-sbx's DNS returned for an allowed name, with matching TLS SNI. Rules are reread on each new connection, so changes apply live. Unit-test the matching.
- [ ] policy ls and rm | `policy ls [--sandbox <name>]` lists the rules and where they apply; `policy rm network <pattern> [--sandbox <name>]` removes one.
- [ ] Network log | Log DNS queries and connections (time, destination, allowed or blocked) per sandbox, shown with `policy log [--sandbox <name>]`. Never log credentials.
- [ ] Sandbox CA | On creation, generate a CA (key stays on the host) and add its certificate to the system bundle in the sandbox's `rootfs.img` with `debugfs`. Check that Codex trusts it.
- [ ] Placeholder key | Put a random placeholder where Codex reads its key (`OPENAI_API_KEY` or `~/.codex/auth.json`); the real key stays on the host.
- [ ] TLS credential proxy | For the target's API host, `run` terminates TLS with the sandbox CA, verifies the upstream and swaps the placeholder for the real key. Other allowed TLS passes through untouched.

**Release check:** Codex works with the placeholder. `curl https://example.com` is blocked and shows in `policy log`; `policy allow network example.com` makes it work without a restart. The real key never appears in the guest.

**References:** [Networking][network], [Network provider][gonet].

## v0.5: Background sandboxes

Sandboxes that keep working without a terminal, and show what their agent is doing: `create`, `run -d`, `run --name`, `stop`, `exec`, `inspect`.

- [ ] Names and create | `--name` on `run` and `create`; `create` without a path starts with an empty workspace.
- [ ] Background process | The sandbox process always runs detached (`setsid`, file logging) and your terminal connects to it over a socket in the sandbox's `0700` directory. `run` stops the sandbox when the terminal disconnects; `run -d` keeps it running. The v0.2 lock tells whether a sandbox is running.
- [ ] Agent session | krun-init's own workload only waits. The sandbox process starts the agent as `1000:1000` with `krun_init_controller_exec_tty` (`krun_init_exec_request_uid`, `_gid`), replacing the v0.1 `setpriv` wrapper. Arguments after `--` go to the agent (`run -d codex ~/demo -- exec "fix the tests"`).
- [ ] Reconnect | `run --name <name>` on a running sandbox attaches your terminal to the agent; the newest terminal takes over. Resizes are forwarded (`SIGWINCH` through `krun_init_process_wait`), and attaching triggers a redraw. Closing the terminal leaves a `-d` sandbox running.
- [ ] Activity states | Codex's `notify` hook tells the sandbox process when a turn ends, so `ls` shows `working`, `waiting for input`, `exited (<code>)` or `stopped`.
- [ ] Stop | `stop` sends the agent `SIGTERM`, ends the waiter (`krun_init_controller_signal_entrypoint`) so krun-init powers off, and kills `vmm` after a timeout; the disks are kept. The same happens when the agent exits. `rm` stops a running sandbox first.
- [ ] Exec | `exec -it <name> <cmd>` runs another process in the guest (`exec_tty`, or `exec_pipes` without `-t`).
- [ ] inspect | `inspect` shows a sandbox's full settings.

**Release check:** `create --name dev codex ~/demo`, `run -d --name dev`, then `run --name dev`, give Codex a task and close the terminal. `ls` shows `working`, then `waiting for input`. `exec -it dev bash` opens a shell next to it. `stop dev` frees the VM, and `run --name dev` (also after a reboot) brings it back with its files. `run -d codex ~/demo -- exec "…"` ends as `exited (0)`.

**References:** [krun-init][init], [VM lifecycle][lifecycle], [Runner architecture][goarch].

## v0.6: Host isolation

- [ ] Process confinement | Run `run` and `vmm` in their own user, mount, network, PID and IPC namespaces with `pivot_root`. `vmm` only gets `/dev/kvm` and its disk images (opened beforehand and passed in) and has no network; `run` only sees its sandbox directory and reaches only allowed hosts.
- [ ] Dedicated UID | Map `vmm` to an unprivileged subordinate UID (`/etc/subuid`, `newuidmap`) instead of your own, as libkrun's security model recommends.
- [ ] Syscall and resource limits | A seccomp filter for both processes, `setrlimit` caps (open files, processes, memory), and VM CPU and RAM limits.
- [ ] Minimal devices, fails closed | Attach only the devices the guest needs and refuse to start if any namespace, mapping, filter or limit can't be set up.

**Release check:** `/proc/<pid>/root` of both processes shows only sandbox files, `vmm` has no network, `run` reaches only allowed hosts, and breaking `/etc/subuid` makes the sandbox refuse to start.

**References:** [Security model][security], [VM lifecycle][lifecycle].

## v0.7: Claude Code and logins

- [ ] Claude Code image | Add the `claude` target like `codex`: verified official binary, `--dangerously-skip-permissions`, Anthropic API allowlist, `secret set anthropic`, and its `Stop`/`Notification` hooks for the activity states.
- [ ] Subscription logins | Reuse the host's ChatGPT or Claude login instead of an API key, refreshing tokens on the host; the guest only gets placeholder login files.
- [ ] Agent settings | Copy allowed agent settings (`AGENTS.md`, `CLAUDE.md`, skills) into the guest one by one, never the whole `~/.codex` or `~/.claude`.
- [ ] Updates | Change CPUs and memory for the next run, and prepare new agent versions with `agent update`.

**Release check:** Codex and Claude Code both work with a subscription login.

**References:** [krun-init][init], [libkrun headers][headers].

## v0.8: Ports and local models

- [ ] Port publishing | `--publish <host port>:<guest port>` forwards a host loopback port to a guest service and reports conflicts clearly.
- [ ] Local model server | `--model-server <host:port>` sets the agent's provider URL and lets `run` forward to that one host endpoint. The guest still can't reach any local address itself.

**Release check:** A web server in the sandbox is reachable on host `127.0.0.1:<port>`; Codex and Claude Code use a host Ollama server while other `127.0.0.1` ports stay blocked.

**References:** [Networking][network], [Network provider][gonet].

## v0.9: Notifications and TUI

- [ ] Notifications | Desktop notifications (freedesktop D-Bus) when an agent waits for input.
- [ ] Sandbox dashboard | `temple-sbx` without arguments opens a Bubble Tea dashboard: list and state, create, run, remove, and the live network log.
- [ ] Cache maintenance | Save tag-to-digest mappings for offline runs; `prune` removes cached images no sandbox uses.

**Release check:** A notification appears when an agent waits; the full sandbox lifecycle works from both the CLI and the dashboard; `prune` frees unused cache space.

## v1.0: Stable

- [ ] Bundled runtime | Ship libkrun and libkrun_init (built with `BLK=1 NET=1`) and `libkrunfw.so.6` next to the binary (`$ORIGIN/lib`), plus `mke2fs` and `debugfs` or a clear install hint.
- [ ] install.sh | `curl -fsSL https://github.com/giuliog97/temple-sbx/releases/latest/download/install.sh | sh` detects the architecture, verifies checksums, installs into `~/.local/lib/temple-sbx/<version>/` with `~/.local/bin/temple-sbx` pointing at it, needs no root, and checks KVM access. Running it again upgrades.
- [ ] Upgrade-safe sandboxes | A running `run` process keeps using the version it started with until the sandbox runs again; unused old versions are deleted.
- [ ] Update checks and docs | Check for a newer release at most once a day, freeze the CLI and settings format (with migration), and document installation, secrets, policy and troubleshooting.
- [ ] Security review | Regression tests for disk image building, `cp` path handling, confinement, DNS/IP egress blocking, SNI/`Host` checks and control socket permissions.

**Release check:** `install.sh` installs on a clean machine without libkrun; upgrading leaves running sandboxes alone until they run again; all security regression tests pass.

## After 1.0

- macOS on Apple Silicon: build against libkrun's HVF backend, sign with `com.apple.security.hypervisor`, and confine `run` and `vmm` with Seatbelt profiles.
- Pause and resume through `krun_vmm_handle_pause` and `_resume`.
- Start sandboxes on login with a systemd user unit.
- Scoped credentials for private Git repositories.
- Local inference inside the VM over virtio-gpu, if performance and the added attack surface are acceptable.

[lifecycle]: ../deps/libkrun/docs/vm-lifecycle.md
[init]: ../deps/libkrun/docs/init.md
[network]: ../deps/libkrun/docs/networking.md
[security]: ../deps/libkrun/docs/security-model.md
[build]: ../deps/libkrun/docs/building.md
[headers]: ../deps/libkrun/include
[goarch]: https://github.com/stacklok/go-microvm/blob/main/docs/ARCHITECTURE.md
[gonet]: https://github.com/stacklok/go-microvm/tree/main/net
