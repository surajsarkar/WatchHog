<div align="center">
<img src="docs/assets/logo.svg" width="72" alt="WatchHog">

<pre>
██     ██   █████   ████████   ██████  ██   ██  ██   ██   ██████    ██████ 
██     ██  ██   ██     ██     ██       ██   ██  ██   ██  ██    ██  ██      
██  █  ██  ███████     ██     ██       ███████  ███████  ██    ██  ██   ███
██ ███ ██  ██   ██     ██     ██       ██   ██  ██   ██  ██    ██  ██    ██
 ███ ███   ██   ██     ██      ██████  ██   ██  ██   ██   ██████    ██████ 
</pre>

**A low-overhead, highly concurrent system monitor and alerting daemon.**
</div>

---

WatchHog is a highly concurrent, low-overhead system monitor and alerting daemon built in Go. It tracks CPU usage, memory consumption, and identifies specific resource-hogging processes in real-time.

Unlike traditional monitors that only provide dashboards, WatchHog includes an alerting engine and a structured historical log designed for "time-travel" debugging, allowing you to see exactly which process crashed your server at 3:00 AM.

<p align="center">
  <img src="./reviews.svg" alt="Reviews Carousel" width="100%">
</p>

## Table of Contents
- [The Origin Story](#the-origin-story)
- [Features](#features)
- [Installation](#installation)
- [Advanced Search Engine](#advanced-search-engine)
- [Contributing](#contributing)
- [Usage](#usage)

## The Origin Story

WatchHog was born out of sheer frustration. Working at a startup with a resource-constrained 8GB testing EC2 instance, we kept experiencing random memory spikes that would lock up the server completely. We’d be forced to hard-restart it, losing all our testing data in the process.

We enabled AWS CloudWatch and eventually tried Prometheus, but we hit a wall. They provided beautiful dashboards showing *that* memory was spiking, but they gave us absolutely no clue as to *what specific process* was actually causing the hog. 

Out of desperation, I wrote a crude polling script that would monitor the instance and, upon crossing a threshold, fire an email to the dev team with a log of the top resource-consuming processes. It instantly solved our problem and helped us catch the memory leaks. 

WatchHog is the structured, open-source, compiled Go version of that life-saving script, built so no other team has to blindly guess what is crashing their servers at 3:00 AM.

## Features

- **Decoupled Daemon**: Runs headlessly in the background. If the UI crashes, monitoring never stops.
- **Concurrent Polling**: Uses isolated goroutines to read OS metrics via `gopsutil` without blocking the main event loop.
- **Network & Socket Monitoring**: Catch DB connection pool leaks and rogue network hogs instantly. Tracks global network bandwidth (TX/RX) and injects open socket counts (`SOCKETS`) directly into the process table for root-cause analysis.
- **Disk Space Monitoring**: Tracks explicit disk partitions to prevent storage exhaustion.
- **Hierarchical Process Inspector**: View a unified process tree to identify parent-child relationships and see detailed execution metrics like Uptime, User/Sys CPU Time, and Threads.
- **Advanced Query Engine**: The TUI includes a powerful search bar with a built-in query language. Stack filters like `@cpu:>10 @mem:<50 @user:root` with instant autocomplete to isolate exact processes in milliseconds.
- **Dynamic Hot-Swapping**: Update thresholds, notification cooldowns, and polling intervals via the UI; the daemon applies changes instantly via a local API without dropping a tick.
- **Persistent State**: On first run, WatchHog creates `~/.watchhog/` in your home directory for config and logs.
- **Log Rotation & GC**: Historical JSONL logs are automatically capped at 5MB, rotated, and cleaned up by a Garbage Collector after a configurable retention period.
- **Time-Travel Debugging**: Writes a continuous `JSONL` state file. You can replay these logs in the TUI to scrub backward in time and locate resource spikes.
- **Alert Fatigue Prevention**: Built-in Alert Cooldown engine mutates notifications per category to prevent spam.
- **Pluggable Notifications**: Go Interfaces make it trivial to drop in new alert methods (Slack, Email).
- **Integrated Profiling**: Exposes robust `net/http/pprof` endpoints (`/debug/pprof/`) for real-time CPU and Memory profiling. It can be toggled dynamically from the UI or via the `--profile` CLI flag.

## Installation

WatchHog provides an automated installation script that detects your OS/Arch, downloads the latest compiled binary, configures it as a background systemd service, and sets up terminal aliases for immediate use.

Currently, the install script only supports Linux (x86_64 and arm64).

```bash
curl -sSL https://raw.githubusercontent.com/surajsarkar/watchtower/main/install.sh | sudo bash
```

Upon successful installation, the daemon will automatically start polling in the background. You can open the live dashboard by simply typing:

```bash
wtop
```

## Advanced Search Engine

The UI includes a highly-robust, stackable query engine built directly into the search bar. This allows you to filter processes using precise bounded constraints. Start typing `@` to trigger the autocomplete suggestion menu. Use the `Up/Down` arrow keys to cycle options, and `Tab` to accept a suggestion.

### Supported Operators
- `@user:` — Filter by process owner (e.g. `@user:root`)
- `@cpu:>` / `@cpu:<` — Filter by CPU percentage (e.g. `@cpu:>10 @cpu:<50`)
- `@mem:>` / `@mem:<` — Filter by Memory percentage (e.g. `@mem:>5.5`)
- `@mb:>` / `@mb:<` — Filter by resident RAM in Megabytes (e.g. `@mb:>500`)
- `@pid:` — Jump to an exact Process ID (e.g. `@pid:1234`)

### Stacking Constraints
The query engine applies implicit AND logic across space-separated terms. You can instantly isolate heavy-hitting anomalies by chaining them:
`@user:root @cpu:>10 @mb:>1000`

*Note: Entering standard text without an `@` prefix will default to a fuzzy substring match across both the `Name` and `User` columns.*

## Contributing

Interested in contributing? Check out our [Contributing Guide](CONTRIBUTING.md) for detailed architecture diagrams and instructions on how to extend the tool.

## Usage

On first run, WatchHog creates `~/.watchhog/` in your home directory and stores `config.json` and `history.jsonl` there.

### 1. Start the Daemon
Run the daemon in the background to start monitoring your system and enforcing thresholds.
```bash
./watchhog daemon
```
*(To enable live performance profiling, run with the `--profile` flag).*

### 2. Launch the UI
In a separate terminal session, launch the dashboard to visualize the daemon's live metrics.
```bash
./watchhog ui
```
*Use the `Tab` key to cycle between the Live Dashboard, the Replayer, and Settings.*

### 3. Profiling (Optional)
If you ever need to inspect WatchHog's own CPU or memory usage, enable profiling in the Settings UI (or start the daemon with `--profile`) and use Go's standard `pprof` tool:
```bash
go tool pprof -http=:8080 http://127.0.0.1:9099/debug/pprof/heap
```
