# Multiplayer server benchmark PRD

Dec 24, 2026 · @arthur

## Overview

Build seven multiplayer servers with the same functions: Java, Node.js, Go, Rust, C#, Lua and Python. Then compare their response time, performance and limits under load. A Godot client shows how each server plays. A different program, the load generator, supplies the load.

Use only [Godot 4.8](https://godotengine.org/releases/4.8/) for the client and editor. Write all client code in GDScript, because the web build must work. In M1, make sure that the export templates, transports and addons work on 4.8.

**Goals**

- Measure latency, throughput and resource use of each language in the same conditions.
- Find the maximum load of each server in the battle royale, racing and fighting scenarios.
- Make sure that one command and one recorded configuration can repeat each result.

**Non-goals**

- A game that you can release, with art or content.
- Accounts, payments or anti-cheat functions.
- Cloud autoscale or deployment in more than one region.
- Special optimization of one language above a usual production build.

## Scope and requirements

All seven languages run five scenarios. The first two scenarios measure the network cost without game logic.

| Scenario | Players per match | Tick | Transport | Server work | Load steps |
| --- | --- | --- | --- | --- | --- |
| Echo | 1 | None | WebSocket and UDP | Send each message back | Start at 100 clients; increase until failure |
| Room broadcast | 50 | 20 msg/s per client | WebSocket | Send messages to all clients in the room | Start at 100 clients; increase until failure |
| Fighting | 2 | 60 Hz | UDP and WebSocket | Relay inputs, compare checksums | Start at 100 matches; increase until failure |
| Racing | 16 | 60 Hz | UDP and WebSocket | Car physics, collisions, laps | Add rooms until failure |
| Battle royale | 100 | 20 Hz | UDP and WebSocket | Movement, hits, zone, interest management | Add matches until failure |

| ID | Requirement | Priority |
| --- | --- | --- |
| R1 | All servers use one binary protocol with a version number | Must |
| R2 | All servers use the same simulation rules and constants | Must |
| R3 | A headless load generator operates scripted bots in all scenarios | Must |
| R4 | Servers and load generator record metrics in one format | Must |
| R5 | A Godot client can join and play each game scenario | Must |
| R6 | One command runs a scenario and makes a report | Must |
| R7 | The test setup can add latency, jitter and packet loss | Should |
| R8 | You can set interest management to off in battle royale | Should |
| R9 | The Godot client has a native build (UDP) and a web build (WebSocket) | Must |

## Technical solution

All seven servers use one load generator, one protocol and one metrics format. Thus, the server language is the primary variable.

*Diagram: Same clients and same measurements for every server (benchmark architecture)*

+ Load generator (Go) · Scripted bots, measures RTT
+ Godot client · Playability checks
+ One server under test (highlighted) · Java, Node, Go, Rust, C#, Lua, Python · Network and protocol · Matches and rooms · Game simulation
+ Report builder
+ Load generator (Go) ↔ One server under test: UDP / WS
+ Godot client ↔ One server under test: UDP / WS
+ One server under test → Report builder: server metrics
+ Load generator (Go) → Report builder: client metrics

### Server stacks

| Language | Network libraries | Concurrency model |
| --- | --- | --- |
| Java | Netty (WebSocket and UDP) | Event loops, with one tick scheduler for each match group |
| Node.js | `ws` and the `dgram` module | One process on 1 vCPU, then 4 processes on 4 vCPU |
| Go | `net` and `coder/websocket` | One goroutine for each match, with input channels |
| Rust | `tokio` and `tokio-tungstenite` | One task for each match, with messages |
| C# (.NET) | ASP.NET Core WebSockets and `System.Net.Sockets` | Async tasks, with input channels |
| Lua (LuaJIT) | `luv` for UDP and TCP; select a WebSocket library in M1 | Event loop; one process, then 4 processes |
| Python (CPython 3.12 or later) | `asyncio` datagram protocol and `websockets` | Event loop; one process, then 4 processes (the GIL allows one thread to run Python code) |

### Protocol

Messages are binary and little-endian. Keep each UDP datagram smaller than 1,200 bytes.

| Field | Type | Function |
| --- | --- | --- |
| version | u8 | Reject a build with a different version |
| type | u8 | join, welcome, input, snapshot, event, ping, result |
| flags | u8 | Reliable, fragment |
| session | u32 | Identify the player |
| seq, ack, ack\_bits | 3 × u32 | Keep the order, find lost packets, send again |
| client\_time | u64 | Time in microseconds; the server sends it back |
| server\_proc\_us | u32 | Processing time in the server |

Send joins, events and results again until the receiver acknowledges them. Do not send inputs or snapshots again. Put the last three inputs in each input packet.

### Same simulation results

- Use fixed-point integers. Do not use floats.
- Use one random number generator (xorshift32) with the same seed. Use one constants file.
- In each tick, process the inputs in the sequence of player IDs.
- **Battle royale:** Use a grid for interest management on a 4 × 4 km map. Send only changes from the last acknowledged snapshot.
- **Racing:** The server controls the car physics. The client predicts its car and interpolates other cars.
- **Fighting:** The server relays inputs and compares state checksums. The client does the rollback.

### Metrics and repository

Each second, the servers and load generator write one JSON line. It contains RTT and tick histograms, packets, bytes, errors, CPU, memory and GC pauses.

The repository contains `protocol/`, `servers/{java,node,go,rust,csharp,lua,python}/`, `loadgen/`, `godot-client/`, `scenarios/`, `dashboard/` and `reports/`. Each server is a Docker image with 8 GB of memory. Test each language on 1 vCPU first, then on 4 vCPU. Report the two results separately.

## Modular monolith architecture

Each server is one program and one Docker image, divided into modules with clear interfaces. Do not use microservices.

*Diagram: One server program with separate modules (server modules and dependencies)*

+ app: reads the configuration and connects all modules
+ transport · UDP, WebSocket
+ session · players, reliability
+ matchmaking · makes matches
+ match (highlighted) · tick loop, interfaces
+ games · three game rules
+ storage · SQLite queue (added after M6)
+ shared base: protocol, fixed-point math, metrics (all modules can use it)
+ Arrow: depends on
+ session → transport
+ matchmaking → session
+ matchmaking → match
+ games → match
+ storage → match

### Modules

| Module | Function | Can use |
| --- | --- | --- |
| `app` | Read the configuration, connect the modules, start and stop | All modules |
| `transport` | Receive and send bytes through UDP and WebSocket | Shared base |
| `session` | Keep player sessions, acknowledgements and output queues | `transport` interface, shared base |
| `matchmaking` | Put players in matches | `session` and `match` interfaces |
| `match` | Run the tick loop; define the `Game`, `PlayerOutput` and `ResultSink` interfaces | Shared base |
| `games` | Contain the rules of fighting, racing and battle royale | `match` interfaces, shared base |
| `storage` (added after M6) | Put results in a queue and write them to SQLite | `match` interfaces, shared base |

`session` supplies `PlayerOutput` and `storage` supplies `ResultSink`. The `app` module connects them. Echo and room broadcast are also implementations of `Game`.

### Rules

- Use only the public interface of a different module.
- Do not make circular dependencies.
- A game does not import `transport`, `session` or `storage`.
- Use direct function calls between modules. Do not use a network or a message broker.
- Only one task changes the state of a match.
- For 4 Node.js, Lua or Python processes, each process runs the full program.

### Implementation in each language

| Language | Module unit | Boundary check |
| --- | --- | --- |
| Java | Gradle subprojects | Gradle dependencies and ArchUnit |
| Node.js | npm workspaces | dependency-cruiser |
| Go | Packages in `internal/` | depguard |
| Rust | Crates in a Cargo workspace | Cargo dependencies |
| C# | Projects in one solution | Project references and architecture tests |
| Lua | One folder and one public file for each module | A script that checks `require` calls |
| Python | One package for each module; the `__init__.py` file is the public interface | A script that checks `import` statements |

### Procedure

1. In Go, make the empty modules and their interfaces.
2. Add the boundary check to the build.
3. Build the echo function through all necessary modules.
4. Add one game at a time in `games`.
5. Use the same module names in the other six languages.

| ID | Acceptance criterion |
| --- | --- |
| AC21 | The boundary check of each server passes |
| AC22 | A new game needs changes only in `games` and `app` |
| AC23 | The report shows the build time and the image size of each server |

Start AC21 in Phase 1. Check AC22 when you add racing and battle royale.

## Acceptance criteria

First, a server must operate correctly. Only then do its performance results count.

### Correctness and tooling

| ID | Criterion |
| --- | --- |
| AC1 | All seven servers pass all protocol test vectors |
| AC2 | In racing and battle royale, the same inputs give the same state hashes for 10,000 ticks |
| AC3 | Servers reject incorrect, oversize or wrong-version packets and do not crash |
| AC4 | All reliable messages arrive when packet loss is 5% |
| AC5 | Two Godot clients can complete one match of each game on each server |
| AC6 | One command runs a scenario and makes raw data and a report |
| AC7 | The report shows p50, p95, p99 and maximum latency, throughput, errors, CPU, memory and GC pauses |
| AC14 | A web client (through `wss://`) and a native client can play in the same match |

### Capacity thresholds

Capacity is the largest load step that stays in all limits for 10 minutes. Use 2-minute steps to find it. Then do one 10-minute run to make sure. Measure tick time from the scheduled start to the end of the tick. Disconnects and server errors must be less than 0.1%.

| ID | Scenario | Limit (p99) |
| --- | --- | --- |
| AC8 | Echo and room broadcast | Round-trip time less than 100 ms |
| AC9 | Fighting | Server relay time, from socket read to send, less than 2 ms; also report client-to-client delay |
| AC10 | Racing | Tick time less than 16.7 ms |
| AC11 | Battle royale | Tick time less than 50 ms |

### Stability (removed)

The owner removed the long stability test on 24 December 2026. AC12 (a long run at 70% of capacity) and AC13 (stable memory over the run) do not exist any more. The numbers AC12 and AC13 stay unused, so the other AC numbers do not change.

The benchmark makes no claim about crashes, slow memory leaks or garbage collector drift over a long time. The final report must say this in the list of limits. Memory is still measured: idle memory and memory for each client (AC15).

A server that does not get to a capacity target is a result, not a project failure. The limits are initial values. Change them after the first runs.

## Ready-made servers

Test ready-made servers as a second group. Their results measure a framework and a language together.

| Package | Server code | Godot client |
| --- | --- | --- |
| [Nakama](https://heroiclabs.com/nakama/) | Go, TypeScript, Lua | [Official GDScript client](https://github.com/heroiclabs/nakama-godot) |
| [Colyseus](https://colyseus.io/) | Node.js | SDK in alpha |

No package supports all seven languages. Thus, the shared protocol stays the common base. Compare each package only in the scenarios and transports that it supports.

## Web build vs native client build

A web build cannot open UDP sockets. Thus, each server must also run the game scenarios through WebSocket. In a browser, Godot can use only [HTTP, WebSocket and WebRTC](https://docs.godotengine.org/de/3.x/_sources/tutorials/export/exporting_for_web.rst.txt).

| Item | Native build (desktop, mobile) | Web build (browser) |
| --- | --- | --- |
| Game transport | UDP (`PacketPeerUDP`) | WebSocket (`WebSocketPeer`); WebRTC is possible |
| Packet loss | The client can ignore late snapshots | One lost TCP packet delays the subsequent packets |
| Security | You select the encryption | HTTPS pages must use `wss://` with a valid certificate |
| Threads | Available | [The default export uses one thread](https://github.com/godotengine/godot-docs/blob/master/tutorials/export/exporting_for_web.rst); threads need more server headers |
| Renderer | All Godot renderers | [Only the Compatibility renderer (WebGL 2)](https://docs.godotengine.org/en/4.3/tutorials/export/exporting_for_web.html) |
| Language | GDScript in this project | GDScript; [you cannot export Godot 4 C# to the web](https://github.com/godotengine/godot-docs/blob/master/tutorials/export/exporting_for_web.rst) |
| Background window | Usually continues to run | The browser slows or stops hidden tabs |
| Delivery | Install or copy a program for each platform | Open a URL; a web server supplies the files |

**Design decisions**

- Use one message format: one UDP datagram or one binary WebSocket frame.
- At start, the client selects the transport with `OS.has_feature("web")`.
- WebRTC is out of scope for version 1. It adds a signal server and a WebRTC stack in seven languages.
- Report UDP and WebSocket results separately. The load generator tests the two transports. Use browsers only for play tests.

## Report dashboard

The `dashboard/` folder has a web app (React, Vite and TypeScript) for the results. It has no server. It reads one file, `runs.json`, which a Go command makes from the SQLite report database.

- Overview: the capacity of each language, as the median of 3 runs, with a flag when p99 differs by more than 15% between runs.
- Compare: p99 latency, CPU, memory, GC pause and loss against the number of clients, one line for each language.
- Run detail: the step table of the Markdown report, and charts of latency and memory over time for each step.
- Builds: build time and image size of each server (latest build of each language, with a flag for a build that is dirty or not from Linux).
- The dashboard shows a clear warning for each run that is not valid: a run on a computer that is not Linux, a run with uncommitted changes, or a run where the load generator used too much CPU.

## Verification

Each acceptance criterion has a check that you can repeat. Do a check of the measurement tools before you test the servers.

| Criteria | Method | Proof |
| --- | --- | --- |
| AC1 | Put the shared test packets through each codec | All bytes are the same |
| AC2 | Replay one input file on each server; calculate a state hash each tick | All hashes are the same |
| AC3 | Send 100,000 random and incomplete packets | The server stays on and accepts joins |
| AC4 | Apply 5% loss with `tc netem`; count sent and received events | No event is lost or received two times |
| AC5 | Do the manual test checklist in Godot | A signed checklist and a short video |
| AC14 | Play a web client in Chrome and Firefox against a native client | The two clients complete the match with the same result |
| AC6, AC7 | Run from a clean copy of the repository | The report contains all the metrics |
| AC23 | Run `make build-stats SERVER=<language>` on an idle machine | One row in `builds` with the build time and the image size |
| AC8 to AC11 | Increase the load until the server goes out of a limit | A capacity table for each language, scenario and transport |

**Measurement checks**

- Add a 20 ms delay in one direction with `tc netem`. Make sure that the round-trip time increases by 18 to 22 ms.
- Run the load generator on a different computer with a cable connection.
- If its CPU use is more than 70%, reject the run.
- Send messages on a fixed schedule, also when replies are late.
- Ignore the data from the first 60 seconds.

**Run procedure**

1. Record the hardware, operating system, runtime versions, commit and settings.
2. Start the server container again before each run.
3. Run each combination 3 times and report the median.
4. If p99 changes by more than 15% between runs, do the runs again.
5. Change the sequence of the languages between test sets.

The full test set has 378 runs: 9 scenario and transport pairs × 7 languages × 2 CPU sizes × 3. At 20 minutes for each run, the total is more than 120 hours. Use a script to run the tests automatically.

## End-to-end tests

The end-to-end (E2E) tests use three layers. All seven servers must pass the same tests.

| Layer | Tool | Tests |
| --- | --- | --- |
| Server and protocol | Go `go test` with Docker Compose | Join, match, play, result, disconnect and incorrect packets |
| Godot native client | [GdUnit4](https://github.com/godot-gdunit-labs/gdUnit4-action), headless | Connect, send inputs and receive snapshots |
| Godot web client | Playwright in Chrome and Firefox | Load the game, connect and complete a match |

**Rules**

- Keep the server tests in `e2e/`. Keep the Godot tests in `godot-client/test/`.
- Use one command to test one server or all servers.
- Start a new server container for each test group.
- Godot draws on a canvas, so Playwright cannot find game objects. Send the test state to the page with `JavaScriptBridge`.
- In Phase 1, make sure that GdUnit4 operates with Godot 4.8.

| ID | Acceptance criterion |
| --- | --- |
| AC18 | A server passes all server E2E tests before its benchmark starts |
| AC19 | The native client tests pass for each game |
| AC20 | The web tests pass in Chrome and Firefox for each game |

Apply AC18 in all phases. Apply AC19 and AC20 from Phase 3.

## Database

Use SQLite for all database functions. The game loop does not use the database. Match state stays in server memory.

| Function | Choice | Time |
| --- | --- | --- |
| Benchmark results | JSON lines, then SQLite for reports | From M1 |
| Match results (optional scenario) | One SQLite file for each server | After M6 |

**Rules for the optional scenario**

- Do not write to the database in a game tick. Put the results in a queue.
- Use one writer thread or process to save the queue in batches.
- Set SQLite to WAL mode and set a busy timeout.
- Keep the database file on a local disk, not on a network disk.
- Use the same SQLite settings for all languages.
- In M1, make sure that each SQLite library does not stop the event loop.
- Godot clients do not open the database.

## Memory

Compare the memory for each client (AC15). Do not use only one peak value.

| Metric | How to measure |
| --- | --- |
| Idle memory | Container memory 60 seconds after start, no clients |
| Peak memory | Highest container value at each load step |
| Memory per client | (Steady memory at N clients − idle memory) ÷ N |
| Runtime heap | JVM, V8, Go and .NET runtime counters; allocator statistics for Rust; collectgarbage(“count”) for LuaJIT; `sys.getallocatedblocks()` for CPython |
| GC behaviour | Pause times and collection counts for Java, Node.js, Go and C#; cyclic GC pauses (through `gc.callbacks`) for Python; heap size only for LuaJIT |

**Rules**

- For all languages, read the container memory from cgroup `memory.current`.
- Record the heap limits and GC settings of each run.
- Limit the output queue of each client to 256 KB. Disconnect a client that goes above the limit.
- When a match ends, remove all its data.

| ID | Acceptance criterion | Verification |
| --- | --- | --- |
| AC15 | The report shows idle, peak and per-client memory for each run | Examine the report of a clean run |
| AC16 | No server stops because of insufficient memory in its capacity range | Examine the container exit status after the runs |
| AC17 | Peak memory in cycle 5 is not more than 10% different from cycle 2 | Connect and disconnect all clients five times |

## Gotchas (common problems)

These problems can cause different results or incorrect data without a clear error message.

### Protocol and simulation parity

| Problem | Action |
| --- | --- |
| `StreamPeerBuffer` is little-endian by default; Java `ByteBuffer` is big-endian | Set the byte order in each codec (in Python `struct`, use the `<` prefix) |
| JavaScript numbers are not accurate above 2^53 | Use `BigInt` for u64 and `Math.imul` for 32-bit multiplication |
| Java has no unsigned integers; LuaJIT `bit` results are signed | Mask the values; in Java, use `>>>` in xorshift32 |
| GDScript integers have 64 bits; Python integers have no size limit | Apply `& 0xFFFFFFFF` after 32-bit operations |
| The sequence of hash map items can change | Sort by player ID before you simulate or hash |

### Servers and load tests

| Problem | Action |
| --- | --- |
| A runtime can set its thread count from all host cores | Set the thread count and use `--cpuset-cpus` |
| Sleep-based tick loops drift | Schedule each tick at an absolute time |
| Full socket buffers drop UDP packets without a message | Increase the buffer limits and monitor `netstat -su` |
| Many TCP clients use all file descriptors | Increase `ulimit -n` on the two computers |
| The Docker bridge network adds delay | Use the host network |
| `tc netem` changes only output traffic | Apply it at the two ends |
| Debug builds and cold JIT compilers are slow | Use release builds and ignore the warm-up data |
| GC settings change the tail latency | Record the Java and .NET GC modes |

- For 4 Node.js, Lua or Python processes, use one port for each process. Keep each match in one process.
- About 140 battle royale matches fill a gigabit link. Reject a run if network use is more than 70%.

### Godot client

| Problem | Action |
| --- | --- |
| In `_process`, the client reads packets only one time each frame | Do not use client time to compare servers |
| `WebSocketPeer` does nothing until you call `poll()` | Call it in each frame, also during the connection |
| An HTTPS page cannot open `ws://` to a remote server | Use `wss://`, for example through a TLS proxy |
| Some addons possibly do not work with Godot 4.8 | Test them in M1 before you use them |

## Implementation phases

Each phase matches one milestone. Do not start a phase until the previous phase passes its exit check.

### Phase 1: Foundation (M1)

1. Make the repository folders.
2. Write the protocol specification and the constants file.
3. Make the test vectors.
4. Build the Go echo server.
5. Build the load generator and the metrics format.
6. Build one command that runs a test and makes a report in SQLite.
7. Check Godot 4.8 export, the two transports and the libraries.

**Exit check:** Go passes AC1, AC3, AC6 and AC18.

### Phase 2: Baselines (M2)

1. Add room broadcast to the Go server.
2. Build echo and room broadcast in Java, Node.js, Rust, C#, Lua and Python.
3. Run the baseline tests on 1 vCPU and 4 vCPU.

**Exit check:** All seven servers pass AC1, AC3, AC7, AC8 and AC15.

### Phase 3: Fighting (M3)

1. Add UDP reliability and matchmaking to the Go server.
2. Build the input relay and checksum comparison.
3. Build the Godot client with native and web builds.
4. Build the same functions in the other six languages.
5. Run the fighting tests.

**Exit check:** AC4, AC5, AC9 and AC14 pass.

### Phase 4: Racing (M4)

1. Build car physics with fixed-point integers in Go.
2. Add replay and state hashes.
3. Add prediction and interpolation to the Godot client.
4. Build the server in the other six languages.
5. Run the racing tests.

**Exit check:** AC2, AC5, AC10 and AC14 pass.

### Phase 5: Battle royale (M5)

1. Build movement, hit checks and the safe zone in Go.
2. Add interest management and snapshot changes.
3. Add the battle royale scene to the Godot client.
4. Build the server in the other six languages.
5. Run the battle royale tests.

**Exit check:** AC2, AC5, AC11 and AC14 pass.

### Phase 6: Report (M6)

1. Compare the results of the seven languages.
2. Write the findings and the limits of the tests. Say that there is no long-run stability test.
3. Repeat one result from a clean copy of the repository.

**Exit check:** AC16 and AC17 pass.

The optional scenarios (match results in SQLite and ready-made servers) start after Phase 6.

## Milestones, risks and open questions

For each milestone, build one scenario in Go first. Then build it in the other six languages and test it.

| Milestone | Output | Completion criteria |
| --- | --- | --- |
| M1 Foundation | Protocol specification, test vectors, Go echo, load generator, checks of Godot 4.8 and libraries | Go passes AC1, AC3, AC6, AC18 |
| M2 Baselines | Echo and room broadcast in seven languages | AC1, AC3, AC7, AC8, AC15 |
| M3 Fighting | Seven servers and the Godot client, native and web | AC4, AC5, AC9, AC14 |
| M4 Racing | Seven servers and the Godot client | AC2, AC5, AC10, AC14 |
| M5 Battle royale | Seven servers and the Godot client | AC2, AC5, AC11, AC14 |
| M6 Report | Comparison and limits | AC16, AC17; you can repeat the results from the repository |

| Risk | Mitigation |
| --- | --- |
| Different code quality changes the results | Use the same design; review and profile each server |
| The work is large for one developer | Complete and report one scenario in all languages before the next |
| The load generator or network reaches its limit first | Monitor the two; add a second load computer |
| The Godot frame time increases the measured latency | Use load generator data to compare servers |

**Decisions and open questions**

- Team: one developer, no deadline.
- CPU: test each server on 1 vCPU, then on 4 vCPU. Node.js uses one process, then four.
- Database: SQLite.
- Open: hardware. Two computers with cable connections, 8 cores and 16 GB minimum are recommended.

## Tasks and status

Last updated: 24 December 2026. The orchestrator updates this section after each task. Status values: **Done**, **In progress**, **To do**, **Blocked**.

### M1 Foundation

| ID | Task | Owner | Status | Note |
| --- | --- | --- | --- | --- |
| T1.1 | Make the repository folders | Orchestrator | Done | |
| T1.2 | Write the protocol specification, constants and fixed-point rules | Orchestrator | Done | `protocol/SPEC.md`, `protocol/constants.json` |
| T1.3 | Make the test vectors | Orchestrator | Done | 23 vectors from an independent Python script |
| T1.4 | Build the Go echo server with the module layout | Orchestrator | Done | UDP and WebSocket |
| T1.5 | Add the module boundary check to the build (AC21) | Orchestrator | Done | `servers/go/boundary`; fails on a wrong import |
| T1.6 | Build the load generator and the metrics format | Orchestrator | Done | |
| T1.7 | Build the one command that runs a test and makes a report (AC6) | Orchestrator | Done | `make bench`; report in Markdown and SQLite |
| T1.8 | Write the server E2E tests (AC18) | Orchestrator | Done | In a fresh Docker container for each test group |
| T1.9 | Fuzz test with 100,000 bad packets (AC3) | Orchestrator | Done | UDP and WebSocket |
| T1.10 | Check Godot 4.8: export, transports and libraries | Godot developer | Done | Non-mono Godot 4.8 and the 4.8 templates are installed. Import and web export work. The web build joins and echoes over WebSocket in a real browser. GdUnit4 is not tested (moves to M3). |
| T1.11 | Add logs that an agent can read | Orchestrator | Done | JSON logs, reject reasons, `bench.log` |
| T1.12 | Review and fix the M1 code | Reviewer, developers | Done | 40 findings fixed. `make check` and `make e2e` pass after the last merge. |
| T1.13 | Write `AGENTS.md` and the orchestration rules | Orchestrator | Done | |
| T1.14 | Write `README.md` | Orchestrator | Done | |
| T1.15 | Build the report dashboard (React and Vite) | Frontend developer | Done | Typecheck, 23 tests and build pass. The pages show real data from `bench export`. |
| T1.16 | Add `bench export` and `make dashboard-data` | Orchestrator | Done | `bench export` writes `dashboard/public/data/runs.json` from `reports/benchmark.db`. A unit test covers the CPU size parser. |
| T1.17 | Add Python as the seventh language in the PRD | Orchestrator | Done | |

**M1 exit check (AC1, AC3, AC6, AC18):** passed for Go. All M1 tasks are done. M1 is closed for Go.

### M2 tasks

Decisions for the room scenario (written in `protocol/SPEC.md`): 50 players in a room; the room fills in order of arrival and a leaving player does not free its place; the server sends each message to every member, the sender included, in join order, with one write per member; the first 4 payload bytes are the sender session, so a client finds its own copy for RTT and counts the other copies in `fanout_in`. Section 6 of the SPEC is the server contract that all languages follow.

| ID | Task | Owner | Status | Note |
| --- | --- | --- | --- | --- |
| T2.1 | Write the room rules, the constants and the server contract in the SPEC | Orchestrator | Done | `room_size`, `room_sender_bytes`, `fanout_in`, SPEC sections "Room broadcast flow" and 6 |
| T2.2 | Room broadcast in the Go server | Go developer | Done | Join and leave events, grouping of 50 players, room game; unit tests with `-race` |
| T2.3 | Room bots, memory metrics (AC15) and DB migration in the load generator | Load generator developer | Done | Report shows idle, peak and per-client memory; `bench` waits 3 s after the server is ready so the idle lines exist |
| T2.4 | E2E tests for the room scenario | Test writer | Done | 8 tests; they run for any language through `E2E_IMAGE` |
| T2.5 | Room scenario files | Orchestrator | Done | `scenarios/room-ws.json`, `scenarios/room-ws-smoke.json` |
| T2.6 | Go passes the room E2E tests and a smoke run | Orchestrator | Done | `make check` and `make e2e` pass; room smoke run on Docker Desktop: 100 clients pass on 1 vCPU, 200 fail (the server CPU is at 100%) |
| T2.7 | Echo and room servers in Java, Node.js, Rust, C#, Lua and Python | Language developers (6 in parallel) | Done | All six pass their unit tests in Docker and the full E2E suite (echo and room) against their image. The orchestrator re-ran the E2E suite for all seven images. |
| T2.10 | Build time and image size (AC23): `bench build`, `builds` table, export, dashboard table | Load generator and frontend developers | Done | First measurements are in "Build results" below (Mac, Docker Desktop: development only) | Build time = wall time of a clean `docker build --no-cache`. Size = image size from `docker image inspect`. Measure on an idle machine, one language at a time. |
| T2.11 | Live run progress: `bench run` writes `progress.json`; the dashboard shows it | Loadgen and dashboard agents | Done, one check open | Both parts pass their tests. The panel was checked with faked files. A real `bench run` check waits for the baselines. |
| T2.13 | RAM usage in the dashboard: idle, peak and per client, in the run page, compare charts and the live panel | Loadgen and dashboard agents | Done (tests and sample data; real data after the baselines) | Export fields `server_mem_idle_bytes`, `server_mem_peak_bytes`, `server_mem_per_client_bytes`, `mem_source`; progress field `server_mem_bytes` |
| T2.14 | Cost in the dashboard: provider prices (AWS, DigitalOcean, Tencent), cost per 1,000 players per month, cost of the benchmark | Dashboard agent | Done | Page `#/cost`. Data in `dashboard/public/data/prices.json`. Tencent price is not set. All prices are estimates. |
| T2.15 | Server traffic for each client in the export (`server_bytes_out_per_client_per_sec`, `..._in_...`) | Loadgen agent | Done | Migration v5. Measured from the server metric lines after warm-up. |
| T2.16 | Bandwidth cost (internet egress) in the cost views | Dashboard agent | In progress | Prices: AWS 100 GiB free then 0.09 USD per GiB; DigitalOcean pooled transfer then 0.01 USD per GiB; Tencent 0.075 USD per GiB (Virginia). All third-party, to check. |
| T2.17 | Record `cpu_model` and `host_label` (`MPBENCH_HOST`) for each run | Loadgen agent | In progress | Needed to compare hardware |
| T2.18 | Home server (Xeon E5-2673 v4) as a host in the dashboard comparison, with its own cost model and an upload-speed check | Dashboard agent | To do | Needs real runs on that machine. Owner fills hardware, power, electricity and ISP numbers in `prices.json`. |
| T2.9 | Multi-process mode for Node.js, Lua and Python on 4 vCPU (and report merge of the process metrics files) | Orchestrator, then 3 language developers | In progress | SPEC section 6 "Several processes" and the report merge (`loadgen/report/merge.go`, tested) are done. The launchers in the three servers start after the single-process servers pass E2E. |
| T2.8 | Baseline runs, 1 vCPU and 4 vCPU, seven languages | Orchestrator | Dev smoke done, real runs to do | `make baselines` (42 scenario files from `scenarios/make_baselines.py`). Starts after T2.9. One run at a time. A Mac gives dev-only numbers. |

### M2 to M6

| Milestone | Tasks | Status |
| --- | --- | --- |
| M2 Baselines | Room broadcast in Go; echo and room broadcast in Java, Node.js, Rust, C#, Lua and Python; baseline runs on 1 vCPU and 4 vCPU; memory metrics (AC15) | To do |
| M3 Fighting | UDP reliability and matchmaking in Go; input relay and checksums; Godot client (native and web); other six languages; runs (AC4, AC5, AC9, AC14) | To do |
| M4 Racing | Car physics in Go; replay and state hashes; prediction and interpolation in the client; other six languages; runs (AC2, AC5, AC10, AC14) | To do |
| M5 Battle royale | Movement, hits and zone in Go; interest management; client scene; other six languages; runs (AC2, AC5, AC11, AC14) | To do |
| M6 Report | Comparison; findings and limits; repeat one result from a clean copy (AC16, AC17) | To do |

#### M3 tasks

| ID | Task | Owner | Status | Notes |
| --- | --- | --- | --- | --- |
| T3.1 | Write the reliability and fighting rules, the constants and `desyncs` in the SPEC and `protocol/` | Orchestrator | Done | SPEC sections "Reliability" and "Fighting flow"; `fighting_players`, `tick_hz`, event kinds, `AddDesync` |
| T3.2 | UDP reliability, matchmaking, input relay and checksums in the Go server | Go agent | Done | Unit tests with a 5% loss fake (AC4) pass; manual check through a lossy proxy passes. Explicit ack event (5 bytes) for a late resend: `ack_bits` covers 32 packets only. Real Docker check waits for the baselines. |
| T3.3 | Fighting bots in the load generator (inputs 60 Hz, checksums, client-to-client delay, `proc_p99_us` limit, `desyncs` in the report and the merge) | Loadgen agent | Done, first real check passed (Go, UDP, 20 to 60 players on a Mac, 0 desyncs, relay p99 0.2 ms) | Tested with fakes (5% loss, pairing, migration v3, explicit ack, session from the first server packet). Bots report client-to-client delay in `rtt_us`. Real check needs T3.2. |
| T3.4 | E2E tests: reliability under loss, match flow, checksums, results | Test writer | Done | 13 fighting tests (22 with subtests) pass on a local Go binary. Written from the SPEC only. Docker run of the Go image: with T3.5. |
| T3.5 | The other six servers get reliability and fighting | Language agents | In progress | Six agents, one folder each. Acceptance: whole E2E suite on the image. |
| T3.6 | Godot client: fighting scene with rollback, native and web | Godot agent | Done (Go server only) | Rollback client, headless bot mode, web build. Passed on the Go image: UDP, WS, 5% loss (4 repeats), 25% loss, mixed UDP/WS, and the web page in headless Chromium against a native bot. Open for AC5: signed checklist and video. Open for AC14: Chrome and Firefox. Other six servers: run `fight_check.gd` against each image. |
| T3.7 | Fighting runs on 1 vCPU and 4 vCPU (AC9) | Orchestrator | To do | One run at a time |


### Language status

| Language | M1 echo | M2 echo and room | M3 fighting | M4 racing | M5 battle royale |
| --- | --- | --- | --- | --- | --- |
| Go (reference) | Done | Done; E2E pass | To do | To do | To do |
| Java | - | Built; E2E pass | To do | To do | To do |
| Node.js | - | Built; E2E pass (one process) | To do | To do | To do |
| Rust | - | Built; E2E pass | To do | To do | To do |
| C# | - | Built; E2E pass | To do | To do | To do |
| Lua | - | Built; E2E pass (one process) | To do | To do | To do |
| Python | - | Built; E2E pass (one process) | To do | To do | To do |

### Acceptance criteria status

"Languages" counts the servers that pass the criterion.

| ID | Status | Languages | Note |
| --- | --- | --- | --- |
| AC1 | Done | 7 of 7 | Each server passes the 23 vectors in its unit tests |
| AC2 | To do | 0 of 7 | M4 and M5 |
| AC3 | Done | 7 of 7 | Each server passes the 100,000-packet fuzz E2E test (UDP and WebSocket) |
| AC4 | To do | 0 of 7 | M3 |
| AC5 | To do | 0 of 7 | M3 to M5 |
| AC6 | Done | 1 of 7 | `make bench` makes raw data and a report |
| AC7 | Partly done | 1 of 7 | The report shows p50, p95, p99, max, throughput, errors, CPU, memory and GC pauses |
| AC8 to AC11 | To do | 0 of 7 | Real capacity needs a Linux test machine (see open questions) |
| AC12, AC13 | Removed (no stability test) | n/a | n/a |
| AC14 | To do | 0 of 7 | M3 |
| AC15 | To do | 0 of 7 | M2 (the report shows peak memory now; idle and per-client memory are missing) |
| AC16, AC17 | To do | 0 of 7 | M6 |
| AC18 | Done | 7 of 7 | All seven pass the E2E tests (echo and room) in Docker |
| AC19, AC20 | To do | - | From M3 |
| AC21 | Done | 7 of 7 | Each language has a boundary test with the Go table |
| AC22 | To do | - | When racing and battle royale exist |
| AC23 | Done | 7 of 7 | `make build-stats-all` stored one clean build for each server. Repeat on the Linux test machine. |

## Findings

Findings from M1. The orchestrator adds new findings here and changes the status when a finding is closed. Last updated: 24 December 2026.

### Gaps in the PRD (found before M1 started)

| Finding | Decision | Status |
| --- | --- | --- |
| Fixed-point format was not defined. JavaScript and LuaJIT numbers are exact only up to 2^53. | Units of 1/256 metre; operands below 2^26; sine and cosine from a fixed table. See `protocol/SPEC.md`. | Closed |
| The packet had a fragment flag but no fragment fields. | No fragmentation in v1. A game splits a large snapshot into separate messages. | Closed |
| Nobody had to assign a match to a process when Node.js, Lua or Python run 4 processes. | The load generator picks the process with a static list of ports (`targets`). | Closed |
| Fighting checksums come from clients, but load generator bots do not run the game. | A bot sends the FNV-1a hash of the match seed and the tick. | Closed |
| The capacity search had no step size and no start load for racing and battle royale. | Linear steps (`step_clients`). Defaults are in the scenario files. Racing and battle royale values are still open. | Open (M4) |
| The run time estimate was too low (20 minutes for each run). Several 2-minute steps and a 10-minute confirm run take more. | Plan for 200 to 300 hours. With Python the full set has 378 runs. | Open |
| Exit checks did not list AC18 to AC21 for all phases. | Check AC18 in every phase and AC19 and AC20 from M3. | Open (fix the exit lists) |
| The `storage` module is in the architecture but is optional and starts after M6. | Removed from the server until the optional scenario starts. | Closed |

### Code review of M1 (40 findings)

A reviewer subagent read all the M1 code. A finding is closed only after a check by the orchestrator.

| Area | Finding | Status |
| --- | --- | --- |
| Bench | `bench` hung forever when the server container failed to start. The test run showed it. | Closed (verified: a missing image now fails in about 3 s with the container error) |
| Bench | After a timeout the runner stopped only the `docker run` client, not the container. | Closed (fixed, unit test) |
| Bench | A failed run still made a report and exited with code 0. | Closed (verified: exit code 1, the error text has the tail of `server.log`) |
| Report | The warm-up window depended on 1 ms of timing. | Closed (fixed, unit test) |
| Report | Server CPU % used the wrong time base. | Closed (fixed, unit test) |
| Report | A missing `loadgen.jsonl` gave "No limit found, all steps passed up to 0 clients". | Closed (fixed, unit test) |
| Report | Disconnects were judged against all sent packets, so they could never fail a step. They are now judged against the number of clients. | Closed (fixed, unit test) |
| Load generator | One failed bot was counted as 3 errors or disconnects. | Closed (fixed, unit test) |
| Load generator | Closing the bots at the end of a run counted false disconnects in the last step. Fixed: the last line is flushed before the bots stop. | Closed (verified with a WebSocket run: 0 errors, 0 disconnects) |
| Load generator | Scenario validation had gaps (zero limits, empty `ready_url`, unsafe `lang`). | Closed (fixed, unit test) |
| Server | A new session could be removed as idle before the first packet; its match then leaked. | Closed |
| Server | No limit on the number of sessions (a join flood could use all memory). | Closed (limit: 200,000) |
| Server | A session ID could wrap to 0 or onto a live ID. | Closed |
| Server | A silent WebSocket connection lived forever. | Closed (30 s read timeout, header timeout) |
| Server | A graceful WebSocket close could block the sweeper. | Closed |
| Server | A UDP read error could loop at full speed. | Closed |
| Metrics | On a Linux host, the load generator read the cgroup root and counted the CPU of the whole machine. | Closed (only servers use the cgroup) |
| Metrics | A failed CPU read made a huge value (unsigned underflow). | Closed |
| Metrics | A race between `Record` and `Drain` could make p99 too low. | Closed |
| Metrics | `mem_source` said `go_sys`, the SPEC says `process`. | Closed |
| Tests | No test checked that `server_proc_us` is in microseconds. | Closed |
| Design | `ReadMemStats` stops the world each second on the Go server only. Other languages do not pay this cost. | Open: use `runtime/metrics` |
| Design | Bots send on a fixed schedule but measure RTT from the real send time. After a load generator stall, RTT is too low (coordinated omission). | Open: the CPU rule covers it only in part |
| Design | The report quantile is the lowest value of the bucket (error up to 3%, too low). | Open: use the upper bound for limit checks |
| Design | The Go server allocates for each packet (peer object, payload copy). Other languages may not. | Open: keep in mind in M6 comparisons |
| Database | The report database has no migration and no `down` step. `updated_at` is never changed. | Open: the file can be rebuilt from the JSON lines |
| Docker | The Go image uses the floating tag `golang:1.27` and runs as root. | Open: pin the version before M6 |
| Docker | The scenario files use published ports and `--cpus 1`. The PRD says to use the host network and `--cpuset-cpus`. | Open: use both on the Linux test machine (Docker Desktop on a Mac has no host network) |
| Dashboard | The dashboard had a stability-run view (1 hour, AC13). The test is removed. | Closed (T2.12) |
| Lua | LuaJIT 2.1.0-beta3 on arm64 compiled 32-bit loads at odd offsets wrongly once a loop was hot. Packets came out garbled after about 56 rounds. Echo and room tests did not run hot enough to show it. | `codec.lua` now moves the field bytes with `ffi.copy` and an aligned scratch array. 20,000-round test added. Open: check x86-64 on the Linux host. | Fixed on arm64, open on x86-64 |
| E2E | Some E2E runs fail once while other agents build (port in use, 20 s start limit, 17 load average). Rust and C# each failed once and then passed. | Run the suite on a quiet machine for the milestone check. Port clash: harness picks free ports, but another process took one. | Open (flaky under load) |
| Dashboard | The rerun flag cannot tell the runs of one set from older runs of the same combination. | Open: add `run_group` to the run |
| Dashboard | The data contract does not say that `loss_rate` and `error_rate` are fractions (0.01 is 1 %). | Open: write it in `protocol/SPEC.md` |
| Dashboard | Idle memory and memory for each client (AC15) are not shown. | Open: M3 |
| Dashboard | Runs show "dirty" while the repo has no commit. The real runs are left out of the comparison until the first commit. | Open: expected; make the first commit before the first valid run |

### Godot 4.8 check (T1.10)

| Check | Result |
| --- | --- |
| Godot 4.8 starts headless on arm64 | Pass. The build is the mono (C#) build. |
| Packet codec and echo in GDScript over UDP and WebSocket against the Go server | Pass. 20 pings on each transport. The RTT of about 6 to 7 ms is from the Docker port forwarding on the Mac. |
| Editor commands (`--import`, `--export-release`) | **Fail.** The mono editor crashes (SIGSEGV) because it cannot load the .NET 10 runtime. Only .NET 6 to 8 are installed. Scripts run with `--script` are not affected. |
| Web export templates for 4.8 | Installed (checksum checked) in `~/Library/Application Support/Godot/export_templates/4.8.stable`. |
| Non-mono editor (`Godot_4.8.app`) | Pass. `--import` and `--export-release "Web"` work. Export is single-thread, so the web build needs no special server headers. |
| Web build in a real browser | Pass. The page joins and sends 20 pings over WebSocket. 20 replies match. A wrong port gives the state `error` at once, with no hang. |
| Import crash | When `build/` holds the export, the import crashed once (signal 11). The file `godot-client/build/.gdignore` fixed it. Git keeps this file. |
| GdUnit4 | Not tested. The newest release (6.2.3) does not state that it supports Godot 4.8. Run its tests on 4.8 before use. |

Conclusion: use the non-mono Godot 4.8 for the editor, import and export tasks. The mono build cannot export Godot 4 to the web.

### Build results

Clean `docker build --no-cache` of each server, one at a time, on an idle Mac with Docker Desktop (24 December 2026). Base images were already in the cache and the network was fast, so a first build on a new machine takes longer. The size is the image size from `docker image inspect` (content size). These numbers are for development only.

| Language | Build time (s) | Image size (MiB) |
| --- | --- | --- |
| Go | 18 | 5 |
| Rust | 30 | 9 |
| Lua | 56 | 27 |
| Python | 4 | 41 |
| Node.js | 5 | 83 |
| C# | 11 | 89 |
| Java | 28 | 111 |

Some builds ran the unit tests in a build stage. This time is part of the build time.

### M2 findings

Found while the six language servers were built and checked. "Accepted" means that the difference does not change the benchmark.

| Area | Finding | Status |
| --- | --- | --- |
| SPEC | The SPEC said that a WebSocket frame above 1,200 bytes and a text frame close the connection. The Go reference and the E2E tests do the other thing. | Closed (the SPEC now matches the reference: 1,201 bytes is an invalid packet; a frame above 1,201 bytes closes; a text frame counts one error and keeps the connection) |
| Go | The session key is `ip:port` for UDP and WebSocket. A UDP client and a WebSocket client with the same numbers would share a session. Found by the Lua developer; the other languages key by transport too. | Open (low risk: fix the Go key) |
| Parity | An oversize WebSocket frame closes the connection. Go counts no error. C# and Lua count one error. | Open (decide one rule; no effect on the benchmark) |
| Parity | Rust closes the connection for a path other than `/ws` and `/healthz`. Go answers 404. | Accepted |
| Parity | `heap_bytes` and the GC fields are 0 in Rust, Lua (no pause data) and Python (`heap_bytes`). | Accepted: the dashboard shows GC pauses only for languages with a GC that reports them |
| Node.js | `ws` runs without the optional `bufferutil` and `utf-8-validate`. | Accepted: every server uses its library as shipped; record it with the results |
| C# | The default GC mode follows the CPU count: workstation GC on 1 vCPU, server GC on 2 vCPU or more. The 1 vCPU and 4 vCPU runs use different modes. | Open: decide whether to pin the mode; record it with the results |
| Network | Docker Desktop caps the UDP receive buffer at 416 KiB (`net.core.rmem_max`). The servers ask for 4 MiB. | Open: set `rmem_max` on the Linux test machine |
| Images | The Go and Python images run as root, because a non-root user cannot write to the bind-mounted `/metrics` folder on Linux. | Accepted |
| Lua | Debian LuaJIT on x86-64 has a heap limit of about 2 GB. | Open: build LuaJIT with GC64 if the 200,000-session target needs it |
| Modules | The PRD named Gradle subprojects with ArchUnit (Java), a Cargo workspace (Rust) and one project for each module (C#). Each developer used one project with packages and a boundary test that reads the source. The rule table is the same as in Go. | Accepted |
| Tests | Two E2E runs of the Rust image failed once with "server not ready after 20s" while other builds ran. Four later runs passed. | Open: watch for it; raise the harness wait if it comes back on an idle machine |
| Scale | Go room broadcast on 1 vCPU holds 100 clients. At 200 clients the server CPU is 100% and the p99 is above the limit (Docker Desktop on a Mac). | Result, not a defect |
| 4 vCPU | Node.js, Lua and Python need several processes on 4 vCPU. | In progress (T2.9) |

### Observations from the first runs (Mac, Docker Desktop)

- A smoke run has three 10-second steps with 100, 200 and 300 clients. It takes about 45 seconds. No step failed for UDP or for WebSocket.
- The p99 RTT changes by a factor of 10 between runs (5 ms to 86 ms at 300 clients). The cause is the Docker Desktop network, not the server. **Results from a Mac are for development only.** The report and the dashboard must show this.
- The one command works end to end: it starts the container, runs the steps, stops the container and writes `report.md`, the JSON lines and the SQLite rows.

## Orchestration with subagents

One main agent, the orchestrator, plans the work and gives parts of it to subagents. Subagents make the work faster when the parts do not depend on each other. `AGENTS.md` has the operational version of these rules, with a prompt template.

| Role | Agent type | Writes | Use for |
| --- | --- | --- | --- |
| Orchestrator | Main agent | Shared files, merges | Plan, split, run benchmarks, check reports, update this PRD |
| Scout | `context-gatherer` | Nothing | Find code, patterns and callers before a change |
| Language developer | `senior-backend-dev` for Node.js; `general-purpose` for the other languages | One `servers/<language>/` folder | Build a server like the Go reference |
| Godot developer | `general-purpose` | `godot-client/` only | Client scenes, codec, native and web builds |
| Test writer | `sdet` | Test files only | Unit tests, E2E tests, fakes |
| Reviewer | `reviewer` | Nothing | Check a folder against the engineering rules |
| QA | `qa-engineer` | Nothing | Play tests and web checks (Playwright) |

**Rules**

1. **Split by folder.** One subagent owns one folder. Two subagents never edit the same file.
2. **Shared files belong to the orchestrator.** These are `protocol/`, `scenarios/`, `Makefile`, `go.mod`, this PRD and `AGENTS.md`. A subagent that needs a change in a shared file reports it. It does not edit the file.
3. **Write a complete prompt.** A subagent does not see the conversation. The prompt gives the goal, the files to read, the exit check (AC IDs), the forbidden actions and the report format.
4. **Keep the order.** Go is the reference and goes first. The other languages start in parallel only after the Go server passes the exit check of the phase and the test vectors of the phase exist.
5. **Run in parallel only what does not disturb a measurement.** Builds, unit tests, E2E tests, reviews and Godot checks can run together. Each subagent uses its own container name prefix and its own port range.
6. **Never run benchmarks in parallel.** Run one benchmark at a time on the test machine, with no other heavy job. A run with other load is not valid. Only the orchestrator starts a benchmark run.
7. **Forbidden for subagents:** commit, push, install software, use `sudo`, and stop a container that the subagent did not start. The user writes all commit messages.
8. **Check every report.** The orchestrator runs `make check` and `make e2e` after each merge. It does not accept a statement of success without this output.
9. **Review before the exit check.** A reviewer checks each language folder. Fix all BUGS before the milestone ends.
10. **Keep the status current.** The orchestrator updates "Project memory" after each milestone.

## Project memory

This section helps an AI assistant to continue the work. Give it this document at the start of a new session.

**Decisions**

- One developer, no deadline.
- Client: Godot 4.8 only, all GDScript, with native and web builds.
- Core servers: Java, Node.js, Go, Rust, C#, Lua (LuaJIT) and Python (CPython). Python was added on 24 December 2026. It uses the same production-build rules as the other languages.
- Load generator: Go.
- Genres: fighting, racing and battle royale, after echo and room broadcast.
- Every server runs on 1 vCPU first, then 4 vCPU.
- Database: SQLite only. The game loop does not use it. The match results scenario is optional, after M6.
- Backend: modular monolith, with the same module names in all seven languages.
- Network libraries for Python: `asyncio` and `websockets`. Python runs 1 process, then 4 processes.
- Match routing for several processes (Node.js, Lua, Python): the load generator picks the process with a static list of ports (`targets` in the scenario file).
- The `storage` module (SQLite queue) is removed from the server architecture until the optional match results scenario starts.
- Fixed-point: 1/256 metre units, operands below 2^26 (see `protocol/SPEC.md`).
- Packets have no fragmentation in v1. A game splits large snapshots into separate messages.

**Status (24 December 2026)**

- M1 is complete for Go. See "Tasks and status". Next: M2 (room broadcast) in Go, then the six other languages.
- Next: close M1, then M2 (room broadcast in Go, then the other six languages in parallel).

**Still open**

- Hardware for the server and load generator.
- Whether to add headless Godot as a baseline server.
- Whether web play over WebSocket is enough, or WebRTC is needed.

**Writing rule**

- Write this PRD with the ASD-STE100 Simplified Technical English rules.

**Working rules for the assistant**

- Make sure that all servers operate in the same way.
- Use subagents as described in "Orchestration with subagents" and in `AGENTS.md`.
- Update this section when a decision or milestone changes.
