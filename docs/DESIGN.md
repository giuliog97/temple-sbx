# temple-sbx design

temple-sbx runs AI coding agents like Codex and Claude Code inside libkrun microVMs. An agent can run any code and can be tricked by prompt injection, so it's treated as untrusted. The Go CLI on the host decides what it can see and reach.

Claude Code and Codex have their own sandboxes, but those only wrap the commands the agent runs. Here the whole agent, with its tools and MCP servers, runs inside the VM.

## Usage

It works like Docker: `codex` and `claude` are the images, and each sandbox has a name.

```
temple-sbx run codex --dir ~/demo            # Codex in a VM, in the foreground
temple-sbx run codex --dir ~/demo -- /bin/sh # a shell instead of Codex

temple-sbx create --name research codex      # a sandbox that keeps running
temple-sbx attach research                   # talk to the agent, then detach
temple-sbx ls                                # sandboxes and what their agents are doing
temple-sbx stop research                     # stop the VM, keep its files
temple-sbx start research                    # boot it again, also after a reboot
temple-sbx rm research
```

The agent runs with its permission prompts turned off (Codex with `danger-full-access` and `approval_policy = never`, Claude Code with bypass permissions). The VM is the boundary, so inside it the agent can do anything.

`ls` shows each agent's state: `working`, `waiting for input`, `exited` or `stopped`. The first two come from Codex's `notify` setting and Claude Code's `Stop` and `Notification` hooks, which tell the helper when a turn ends.

## The folder

A sandbox can get one folder from the host, or none. It's a folder dedicated to the agent, empty or with data to work on, not your own project. The agent's results end up there.

Inside the VM it keeps its name under the agent's home: `~/demo` becomes `/home/agent/demo`. The guest user is always `agent`, never your host username.

Treat the folder's contents as untrusted. For example, if you open it in VS Code and trust it, VS Code may run tasks the agent wrote.

## Agent images

`codex` and `claude` aren't published images but recipes: a plain base image plus the agent's official release binary and an `agent` user. The result is prepared once and cached. Each sandbox gets its own copy (a reflink where the filesystem supports it), so packages the agent installs stay until the sandbox is removed. A new agent release means a newly prepared image. Any other OCI image works too.

## Local models

A model server on the host (Ollama, llama.cpp, vLLM, …) can be used instead of a cloud API. The sandbox may reach that one server as the only exception to the block on local addresses.

The model doesn't run in the VM because libkrun has no real GPU passthrough. Its virtual GPU (virglrenderer) offers Vulkan but no CUDA or ROCm, is slower, and adds attack surface on the host.

## Processes

There's no daemon. Each running sandbox has its own helper process, like `conmon` for Podman containers. The `temple-sbx` commands only start a helper or talk to it through a socket in the sandbox's directory, then exit.

```
systemd (your user session)
 └─ temple-sbx helper "research"   network stack, allowlist, credential proxy,
     │                              agent terminal, control socket
     └─ temple-sbx vmm "research"  only runs libkrun
         └─ microVM: krun-init
                      └─ codex, started by the helper as agent
```

The helper runs in its own session (`setsid`) and logs to a file, so closing the terminal doesn't stop the agent. libkrun gets a child process of its own because `krun_vmm_run` takes over the process and ends it when the VM powers off.

krun-init can't start its workload as another user, and a process it started can't be attached to later. So the helper starts the agent itself through krun-init's control channel, as `agent`, on a pseudo-terminal it keeps; that's what `attach` connects to. When the agent exits, the helper stops the VM.

Two limits: with `KillUserProcesses=yes` in systemd-logind (off on most distros), helpers stop at logout unless lingering is enabled. And nothing runs after a reboot until you `start` the sandbox again.

## Installing and upgrading

`curl -fsSL <url>/install.sh | sh` installs and upgrades, like Ollama. Each version goes into its own folder, `~/.local/lib/temple-sbx/<version>/`, with the binary and its libkrun and libkrunfw, and `~/.local/bin/temple-sbx` points to the newest one. No root needed.

Running sandboxes keep using the version they started with until they're restarted, so an upgrade never replaces files under them.

## Security

libkrun's [security model](../deps/libkrun/docs/security-model.md) says the VM alone doesn't protect the host: devices like virtio-fs run in the VMM process with its permissions, so a bug in one gives the guest whatever that process can reach. The helper is just as exposed, since it handles every packet from the guest. Both processes are therefore locked down.

- **Escaping through a device.** Only the needed devices are attached. Both processes run in their own user and mount namespaces with `pivot_root`, and can only see their sandbox's files and folder.
- **Leaking data.** The VM has no direct internet. The helper only lets through hosts on the sandbox's allowlist, which by default contains just the agent's API, and logs every request. Local, private and cloud metadata addresses are always blocked.
- **Stealing secrets.** Real secrets never enter the VM (see below).
- **Using up the machine.** CPUs and memory are limited for the VM, and file descriptors, processes and memory for both host processes.
- **Failing open.** If any protection can't be set up, the sandbox doesn't start.

### Credentials

All secrets stay on the host. The agent's login is an API key or a subscription (ChatGPT or Claude), either reused from the host or stored with `temple-sbx login codex` (or `claude`). The host refreshes subscription tokens.

Inside the VM the agent gets placeholder tokens. When it calls its API, the helper swaps in the real token, decrypting HTTPS with a certificate authority made for that sandbox and trusted only by that VM.

The agent has no access to your GitHub or other accounts; git in the VM is local only. SSH keys and other credentials are never copied in. Agent settings like `AGENTS.md`, `CLAUDE.md` or skills are copied in one by one, never the whole `~/.codex` or `~/.claude`.

## Design choices

- **virtio-net with a Go network stack, not TSI.** With TSI the VMM opens sockets for the guest with its own host access, and its `AF_UNIX` mode can reach host sockets. With virtio-net, every packet goes through gvisor-tap-vsock in the helper, where the allowlist and credential proxy live.
- **virtio-fs** for the root filesystem and the folder, with the VMM process confined so it can't see anything else.
- **krun-init's control channel**, not the VM console, to start and talk to the agent, over a vsock device with no TSI flags. That's what makes attach and detach possible and lets the agent run as a non-root user.
