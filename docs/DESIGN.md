# temple-sbx design

> Target design. See [ROADMAP.md](ROADMAP.md) for implementation milestones.

## Goals

`temple-sbx` is an open-source alternative to Docker Sandboxes (`sbx`) for running AI coding agents locally inside `libkrun` microVMs.

Everything inside the VM (the agent, installed packages, and guest root) is treated as untrusted. Isolation, network access, and credentials are enforced on the host.

## Usage

Targets are `codex`, `claude`, and `shell`.

```sh
# Run (foreground, reuses sandbox by name or workspace; --rm deletes on exit)
temple-sbx run codex ~/projects/example
temple-sbx run claude .
temple-sbx run shell
temple-sbx run --rm codex ~/projects/example
temple-sbx run -d codex ~/projects/example -- exec "fix the tests"

# Background & lifecycle
temple-sbx create --name demo codex ~/projects/example
temple-sbx run -d --name demo
temple-sbx run --name demo
temple-sbx ls
temple-sbx inspect demo
temple-sbx exec -it demo bash
temple-sbx stop demo
temple-sbx rm demo

# Copy files in and out (works even when not running)
temple-sbx cp demo:/home/agent/workspace ./review
temple-sbx cp ./README.md demo:/home/agent/workspace/

# Network allowlist & host-side secrets
temple-sbx policy allow network github.com
temple-sbx policy rm network example.com
temple-sbx policy log
temple-sbx secret set openai
temple-sbx secret set anthropic
```

- `ls` shows each agent as `working`, `waiting for input`, `exited` or `stopped`. A sandbox stops when its agent exits or on `stop`; `run --name` boots it again. Arguments after `--` go to the agent.
- Without a path, `run` copies `.` (refusing `~` and `/`); `create` starts empty.
- Inside the VM, the guest runs `ubuntu:24.04` as `agent` (UID 1000) with passwordless `sudo` and agent permission prompts disabled (`codex --dangerously-bypass-approvals-and-sandbox` / `claude --dangerously-skip-permissions`)

## Architecture & Security

- **No daemon:** Each running sandbox is one detached `temple-sbx` process (networking, credentials, the agent session; your terminal connects to it) and its `vmm` child (`libkrun` / KVM). If either dies, the other exits.
- **No host mounts:** Workspaces live on a private `virtio-blk` disk (`/home/agent/workspace`). Project files are copied in (excluding `.git/hooks` and known secrets) and never mounted from the host. `cp` never mounts guest disks on the host kernel, skips `.git/hooks` in both directions and rejects path/symlink escapes.
- **Default-deny networking:** All traffic goes over `virtio-net` through the `run` process (no TSI). Only allowlisted domains are permitted; private, loopback, and metadata IPs are always blocked, except a host model server you configure explicitly.
- **Host-side secrets:** The guest only gets placeholder tokens. The `run` process terminates TLS with a per-sandbox CA and swaps in real credentials only for approved API hosts.
- **Host confinement:** Both `run` and `vmm` run inside confined namespaces with syscall/resource limits and `vmm` only gets `/dev/kvm` and its disk images. Startup fails closed if any protection fails.

## Installation

Install directly from GitHub (`install.sh` downloads the matching release binary and `libkrun` runtime for your OS/arch into `~/.local` with no root required):

```sh
curl -fsSL https://github.com/giuliog97/temple-sbx/releases/latest/download/install.sh | sh
```
