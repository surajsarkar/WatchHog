<pre>
        \   |   /
      - - ( O ) - -
        /   |   \
          __|__
         |     |
         |_____|
          |   |
          |___|
         /     \
        /       \
       /_________\
       |    _    |
       |   | |   |
      _|___|_|___|_
     /_____________\

 _       __      __       __    __                         
| |     / /___ _/ /______/ /_  / /_____ _      _____  _____
| | /| / / __ `/ __/ ___/ __ \/ __/ __ \ | /| / / _ \/ ___/
| |/ |/ / /_/ / /_/ /__/ / / / /_/ /_/ / |/ |/ /  __/ /    
|__/|__/\__,_/\__/\___/_/ /_/\__/\____/|__/|__/\___/_/     

</pre>
  
<div align="center">
**A low-overhead, highly concurrent system monitor and alerting daemon.**
</div>

---

Watchtower is a highly concurrent, low-overhead system monitor and alerting daemon built in Go. It tracks CPU usage, memory consumption, and identifies specific resource-hogging processes in real-time.

Unlike traditional monitors that only provide dashboards, Watchtower includes an alerting engine and a structured historical log designed for "time-travel" debugging—allowing you to see exactly which process crashed your server at 3:00 AM.

## Architecture

Watchtower is designed as a strict Client-Server model, compiled into a single binary for effortless deployment.

```text
  +-----------------------------------------------------------------------------+
  |                              WATCHTOWER BINARY                              |
  +-----------------------------------------------------------------------------+
               |                                                 |
      [ watchtower daemon ]                             [ watchtower ui ]
               |                                                 |
               v                                                 v
  +-------------------------+                     +-----------------------------+
  |      PRODUCERS          |                     |       BUBBLE TEA TUI        |
  |  (CPU/Mem Goroutines)   |                     |                             |
  +-------------------------+                     |  +-----------------------+  |
               |                                  |  |   Live Dashboard      |  |
               | chan ResourceSnapshot            |  +-----------------------+  |
               v                                  |              ^              |
  +-------------------------+                     |              | (HTTP GET)   |
  |     ORCHESTRATOR        |                     |              v              |
  |  (Threshold Evaluation) |                     |  +-----------------------+  |
  +-------------------------+                     |  |   Replayer Tab        |  |
    |          |          |                       |  +-----------------------+  |
    |          |          |                       |              ^              |
    |          |          v                       +--------------|--------------+
    |          |   +-------------------+                         |
    |          |   |    API SERVER     | <=======================+
    |          |   | (127.0.0.1:9099)  | 
    |          |   +-------------------+
    |          v
    |   +-------------------+
    |   | JSONL APPEND LOG  | <==================================+ (File Read)
    |   | (watchtower.jsonl)|
    |   +-------------------+
    v
  +-------------------------+
  |    NOTIFIER ENGINE      |
  | +---------------------+ |
  | | Console Plugin      | |
  | | Email Plugin (Soon) | |
  | +---------------------+ |
  +-------------------------+
```

## Features

- **Decoupled Daemon**: Runs headlessly in the background. If the UI crashes, monitoring never stops.
- **Concurrent Polling**: Uses isolated goroutines to read OS metrics via `gopsutil` without blocking the main event loop.
- **Time-Travel Debugging**: Writes a continuous `JSONL` state file. You can replay these logs in the TUI to scrub backward in time and locate resource spikes.
- **Pluggable Notifications**: Go Interfaces make it trivial to drop in new alert methods (Slack, Email, PagerDuty).
- **Local IPC**: Exposes a lightweight HTTP server on `127.0.0.1` so the UI can fetch state without directly reading daemon memory.

## Usage

### 1. Start the Daemon
Run the daemon in the background to start monitoring your system and enforcing thresholds.
```bash
./watchtower daemon
```

### 2. Launch the UI
In a separate terminal session, launch the dashboard to visualize the daemon's live metrics.
```bash
./watchtower ui
```
*Use the `Tab` key to cycle between the Live Dashboard, the Replayer, and Settings.*
