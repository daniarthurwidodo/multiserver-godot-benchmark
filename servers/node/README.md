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
| `src/session` | Sessions, idle timeout, packet checks, `server_proc_us` |
| `src/matchmaking` | Puts players in matches |
| `src/match` | Runs the game of one match |
| `src/games` | The rules of each scenario (`echo`, `room`) |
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

`-lang` (default `node`), `-scenario echo|room`, `-udp`, `-ws`, `-metrics`, `-log-level debug|info|warn|error`.
Use one or two dashes. Use a space or `=` before the value.

## Notes

- An empty UDP host (`:9000`) binds IPv4 only. The WebSocket port binds IPv4 and IPv6.
- A WebSocket frame above 1,201 bytes closes the connection. A frame of 1,201 bytes goes to the decoder, which rejects it.
- A text frame is an invalid packet. It counts one error and the connection stays open.
- `ws` runs without the optional `bufferutil` and `utf-8-validate` packages.
