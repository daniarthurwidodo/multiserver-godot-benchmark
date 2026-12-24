# Protocol specification, version 1

All six servers, the load generator and the Godot client follow this document.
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
| 3 | input | Defined in the fighting, racing and battle royale milestones |
| 4 | snapshot | Defined in the racing and battle royale milestones |
| 5 | event | Defined in the fighting milestone |
| 6 | ping | Any bytes (0 to 1,169). The echo and room broadcast scenarios use it. |
| 7 | result | Defined in the fighting milestone |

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
- `seq` counts packets of one sender, from 1. `ack` and `ack_bits` are valid from the UDP reliability milestone (M3). Before M3, senders set them to 0 and receivers ignore them.
- **Fragments:** v1 has no fragmentation. A game splits a large snapshot into separate snapshot messages. Each message carries a part index and a part count in its own payload. The flag bit 1 stays reserved.
- WebSocket uses the same header. The reliability fields are redundant there. This keeps one codec in each language.

### Echo flow

1. Client sends `join` (payload = scenario ID 1).
2. Server sends `welcome` with the new session ID. It copies `client_time`.
3. Client sends `ping` with its own `client_time` and a payload.
4. Server sends the same `ping` back. It copies `client_time` and the payload. It sets `server_proc_us`.
5. Client calculates RTT = its clock now − `client_time`.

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
- `limits`: `rtt_p99_us`, `error_rate`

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
