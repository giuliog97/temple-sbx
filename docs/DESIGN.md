# temple-sbx design

How temple-sbx is meant to work and why. The steps to build it are in [ROADMAP.md](ROADMAP.md).

## What it is

temple-sbx runs AI coding agents like Codex and Claude Code inside libkrun microVMs. An agent can run any code, and it can be tricked by a prompt injection, so it's treated as untrusted. The Go CLI on the host decides what the agent can see and reach.

## How it's used

It works like Docker. `codex` and `claude` play the role of images, and every sandbox has a name, like a container. You can run as many Codex sandboxes as you want.

```
temple-sbx run codex --dir ~/demo            # start Codex in a VM, in the foreground
temple-sbx run codex --dir ~/demo -- /bin/sh # same VM, but a shell instead of Codex

temple-sbx create --name research codex      # a sandbox that keeps running
temple-sbx attach research                   # talk to the agent, give it tasks, detach
temple-sbx ls                                # your sandboxes and what their agents are doing
temple-sbx stop research                     # the VM stops, its files are kept
temple-sbx start research                    # boots it again, also after a reboot
temple-sbx rm research
```

Inside the VM the agent runs with all its own permission prompts turned off (Codex with `danger-full-access` and `approval_policy = never`, Claude Code with bypass permissions). The VM is what keeps it in check, so the agent can do whatever it wants inside it.

`temple-sbx ls` shows what each sandbox's agent is doing: `working`, `waiting for input`, `exited` (the agent quit or crashed, so the VM stopped) or `stopped`. Both agents can run a command when they finish a turn (Codex's `notify` setting, Claude Code's `Stop` and `Notification` hooks); inside the VM that command tells the helper, which can also show a desktop notification on the host.

This is the same idea as the sandboxes built into Claude Code and Codex, which run the agent's commands with a writable work folder and a network proxy with an allowlist. The difference is that their sandboxes only wrap the commands the agent runs, while the agent itself, its tools and MCP servers run outside. Here the whole agent is inside the VM.

### The folder

A sandbox can get one folder from the host, but it doesn't have to. The folder is dedicated to the agent: an empty folder, or one with data you want it to work on. It's not the project you're developing in yourself. The agent's results end up as files in that folder, where you pick them up on the host.

Inside the VM the folder keeps its name under the agent's home, so `~/demo` becomes `/home/agent/demo`. The agent's user is called `agent`, never your host username. Without a folder, everything the agent does stays inside the VM.

One thing to keep in mind: if you open an agent's folder in VS Code and mark it as trusted, VS Code may run tasks the agent wrote. Treat the folder as untrusted content.

### Agents and images

`codex` and `claude` aren't images someone publishes. They're recipes: a plain base image plus the agent's official release binary. The host downloads the binary, checks it, adds the `agent` user and prepares a root filesystem once. That prepared root filesystem is cached, like a locally built image, and each new sandbox gets its own cheap copy of it (using reflinks where the filesystem supports them). When the agent releases a new version, a new root filesystem is prepared. Any other OCI image works too.

Each sandbox keeps its own copy until it's removed, so packages the agent installs are still there next time.

### Local models

An agent can also use a model that runs on your own machine instead of a cloud API. The model server (Ollama, llama.cpp, vLLM, …) runs on the host, and the agent in the VM connects to it. The sandbox gets one exception to its network rules: it can reach that one model server, and nothing else local. No login or credential proxy is needed, and nothing leaves your machine.

The model doesn't run inside the VM, because libkrun has no real GPU passthrough. Its GPU device is a virtual GPU whose calls are translated on the host by virglrenderer. That gives Vulkan but no CUDA or ROCm, it's slower than running on the host, and the translation code running on the host is a lot of extra attack surface for an untrusted guest. On the host, the model server gets the GPU directly.

### No central daemon

There's no background service that has to be installed or running. Instead, each running sandbox has its own helper process, like `conmon` does for Podman containers. The `temple-sbx` commands you type only start a helper or talk to one through a socket in the sandbox's directory, and then exit.

The helper is started detached from your terminal: in its own session (`setsid`), with its output going to a log file. So closing the terminal doesn't stop it, and the agent keeps working, with its network, after the CLI is gone:

```
systemd (your user session)
 └─ temple-sbx helper "research"   no terminal; network stack, allowlist, credential
     │                              proxy, the agent's terminal, control socket
     └─ temple-sbx vmm "research"  only runs libkrun (krun_vmm_run)
         └─ microVM: krun-init → codex
```

libkrun runs in a child process of its own because `krun_vmm_run` takes over the process it runs in and ends it when the VM powers off. The two processes are connected by a socket pair for the network (`krun_net_device_new_unixstream_fd`) and by krun-init's control socket.

Two limits: if systemd-logind is set to kill user processes on logout (`KillUserProcesses=yes`, off by default on most distros), helpers stop when you log out unless lingering is enabled. And nothing survives a reboot; the sandbox stays on disk and `temple-sbx start` boots it again.

## Security

libkrun's `docs/security-model.md` makes one point that drives most of the design: the VM alone doesn't protect the host. Devices like virtio-fs are run by the VMM process on the host, with that process's permissions. If the guest finds a bug in one of them, it gets whatever the VMM process can access. So both host processes of a sandbox, the helper and the VM's process, have to be locked down. The helper counts too, because its network stack handles every packet the guest sends.

What temple-sbx does about each risk:

- **Escaping through a device.** Only attach the devices a sandbox needs. Run the helper and the VM's process in their own namespaces, as an unprivileged user, with `pivot_root` so the only host files they can see are their sandbox's root filesystem and folder.
- **Stealing secrets.** Real secrets never go into the VM. See [Credentials](#credentials).
- **Sending data out.** The VM has no direct internet access. Everything goes through the helper, which only lets through hosts on the sandbox's allowlist and logs every request. By default the allowlist only contains the agent's own API. You add other hosts per sandbox, like `github.com` or `pypi.org`. Local and private addresses, including cloud metadata IPs, are always blocked. The only exception is a model server on the host, if you set one up (see [Local models](#local-models)). An allowed host can still be used to leak data, so allowlists should stay short.
- **Using up the machine.** Limit CPUs and memory for the VM, and file descriptors, memory and processes for the helper and the VM's process.
- **Failing open.** If temple-sbx can't set up one of these protections, the sandbox doesn't start. It never falls back to running with less isolation.

### Credentials

All secrets stay with the Go CLI on the host:

- The agent's login. Both kinds are supported: an API key, or a subscription login (ChatGPT for Codex, Claude for Claude Code). Subscription logins include refresh tokens; the host refreshes them, the VM never sees them. You choose where the login comes from: reuse the one the agent already has on your host, or log in with `temple-sbx login`, which stores it separately.
- No access to your GitHub or other git hosting accounts. git inside the VM is only used locally. The agent can still clone public repos if you allow the host.
- Anything else, like SSH keys, npm or cloud credentials. Never copied in, never mounted.

The agent still needs something that looks like a login, so temple-sbx gives it fake values: environment variables and login files with placeholder tokens. When the agent sends a request to its API, the helper swaps the placeholder for the real token. To do that for HTTPS, the helper decrypts the traffic using a certificate authority that it creates for that sandbox and that only that VM trusts.

Agent settings like `AGENTS.md`, `CLAUDE.md` or skills are copied in one by one from an allowlist. The whole `~/.codex` or `~/.claude` directory is never shared.

## Design choices

- **Network: virtio-net with a Go network stack, not TSI.** With TSI the VMM opens sockets for the guest using its own host network access, and in `AF_UNIX` mode the guest can reach sockets on the host. With virtio-net, every packet goes through Go code (gvisor-tap-vsock), where the allowlist and credential proxy live.
- **Two processes per sandbox.** The helper runs the Go parts, and libkrun runs in a child process, because `krun_vmm_run` takes over its process. See [No central daemon](#no-central-daemon).
- **Files: virtio-fs** for the root filesystem and the folder, with the helper locked down so it can't see anything else.
- **Talking to the agent: krun-init's control channel** over vsock, not the VM console. That's what makes attach and detach possible.
