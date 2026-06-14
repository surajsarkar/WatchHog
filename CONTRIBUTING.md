# Contributing to Watchtower

We welcome contributions to Watchtower! This guide will help you understand the architecture and how to contribute to the project.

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
  | | Slack/Email Plugin  | |
  | +---------------------+ |
  +-------------------------+
```

### Detailed Component Architecture

Here is a detailed breakdown of how the different components and packages interact:

```mermaid
graph TD
    subgraph Daemon [Daemon - internal/daemon/]
        O[Orchestrator<br/>orchestrator.go]
        A[API Server<br/>api_server.go]
        L[Log Rotator & GC<br/>orchestrator.go]
    end

    subgraph Metrics [Metrics - internal/metrics/]
        P[Producer<br/>producer.go]
        G[gopsutil]
    end

    subgraph Models [Models - internal/models/]
        M[Data Structures<br/>models.go]
    end

    subgraph Notifiers [Notifiers - internal/notifiers/]
        S[Slack Plugin<br/>slack.go]
        E[Email Plugin<br/>email.go]
    end

    subgraph UI [TUI - internal/ui/]
        D[Dashboard Model<br/>dashboard.go]
        Set[Settings Model<br/>settings.go]
    end

    P -- Reads OS stats --> G
    P -- Sends ResourceSnapshot --> O
    O -- Checks thresholds --> M
    O -- Triggers alerts --> S
    O -- Triggers alerts --> E
    O -- Writes history.jsonl --> L
    A -- Exposes /config & /metrics --> O
    D -- Fetches snapshot via GET (Gob Binary) --> A
    Set -- Mutates config via POST (JSON) --> A
```

## How to Contribute
1. **Fork and Clone**: Fork the repository and clone it to your local machine.
2. **Setup**: Run `go mod tidy` to ensure all dependencies are installed.
3. **Build**: Run `go build -o watchtower ./cmd/watchtower` to compile the binary.
4. **Unit Tests**: Run the unit test suite via `go test ./... -v -race`.
5. **E2E Metrics Validation**: If modifying metric logic, run the continuous E2E validator (`go run e2e_tests/validator/main.go`) to ensure parity with native Linux commands. See `TESTING.md` for details.
6. **Manual Test**: Run `./watchtower daemon` in one terminal and `./watchtower ui` in another to visually test your changes.
7. **Submit a PR**: Create a pull request with a detailed description of your changes.

### Commit Message Guidelines

We follow the [Conventional Commits](https://www.conventionalcommits.org/) standard. A well-structured commit message helps automate release notes and makes the git history readable.

**Format:**
```text
<type>(<scope>): <subject>

<body>
```

**Types:**
- `feat`: A new feature
- `fix`: A bug fix
- `docs`: Documentation only changes
- `style`: Changes that do not affect the meaning of the code (white-space, formatting, etc)
- `refactor`: A code change that neither fixes a bug nor adds a feature
- `perf`: A code change that improves performance
- `test`: Adding missing tests or correcting existing tests
- `chore`: Changes to the build process or auxiliary tools and libraries

**Scopes (optional but recommended):**
- `ui`: Changes specifically impacting the Bubble Tea TUI
- `daemon`: Changes impacting the background orchestrator or metrics polling
- `api`: Changes to the internal HTTP server
- `notifiers`: Changes to Slack, Email, or Console alerting

**Example:**
```text
feat(ui): add time-travel pause functionality

- Add 'p' keybinding to pause live metric polling
- Add red border indicator when time-travel is active
```

### Adding New Features
- **Notifiers**: To add a new notification plugin (e.g., PagerDuty, Discord), implement the `Notifier` interface in `internal/notifiers/`.
- **Metrics**: To capture new system metrics, update the `ResourceSnapshot` struct in `internal/models/models.go` and the polling logic in `internal/metrics/producer.go`.
- **UI**: UI components are built using the [Bubble Tea](https://github.com/charmbracelet/bubbletea) framework. Modify the models in `internal/ui/`.
