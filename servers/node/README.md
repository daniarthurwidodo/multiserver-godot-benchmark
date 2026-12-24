# Node.js server

This server runs the echo and room broadcast scenarios. It behaves like the Go reference in `servers/go`.

## Stack

- Node.js 26 (current LTS). Plain JavaScript, ES modules, JSDoc.
- `ws` (version 8.23.4) for WebSocket. The built-in `dgram` module for UDP.
- One process and one event loop. The app wiring owns all state. Nothing else is global.

## Modules

| Folder | Function |
| --- | --- |
| `src/app` | Reads the flags, makes all objects, starts and stops the server |
| `src/transport` | UDP and WebSocket. It knows nothing about sessions. |
| `src/session` | Sessions, idle timeout, packet checks, `server_proc_us`, UDP reliability (`reliability.js`: acks, resends, 64-seq window) |
| `src/matchmaking` | Puts players in matches |
| `src/match` | Runs the game of one match |
| `src/games` | The rules of each scenario (`echo`, `room`, `fighting`) |
| `src/protocol`, `src/metrics`, `src/applog` | Shared base: codec, metrics, JSON logs |

Allowed imports: `session` uses `transport`. `matchmaking` uses `session` and `match`. `games` uses `match`.
Only `app` uses all modules. The test `test/boundary` checks these rules.
A new game changes only `src/games` and `src/app/app.js`.

## Commands

Run all commands from the repository root.

- Build the image and run the unit tests: `docker build -f servers/node/Dockerfile -t mpbench-node-server .`
- Run the server: `docker run --rm -p 9000:9000/udp -p 9001:9001 -v "$PWD/reports:/metrics" mpbench-node-server -scenario room -udp :9000 -ws :9001 -metrics /metrics/server.jsonl`
- Run the E2E tests: `E2E_IMAGE=mpbench-node-server E2E_CONTAINER_ENGINE=docker go test ./e2e/ -count=1`

The image build fails when a unit test fails.

## Flags

`-lang` (default `node`), `-scenario echo|room|fighting`, `-udp`, `-ws`, `-metrics`, `-log-level debug|info|warn|error`, `-processes <n>` (default 1, from 1 to 64).
Use one or two dashes. Use a space or `=` before the value.

## Several processes

With `-processes n` above 1, the program is a launcher. It does no network work. It starts `n` workers of the same program with `-processes 1`.
Worker `i` listens on UDP port `udp + i` and WebSocket port `ws + i`. It writes its metrics to `<metrics>.<i>`.
The launcher starts workers `n-1` to 1 first and waits for `GET /healthz` of each (up to 30 s). It starts worker 0 last.
`/healthz` of worker 0 means that all workers are ready.

Example with 4 processes on 4 vCPU. The server uses UDP 9000-9003, WebSocket 9100-9103 and the files `server.jsonl.0` to `server.jsonl.3`:

`docker run --rm --cpus 4 -p 9000-9003:9000-9003/udp -p 9100-9103:9100-9103 -v "$PWD/reports:/metrics" mpbench-node-server -scenario room -udp :9000 -ws :9100 -processes 4 -metrics /metrics/server.jsonl`

The launcher passes SIGTERM and SIGINT to the workers. It waits 5 s, then it sends SIGKILL. It exits 0.
When a worker exits by itself, the launcher stops the others, logs one ERROR line and exits 1.

## Reliability and fighting

Only the `fighting` scenario uses the UDP reliability layer. Echo and room packets keep the ack fields at 0. WebSocket sessions skip the layer.
One timer runs every 10 ms and visits only the sessions that have a resend or an ack to do. No packet has its own timer.
The `fighting` game relays inputs, compares checksums and results, and counts `desyncs` in the metrics line.

## Notes

- An empty UDP host (`:9000`) binds IPv4 only. The WebSocket port binds IPv4 and IPv6.
- A WebSocket frame above 1,201 bytes closes the connection. A frame of 1,201 bytes goes to the decoder, which rejects it.
- A text frame is an invalid packet. It counts one error and the connection stays open.
- `ws` runs without the optional `bufferutil` and `utf-8-validate` packages.
