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

## The Origin Story

Watchtower was born out of sheer frustration. Working at a startup with a resource-constrained 8GB testing EC2 instance, we kept experiencing random memory spikes that would lock up the server completely. We’d be forced to hard-restart it, losing all our testing data in the process.

We enabled AWS CloudWatch and eventually tried Prometheus, but we hit a wall. They provided beautiful dashboards showing *that* memory was spiking, but they gave us absolutely no clue as to *what specific process* was actually causing the hog. 

Out of desperation, I wrote a crude polling script that would monitor the instance and, upon crossing a threshold, fire an email to the dev team with a log of the top resource-consuming processes. It instantly solved our problem and helped us catch the memory leaks. 

Watchtower is the structured, open-source, compiled Go version of that life-saving script—built so no other team has to blindly guess what is crashing their servers at 3:00 AM.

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
               | chan ResourceSnapshot            |  |    (Search/Filter)    |  |
               v                                  |  +-----------------------+  |
  +-------------------------+                     |              ^              |
  |     ORCHESTRATOR        |                     |              | (HTTP GET)   |
  |  (Threshold Evaluation) |                     |              v              |
  +-------------------------+                     |  +-----------------------+  |
    |          |          |                       |  |   Settings Tab        |  |
    |          |          |                       |  | (Hot-Swap Thresholds) |  |
    |          |          v                       |  +-----------------------+  |
    |          |   +-------------------+          |              ^              |
    |          |   |    API SERVER     | <=======================+ (HTTP POST)  |
    |          |   | (127.0.0.1:9099)  |          |                             |
    |          |   +-------------------+          |  +-----------------------+  |
    |          v                                  |  |   Replayer Tab        |  |
    |   +-----------------------+                 |  +-----------------------+  |
    |   |     LOG ROTATOR       |                 |              ^              |
    |   | (~/.watchtower/       |                 +--------------|--------------+
    |   |   history.jsonl)      | <==============================+ (File Read)
    |   +-----------------------+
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
- **Live Search & Filter**: The TUI includes a Vim-friendly search bar to instantly isolate target processes and workers.
- **Dynamic Hot-Swapping**: Update thresholds and polling intervals via the UI; the daemon applies changes instantly via a local API without dropping a tick.
- **Persistent State**: Configurations and logs are cleanly stored in `~/.watchtower/`.
- **Log Rotation**: Historical JSONL logs are automatically capped at 5MB and rotated with timestamps to prevent disk exhaustion.
- **Time-Travel Debugging**: Writes a continuous `JSONL` state file. You can replay these logs in the TUI to scrub backward in time and locate resource spikes.
- **Pluggable Notifications**: Go Interfaces make it trivial to drop in new alert methods (Slack, Email, PagerDuty).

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
