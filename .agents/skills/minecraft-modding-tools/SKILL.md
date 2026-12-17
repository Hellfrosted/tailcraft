---
name: minecraft-modding-tools
description: Use when the user invokes /skill:minecraft-modding-tools or asks for MMT (Noisemaker111/minecraft-modding-tools), ModPackToolKit (Hellfrosted/ModPackToolKit), pack jar/dependency/conflict scanning, crash-log mod attribution, or dependency-aware mod bisection — source-built diagnostics alongside this modpack's receipt/fence process.
---

# Minecraft modding diagnostics (MMT + ModPackToolKit)

Both tools are supplementary diagnostics for this pack (NeoForge 1.21.1). They do not replace `tools/check.py`, `tools/receipt.py`, or the pack's boot/client gates. Use source-built binaries only; never fetch a release asset.

## Upstream sources and binaries

### Minecraft Modding Tools (MMT)

- Source: `https://github.com/Noisemaker111/minecraft-modding-tools` at `/home/debian/dev/minecraft-modding-tools`. Fetch and use the latest upstream commit: `git -C /home/debian/dev/minecraft-modding-tools fetch origin && git -C /home/debian/dev/minecraft-modding-tools pull --ff-only`.
- Build from source with Java 25: `cd /home/debian/dev/minecraft-modding-tools && ./mmt package` (runs `java tools/cli/Bootstrap.java . package --json`).
- Before use, fetch the latest upstream commit and rebuild if the source changed or the JAR is missing. Record the build's JAR size and checksum.
- MMT is treated as a read-only upstream tool: do not edit its source to work around a result; apply pack-side fixes only when the user asks or a work order directs.

### ModPackToolKit

- Source: `https://github.com/Hellfrosted/ModPackToolKit` at `/home/debian/dev/modpack-toolkit` (no release tags upstream; version `0.1.0`, GPL-3.0). Fetch and use the latest upstream commit: `git -C /home/debian/dev/modpack-toolkit fetch origin && git -C /home/debian/dev/modpack-toolkit pull --ff-only`.
- Build the CLI-only static binary from source (no CGO/GUI/X11):
  `cd /home/debian/dev/modpack-toolkit && CGO_ENABLED=0 go build -tags cli_only -o build/modpacktoolkit .`
  `go.mod` pins Go 1.27.5; with an older installed Go, let `GOTOOLCHAIN=auto` fetch the toolchain.
- Before use, fetch the latest upstream commit and rebuild if the source changed or the binary is missing. Record the build's binary size and checksum.
- **Local modifications are allowed for this tool:** modify the ModPackToolKit source as you see fit to fit the situation better — add checks the pack needs, fix false positives, adjust report fields or output — then rebuild the CLI binary and record what changed, why, and the new checksum. Keep the modified source checkout outside the pack repo; do not commit GPL source or binaries into the pack repository.

## Choosing and running the tool

### Use MMT for

- `start-check` for fast loader/mixin startup checks; `pack-check` for jar/loader/dependency/conflict or world-reopen checks.
- `mixin-check`/`data-check` for targeted jars; `why` to find the first real error in a log; `perf` and spark for profiling; `compile`/`fast` for source-level diagnostics.
- Check current syntax with `./mmt help` and the tool's own `help` output; flags vary by command. Invoke via `java -jar build/distributions/mmt.jar ...` or the `./mmt` wrapper.

### Use ModPackToolKit for

- Static pack inventory and dependency/conflict checks across a mods folder, Prism/MultiMC/CurseForge zip, or `.mrpack`: duplicate mod IDs or files, missing required deps, ambiguous embedded providers, incompatible/breaks conflicts, version-range evaluation, loader/game-version mismatch, manifest hash mismatches, unsafe declared paths, unreferenced mods, and hanging libraries (detected libraries with no transitive dependents).
- Log and crash attribution: scans `<root>/logs/*.log` (newest 50, 8 MiB tail each) and `<root>/crash-reports/*.txt` and ties error lines or `Mod ID:`/`Mod File:` fields to scanned mods. Point `scan` at the instance/server root containing `logs/` and `crash-reports/` when you want attribution; pointing at only `mods/` skips logs.
- Dependency-aware crash bisection (GUI/manual-launch flow): moves suspect jars in/out across launch rounds, keeps dependents and required mods pinned, writes `journal.json` before the first move, and restores jars on every exit path. Run bisection on a throwaway copy, never on authoritative private inputs or a running test server; if a run is interrupted, recover with `modpacktoolkit -recover <instance-or-mods-dir>`.
- Typical invocation: `build/modpacktoolkit scan <path> -json` prints exactly one JSON document on stdout (diagnostics on stderr). Add `-md` for Markdown, `-out report.json|report.md` to write a file, `-online` for Modrinth SHA-1 identity/title/category enrichment, `-updates` for newer Modrinth releases (requires online), `-curseforge` for CurseForge fingerprint matching (needs `CURSEFORGE_API_KEY`; `MODRINTH_TOKEN` for private/draft access). Prefer environment keys; never write secrets into reports or the repo. `build/modpacktoolkit version` prints the version.
- Exit codes: `0` clean, `1` usage/scan error, `2` scan completed but found error-severity problems (still read the JSON/report). In CLI-only builds use `scan` (or `-cli`); never try to open the Fyne GUI on a headless Debian agent machine.
- Limits: jar-in-jar inspection is one level deep; logs are a static snapshot (no live tailing); online deps from Modrinth are not merged into resolution; no mixin/config editing or auto-fix; no execution of the game — combine with fresh boot/client tests for gameplay proof.
- `MODPACKTOOLKIT_PROFILE=1` starts pprof on `localhost:6060`; leave it unset unless profiling the tool.

## Profiling and crash triage

- Normal Spark background profiling starts after the server is up and misses mod-loading time. For boot profiling, enable ModernFix's launch profiler in the test instance only: set `mixin.feature.spark_profile_launch=true` in `config/modernfix-mixins.properties` and start Java with `-Dmodernfix.profileSaveToFile=true`; wait for the log line confirming the profile was written (export can take longer than the server stop timeout) before stopping. Find the resulting `.sparkprofile` (typically `profile-launch.sparkprofile` in the run directory). Enable `backgroundProfiler` in `config/spark/config.json` only when a post-boot runtime profile is wanted.
- When reading a `.sparkprofile`, separate launch/mod-loading phases from post-`Done` ticks and attribute self-time samples by thread and method. Strip hidden-class `$$Lambda/0x...` suffixes before matching class names to mod JARs. Vanilla/platform classloading and resource reload often dominate and hide mod-specific work nested under vanilla method names.
- For a live hang or crash, the watchdog crash report's thread dump (`Server thread` state and full stack) is authoritative: read the transformed stack (`TRANSFORMER/<mod>@...`) and mixin chain rather than only the headline exception or first log line. Static log attribution can miss live thread dumps; an unexpected watchdog exit or a `Can't keep up!` tick stall means the test is not a clean pass.

## Rules for this repository

- Capture evidence through `python3 tools/receipt.py --label "..." -- COMMAND`. Record what was tested and what remains untested.
- Heavy JVM rule: one heavy JVM at a time under `run/candidate-intake/.runtime.lock` with `MemAvailable >= 11 GiB`; this applies to MMT game launches/profiling and client/server boots, not to a standalone ModPackToolKit scan. Use `/var/opencode-tmp/` or gitignored scratch for tool runs/copies; never commit test artifacts, reports, downloaded mod files, or third-party sources.
- On the Debian agent, launch long-running boots, profilers, and file servers through `systemd-run --user --unit=<name> --collect -- ...` so a T3 restart does not kill the process group; record the unit name, wait for an explicit readiness marker in the log instead of fixed sleeps, and check/stop the unit before declaring the host idle.
- Never modify pack inputs, configs, or lockfiles based only on a tool suggestion (MMT or ModPackToolKit). Apply changes only when the user asks (or a work order directs), then sync tracked overrides/private inputs, hashes, and verification per AGENTS.md.
- A tool finding is a lead, not gameplay proof: verify against the pinned JARs/configs and a fresh boot or client test as the claim requires.
- For client joins, use the LAN address and TCP+UDP on the game port (Sable), never Tailscale; leave workstation testing for the user unless asked.
- When the user authorizes workstation testing, time-box it, verify LAN reachability and TCP+UDP firewall rules on the game port (plus TCP for any file server) before launch, keep watching the server process/timeline/exit marker during the session rather than only the join line, and stop servers/file servers and release the workstation immediately when testing ends or crashes.
