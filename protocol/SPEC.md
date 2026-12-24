# Protocol specification, version 1

All seven servers, the load generator and the Godot client follow this document.
The constants are in `constants.json`. The test vectors are in `vectors/packets.json`.

## 1. Packet format

- One packet is one UDP datagram or one binary WebSocket frame.
- All integers are unsigned and little-endian.
- A packet is a 31-byte header followed by the payload.
- The maximum packet size is 1,200 bytes.

| Offset | Field | Type | Function |
| --- | --- | --- | --- |
| 0 | version | u8 | Must be 1 |
| 1 | type | u8 | Message type (see below) |
| 2 | flags | u8 | Bit 0 = reliable. Bit 1 = fragment (reserved). All other bits must be 0. |
| 3 | session | u32 | Player session. The server sets it in `welcome`. A `join` uses 0. |
| 7 | seq | u32 | Sequence number of the sender |
| 11 | ack | u32 | Highest sequence number that the sender received |
| 15 | ack_bits | u32 | Bit i = the sender received sequence number `ack - 1 - i` |
| 19 | client_time | u64 | Time in microseconds. The server sends it back unchanged. |
| 27 | server_proc_us | u32 | Server time from socket read to socket write. The client sends 0. |

### Message types

| Value | Type | Payload |
| --- | --- | --- |
| 1 | join | 1 byte: scenario ID |
| 2 | welcome | Empty |
| 3 | input | Fighting: see "Fighting flow". Racing and battle royale: defined in their milestones |
| 4 | snapshot | Defined in the racing and battle royale milestones |
| 5 | event | First payload byte = event kind (see "Fighting flow") |
| 6 | ping | Any bytes (0 to 1,169). The echo and room broadcast scenarios use it. |
| 7 | result | See "Fighting flow" |

### Rules

- A receiver drops a packet and counts one error when:
  - the packet is shorter than 31 bytes or longer than 1,200 bytes;
  - the version is not 1;
  - the type is not in the table;
  - a reserved flag bit is 1;
  - the payload does not fit the type (`join` is not 1 byte, `welcome` is not empty).
- A receiver never crashes and never sends an error reply.
- The server accepts a packet with a session ID only when the session exists and the packet comes from the same remote address as the `join`.
- The server accepts a `join` only when the scenario ID is the one that the server runs.
- A client sends a `join` again every second until it gets a `welcome`. The server sends a `welcome` again for each `join` from the same address that has a session.
- `seq` counts packets of one sender, from 1. `ack` and `ack_bits` follow the rules of "Reliability" below. Scenarios 1 and 2 (echo, room) do not use them: senders set them to 0 and receivers ignore them.
- **Fragments:** v1 has no fragmentation. A game splits a large snapshot into separate snapshot messages. Each message carries a part index and a part count in its own payload. The flag bit 1 stays reserved.
- WebSocket uses the same header. The reliability fields are redundant there. This keeps one codec in each language.

### Echo flow

1. Client sends `join` (payload = scenario ID 1).
2. Server sends `welcome` with the new session ID. It copies `client_time`.
3. Client sends `ping` with its own `client_time` and a payload.
4. Server sends the same `ping` back. It copies `client_time` and the payload. It sets `server_proc_us`.
5. Client calculates RTT = its clock now − `client_time`.

### Room broadcast flow (scenario ID 2)

A room has at most `room_size` (50) players. The scenario uses WebSocket. The rules are the same for UDP.

1. Client sends `join` (payload = scenario ID 2). The server puts the player in the open room, in order of arrival. The room closes for new players when it has `room_size` players. The next player opens a new room.
2. A player that leaves does not free its place. A room with no players ends.
3. Server sends `welcome` as in the echo flow. A player is in its room before the server sends `welcome`.
4. Client sends `ping` with its own `client_time`. The first `room_sender_bytes` (4) bytes of the payload are the session of the client (u32). The rest are any bytes. The payload is at least 4 bytes. The server drops a room `ping` with a shorter payload and counts one error.
5. Server sends the same `ping` to every player that is in the room at that time, including the sender. It copies `client_time` and the payload. It sets `session` to the receiver and `server_proc_us` to the time from the socket read to this socket write. It sends in the order in which the players joined.
6. A client finds its own message when the first 4 payload bytes are its own session. It calculates RTT = its clock now − `client_time`. It counts a message from another player in `fanout_in`.

The server does not read the sender session. The server never sends a message to a player that is not in the room.
Only the load generator and the Godot client write the sender session.

### Reliability (UDP, from M3)

Reliability applies to UDP only. On WebSocket the fields stay 0 and receivers ignore them (TCP is reliable).

- Every packet of a sender has the next `seq` (1, 2, 3 ...), reliable or not. A resent packet keeps its `seq`.
- Every packet carries `ack` = the highest `seq` that the sender received from the other side, and `ack_bits` (bit i = the sender received `ack − 1 − i`). `ack` is 0 before the first packet arrives.
- A packet with flag `reliable` (bit 0) must arrive. The sender keeps it until a received `ack` or `ack_bits` covers its `seq`. It resends it every `retransmit_ms` (100 ms). After `retransmit_attempts` (20) resends without an ack, the sender ends the session (the server removes it; the client reports a disconnect).
- The receiver delivers a reliable packet to the game once. It drops a packet that it saw before. It keeps the last 64 `seq` values of the sender for this check. A packet older than that window is a duplicate.
- Delivery of reliable packets is not ordered. Each reliable message must make sense alone.
- Acks travel in the headers of the packets that the receiver sends anyway (the fighting game sends inputs 60 times each second). If the receiver of a reliable packet has sent no packet for `ack_delay_ms` (20 ms), it sends an `event` of kind `ack` (reliable flag 0), which only carries the header fields.
- `ack_bits` names only the 32 packets before `ack`. A resent reliable packet can arrive when the receiver already has a `seq` more than 32 higher. No `ack_bits` can name it. In this case the receiver sends an `ack` event with a payload of 5 bytes: the kind byte (4), then the `seq` as u32 (little-endian). The sender treats this `seq` as acked. An `ack` event that only carries the header fields has a payload of 1 byte (the kind byte). Any other payload length is an invalid packet. The receiver may send this explicit ack for any duplicate reliable packet.
- The `join` is the one reliable message with its own rule (resend each second, see the rules above). A `welcome` is not reliable. The server does not resend it.
- A client takes its session ID from the `session` field of the first packet that it receives from the server, not only from `welcome`. A `match_start` can arrive before the `welcome`, and the `welcome` can be lost on UDP. A client that waits for the `welcome` before it sends an ack gets `unknown session` errors.
- The metrics count a resent packet in `packets_out` and `bytes_out`. A dropped duplicate counts as nothing.

### Fighting flow (scenario ID 3)

Two players make one match. The simulation runs on the clients at `tick_hz` (60) frames each second. The server does not simulate. It relays inputs and compares checksums.

1. Client sends `join` (payload = scenario ID 3). The server puts the player in the open match, in order of arrival. A match closes when it has `fighting_players` (2) players. A leaving player does not free its place.
2. When the second player joined, the server sends to both an `event` of kind `match_start` (reliable): payload = kind u8 (1), slot u8 (0 for the first player, 1 for the second), seed u32. The seed is the match ID (a counter of the server, from 1) XOR the xorshift32 seed of `constants.json`. Both clients start frame 0 after they get this event.
3. Each client sends one `input` packet for each frame (unreliable). Payload = `frame` u32 (the newest frame), `count` u8 (1 to `input_redundancy_max` = 4), then `count` × `buttons` u16. The buttons are for the frames `frame − count + 1` to `frame`. This repeats older inputs, so one lost packet does not lose an input.
3a. Input catch-up (client rule). Inputs have no ack. If a client waits for the input of a frame that the other player has not delivered, and four packets in a row were lost, both players would wait for ever. Thus a client that waits for remote input sends one extra `input` packet in each tick. This packet covers older frames: it starts at the oldest frame that the client cannot be sure about and holds up to `input_redundancy_max` frames, in a window of the last 48 frames. The packet format does not change and the server relays it as usual. A client that does not wait sends the normal packet. The load generator bots do not wait, so they do not need this rule.
3b. Keep-alive (client rule). While a client waits for the opponent (before `match_start`), it sends a `ping` packet every 10 seconds, so that the idle timeout of 30 seconds does not remove the session. The server ignores the ping payload in this scenario but counts the packet as activity.
4. The server sends the `input` payload, unchanged, to the other player only. It copies `client_time`, sets `session` to the receiver and `server_proc_us` to the time from the socket read to this write. A client does not receive its own input. A packet whose payload is not valid (shorter than 7 bytes, `count` 0 or above 4, wrong length) is dropped and counts one error.
5. Frames count from 0. At the end of every frame `f` where `(f + 1) mod checksum_interval_frames` is 0 (59, 119, 179 ...), each client sends an `event` of kind `checksum` (reliable): kind u8 (2), frame u32, hash u32. The hash is FNV-1a 32 of the state at the end of that frame.
6. The server keeps the first checksum of each frame. When the other player sends the checksum of the same frame, the server compares the two hashes. Equal: it forgets both. Different: it counts one `desyncs` and sends both players an `event` of kind `desync` (reliable): kind u8 (3), frame u32. It keeps at most 8 frames waiting for the second checksum, and drops the oldest.
7. When the local simulation ends the match, the client sends a `result` (reliable): winner slot u8, final frame u32, final hash u32. The final frame is the index of the last simulated frame (599 for a match of 600 frames). When both results arrived, the server compares them. It sends both players a `result` (reliable): status u8 (0 = same, 1 = different), then the three fields of the first player's result. A difference counts one `desync`. After this the match is over. The players may leave.
8. The load generator bots do not run the game. A bot sends inputs with buttons 0 for each frame, and a `checksum` with hash = FNV-1a 32 over the 8 bytes (seed u32, frame u32, both little-endian). Both bots of a match compute the same hash, so a real mismatch shows a server fault.
9. In a fighting scenario file, `start_clients`, `step_clients` and `max_clients` count players. They must be even. 100 matches = 200 players.
10. In a fighting run, the `rtt_us` histogram of the load generator holds the client-to-client delay, and `rtt_p99_us` limits it. The `proc_us` histogram of the load generator holds the `server_proc_us` of the relayed inputs. The delay is measured by the receiving bot: its clock now − `client_time` of the relayed input (both bots run in one process).

Event kinds: 1 `match_start`, 2 `checksum`, 3 `desync`, 4 `ack`.

## 2. Fixed-point math (for the game milestones)

- Use integers only. Never use floats in the simulation.
- One unit of the simulation is 1/256 metre. This is the value of `fixed_point_fraction_bits` = 8.
- Every operand must have an absolute value below 2^26. Then a product is below 2^52. JavaScript doubles and LuaJIT numbers keep it exact.
- `mul(a, b)` = floor(a × b ÷ 256). Floor rounds toward minus infinity.
- `div(a, b)` = trunc(a × 256 ÷ b). Trunc rounds toward zero. `b` is not 0.
- Angles use 1,024 units for one turn. Sine and cosine come from a 1,024-entry table with 16,384 as scale. The table file is added in the racing milestone. Never calculate it at run time.
- The map is 4,000 m × 4,000 m. The largest coordinate is 1,024,000 units (below 2^20).

## 3. Random numbers and state hashes

- Random numbers: xorshift32 with the seed in `constants.json`.
  `x ^= x << 13; x ^= x >> 17; x ^= x << 5`. Keep 32 bits after each step.
- State hash: FNV-1a 32-bit over the state bytes. Offset basis 2166136261. Prime 16777619.
- Write the state bytes as little-endian integers. Sort players by ID.
- Fighting checksum for bots: the FNV-1a 32-bit hash of `match_seed (u32)` followed by `tick (u32)`.

## 4. Metrics format

- Each source writes one JSON line each second. A source is a server or the load generator.
- A counter or a histogram holds the values since the previous line. A gauge holds the value now.
- A histogram is `{"max": <u32>, "b": [[<index>, <count>], ...]}`. Only buckets with a count above 0 appear.
- Values are in microseconds. The bucket index of a value `v`:
  - `v < 32`: index = `v`.
  - Otherwise: `msb` = position of the highest set bit of `v`, `shift = msb - 5`, index = `32 + (msb - 5) × 32 + ((v >> shift) & 31)`.
  - The quantile uses the lowest value of the bucket. The error is at most 3%.

| Field | Type | Meaning |
| --- | --- | --- |
| ts_ms | i64 | Unix time in ms |
| interval_ms | i64 | Time since the previous line |
| source | string | `server` or `loadgen` |
| lang | string | Server language (`go`, `java` ...) |
| scenario | string | Scenario name |
| transport | string | `udp` or `ws` (load generator only) |
| step | int | Load step number (load generator only) |
| clients | int | Gauge. Sessions on the server, running bots on the load generator. |
| packets_in, packets_out, bytes_in, bytes_out | u64 | Counters |
| fanout_in | u64 | Counter. Load generator only. Room messages from other players. These are not in `packets_in`. |
| desyncs | u64 | Counter. Server only. Checksum or result mismatches (fighting). |
| errors | u64 | Counter. Invalid packets and failed writes. |
| disconnects | u64 | Counter. Closed or timed-out sessions. |
| cpu_usec | u64 | CPU time in the interval |
| mem_bytes, mem_source | u64, string | Gauge. `cgroup` (`memory.current` of the server container) or `process` (runtime memory of the process; used by the load generator and outside containers). |
| heap_bytes | u64 | Gauge. Runtime heap. |
| gc_count, gc_pause_max_us, gc_pause_total_us | u64 | GC cycles and pauses in the interval |
| rtt_us | histogram | Load generator. Round-trip time. |
| proc_us | histogram | Server. `server_proc_us` of each reply. |
| tick_us | histogram | Server. Tick time (games with a tick) |

## 5. Scenario file and load steps

A scenario file in `scenarios/` has these parts. Each part is one JSON object.

- `scenario`, `transport`, `lang`
- `targets`: list of server addresses. Client number N uses target `N mod length`. A server with 4 processes lists 4 ports. The load generator, not the server, picks the process.
- `server`: `command` (list), `ready_url` (an HTTP address that answers 200 when the server is ready; the server has `/healthz`). Without `command`, the runner uses a server that already runs.
- `load`: `start_clients`, `step_clients`, `max_clients`, `step_seconds`, `warmup_seconds`, `msg_per_sec`, `payload_bytes`
- `limits`: `rtt_p99_us`, `error_rate`, and for fighting `proc_p99_us` (the p99 of the server relay time; the step fails when `proc_us` p99 is above it)

The runner starts with `start_clients`. After each step it adds `step_clients`. It stops at the first step that goes out of a limit, or at `max_clients`.
The capacity is the last step that stayed in all limits.
The runner ignores the data of the first `warmup_seconds` of the run. A metrics line counts only when its whole interval is after the warm-up. The report allows a tolerance of 100 ms, because the timer of each source has a small jitter.
A step fails when one of these is true:
- The p99 RTT is above `rtt_p99_us`.
- Lost packets and errors, divided by the sent packets, are above `error_rate`.
- Disconnects, divided by the number of clients, are above `error_rate`.
- The server errors, divided by the packets that the server received, are above `error_rate`.
A run is invalid when the load generator CPU use is above 70% of the machine.
The runner does not yet check network use or run the 10-minute confirm step.

## 6. Server contract

Every server (all languages) follows these rules. The Go server is the reference. When this text and the Go server differ, tell the orchestrator.

### Command line and image

- The command line flags are: `-lang <label>` (default is the language), `-scenario echo|room|fighting` (default `echo`), `-udp <addr>` (default `:9000`), `-ws <addr>` (default `:9001`), `-metrics <file>` (default `server-metrics.jsonl`) and `-log-level debug|info|warn|error` (default `info`).
- An unknown scenario stops the server with exit code 1 and one `ERROR` log line.
- The server stops on SIGTERM and SIGINT. It closes the sockets and the metrics file.
- The Docker image is `mpbench-<language>-server`. The `ENTRYPOINT` is the server, so `docker run ... <image> -scenario echo -udp :9000 -ws :9001 -metrics /metrics/server.jsonl` works. Build the image from the repository root with `docker build -f servers/<language>/Dockerfile`. The image holds a release build.

### Network

- UDP: one socket. One datagram is one packet. The remote address (IP and port) identifies the session.
- WebSocket: path `/ws`, binary frames only, one packet in one frame. A frame of exactly 1,201 bytes is an invalid packet (too long): the server counts one error and keeps the connection. A frame above 1,201 bytes closes the connection. A text frame is an invalid packet: the server counts one error and keeps the connection. Each connection is one session.
- HTTP `GET /healthz` on the WebSocket port answers 200 when the server is ready.
- All packet rules of section 1 apply. A rejected packet makes no reply.

### Sessions

- A session ID is a u32 above 0. IDs are not reused while the session lives.
- A session ends when: the WebSocket closes; no packet arrives for 30 s (`idle_timeout`); or the server stops.
- The server has at most 200,000 sessions. A `join` above this limit is rejected and counts one error.
- The server calls the game with `join` before it sends `welcome`, and with `leave` when the session ends.

### Metrics file and logs

- The server writes one metrics line each second (section 4) with `source` = `server`. It sets `lang`, `scenario`, `clients`, the counters, `errors`, `disconnects`, `cpu_usec`, `mem_bytes`, `mem_source` and `proc_us`. It sets the GC fields when the runtime has a GC (0 otherwise) and `heap_bytes` when it knows the runtime heap.
- `proc_us` holds `server_proc_us` of each packet that the server sends in reply to a packet. The server measures from the socket read to the socket write.
- Inside a container the server reads memory from `/sys/fs/cgroup/memory.current` (`mem_source` = `cgroup`) and CPU from `usage_usec` in `/sys/fs/cgroup/cpu.stat`. Outside a container, it uses the process values and `mem_source` = `process`.
- Logs are JSON lines on stderr: `time`, `level`, `msg`, `service` (`<language>-server`). A rejected packet logs a `WARN` line `packet rejected` with `reason`, `remote` and, when known, `session`, `type`, `bytes`. The server writes at most 5 such lines each second and puts the number of dropped lines in `suppressed_since_last_log`.

### Several processes (Node.js, Lua and Python only)

A language with one thread of execution uses several processes on a 4 vCPU container. The flag is `-processes <n>` (default 1). Java, Go, Rust and C# use all cores in one process. They do not have this flag. An unknown flag stops the server with exit code 1 and one `ERROR` line.

- With `n` above 1, the first process is the launcher. It starts `n` worker processes of the same program with `-processes 1`. The launcher does no network work. It stops the workers on SIGTERM and exits when one worker exits.
- Worker `i` (0 to `n`−1) listens on UDP port `udp + i` and WebSocket port `ws + i`. It writes its metrics to `<metrics>.<i>` (for example `server.jsonl.0`). It sets `lang` and `scenario` as usual.
- Players of different workers are never in the same match. The load generator picks the worker: client N uses `targets[N mod length]`. In the fighting scenario the two bots of one match are pair K (K = N div 2) and both use `targets[K mod length]`, so a match never splits over two workers. A room has players of one worker only.
- The launcher starts workers 1 to `n`−1 first. It starts worker 0 when the others answer `/healthz`. So `/healthz` of worker 0 means that all workers are ready.
- The report merges the files `server.jsonl.0` to `server.jsonl.<n-1>` by line number: counters, `clients`, GC fields and histograms add up. `cpu_usec` and `mem_bytes` with `mem_source` = `cgroup` take the largest value, because all workers read the same cgroup.
