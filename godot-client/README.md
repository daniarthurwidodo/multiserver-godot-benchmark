# Godot client

This folder holds the Godot 4.8 test client for the benchmark.
The client speaks the packet format in `protocol/SPEC.md`.

## Files

- `protocol_codec.gd`: packet encode and decode, and the fighting payloads (`ProtocolCodec`).
- `echo_check.gd`: headless echo check over UDP and WebSocket.
- `web_echo.tscn` and `web_echo.gd`: echo test scene for the web build.
- `reliability.gd`: UDP reliability (seq, ack, resend, duplicate window). WebSocket does not use it.
- `fight_sim.gd`: the deterministic fighter and the state hash (`FightSim`).
- `rollback_session.gd`: rollback netcode, no network code (`RollbackSession`).
- `input_sender.gd`: decides which frames each input packet carries (`InputSender`).
- `fight_links.gd`: UDP and WebSocket links, and the `--debug-loss` option (`FightLinks`).
- `fight_net.gd`: one fighting client. It joins the pieces above (`FightNet`).
- `fight_bot.gd`: scripted inputs `a` and `b` for tests and for the `auto` option.
- `fight_check.gd`: headless bot. It plays one match and prints one `RESULT` line.
- `fight.tscn` and `fight.gd`: main scene (menu, game view, status line). Web and native.
- `codec_check.gd`, `reliability_check.gd`, `rollback_check.gd`: headless unit checks. They need no server.

## Set the editor path

Use the non-mono Godot 4.8 editor. The web export templates must be installed.

```sh
G=/Users/dani.widodo/Documents/apps/Godot_4.8.app/Contents/MacOS/Godot
```

The mono editor crashes without .NET 10. It cannot export for web. Do not use it.

## Run the headless echo check

Start the Go server. The check expects UDP 19000 and WebSocket 19001 by default.
Run the first command once after you add or rename a `class_name` script. It updates the class cache.

```sh
$G --headless --path godot-client --import
$G --headless --path godot-client --script res://echo_check.gd
```

Pass other values after `--`:

```sh
$G --headless --path godot-client --script res://echo_check.gd -- --host=127.0.0.1 --udp-port=21070 --ws-port=21071
```

The check must print `RESULT udp=true ws=true`.

## Export the web build

```sh
$G --headless --path godot-client --import
$G --headless --path godot-client --export-release "Web" build/web/index.html
```

The export is single thread. It needs no special HTTP headers.
Do not delete `build/.gdignore`. It stops Godot from importing the export output.

## Serve the build and open the test page

```sh
python3 -m http.server 21060 --bind 127.0.0.1 --directory godot-client/build/web
```

Open this page in a browser:

```
http://127.0.0.1:21060/index.html?ws=ws://127.0.0.1:21071/ws
```

A web build cannot open UDP. The page uses WebSocket only.
The page shows the state as text. It also writes the state to `window.__echoState` as a JSON string:

```js
JSON.parse(window.__echoState)
// {"phase":"done","pings_ok":20,"rtt_us":[...],"error":""}
```

The `phase` value is `connecting`, `joined`, `pinging`, `done` or `error`.
When `phase` is `error`, the `error` field holds the reason.
The browser clock has a coarse resolution, so `rtt_us` values are rounded to 100 microseconds.

## Fighting client (scenario ID 3)

Run the unit checks. Each one prints a `RESULT` line with `ok=true`:

```sh
$G --headless --path godot-client --script res://codec_check.gd
$G --headless --path godot-client --script res://reliability_check.gd
$G --headless --path godot-client --script res://rollback_check.gd
```

- `codec_check` reads `protocol/vectors/packets.json` and `protocol/constants.json`.
- `reliability_check` uses a fake link with a seeded 5% loss. All reliable messages arrive once.
- `rollback_check` runs two sessions over a fake link with delay, reordering and loss up to 30%. They must end with the same state and checksums as a plain lockstep run.

### Run a match with two headless bots

Start the Go server with `-scenario fighting`. Start two bots. The server pairs them.

```sh
$G --headless --path godot-client --script res://fight_check.gd -- --host=127.0.0.1 --port=21000 --transport=udp --slot-script=a
$G --headless --path godot-client --script res://fight_check.gd -- --host=127.0.0.1 --port=21000 --transport=udp --slot-script=b
```

Each bot prints `RESULT ok=true winner=<slot> frames=<n> rollbacks=<n> desyncs=<n> checksum_events=<n>` and more fields.
It exits with code 1 and prints `RESULT ok=false error=...` when the match fails.
`ok=true` needs the server result status 0 (same) and no desync event.
Other options: `--transport=ws` (use the WebSocket port), `--debug-loss=<percent>` (UDP only), `--timeout-s=<seconds>`.
The scene uses the same `FightNet` class, so the bot and the scene run the same code.

### Scene

The main scene is `fight.tscn`. It shows a menu (host, port, transport), then the game and a status line.
Keys: arrow left and right move, arrow up jumps, Z attacks.
Slot 0 is blue. Slot 1 is red.

Native build options go after `--`: `--host=`, `--port=`, `--transport=udp|ws`, `--auto=a|b`, `--debug-loss=<percent>`.
`--auto` skips the menu and plays the scripted inputs of the bot.
`--debug-loss` drops that share of incoming and outgoing packets in the client. It works for UDP only.

The web build offers WebSocket only. It reads the same options from the URL, for example:

```
http://127.0.0.1:21050/index.html?host=127.0.0.1&port=21001&auto=a
```

The page also writes the state as a JSON string to `window.__fightState`
(`phase`, `error`, `slot`, `frame`, `rollbacks`, `desyncs`, `checksum_events`, `result_status`, `finished`).

### Game rules (`fight_sim.gd`)

- Integers only. One unit is 1/256 m. The arena is 3,072 units (12 m) wide. Fighters do not block each other.
- Buttons (u16): 1 left, 2 right, 4 jump, 8 attack. Left and right together cancel.
- Move 16 units each frame. Jump speed 40, gravity 3 (units per frame and per frame squared).
- An attack lasts 20 frames. It hits on the frame where the attack timer is 12, when the other fighter is at most 384 units away in x and 256 units in y. A hit does 10 damage. Health starts at 100.
- A fighter cannot start an attack while its attack timer is above 0.
- The match ends after the frame where one fighter has 0 health, or after frame 599 (600 frames). The winner has more health. A tie goes to slot 0.
- The seed is the `match_start` seed. It is the start value of xorshift32. Two draws give the start offsets: slot 0 starts at 768 + (r mod 256), slot 1 at 2,304 - (r mod 256).
- The `result` message holds the winner slot, the index of the last simulated frame (599 for a full match) and the hash of the final state.

### State hash

The state at the end of frame f is an array of 11 values. Each value is written as u32 little-endian (a negative value uses two's complement). The hash is FNV-1a 32 over these 44 bytes, in this order:

| Index | Value |
| --- | --- |
| 0 | frames_done (f + 1) |
| 1 to 5 | slot 0: x, y, vy, health, attack_timer |
| 6 to 10 | slot 1: x, y, vy, health, attack_timer |

`y` is the height above the ground (0 = on the ground, up is positive). `vy` is the vertical speed.

### Rollback

- Input delay: 2 frames. A key press while frame N runs counts for frame N + 2. The inputs of frames 0 and 1 are 0 for both players.
- Prediction: a missing remote input is the last remote input that is known.
- A remote input that differs from the prediction rolls the game back to the saved state of that frame. The client runs the frames again up to the current frame.
- The client keeps the saved states of the last 32 frames. The rollback depth is at most 12 frames. At the limit the client stalls (it does not simulate) until remote inputs arrive.
- A client sends its input each tick (60 each second). Each packet repeats the last 4 frames.
- Checksums: the client sends a `checksum` event for frame f only when f is fully confirmed (both inputs of every frame up to f are known). The hash is of the state after the confirmed re-simulation, never of a predicted state.
- The match ends for a client when the frame with a KO, or frame 599, is confirmed. The client then sends `result`. It keeps sending inputs until the server reply arrives, because the other player can still need them.
- A `desync` event shows in the status line and in the log (`[fight] DESYNC ...`).

### Input catch-up (not in the SPEC)

The SPEC has no ack for input packets. When 4 input packets in a row get lost, the other client misses a frame for ever.
The sender cannot see this, but it knows when it waits (stalled, or finished). While it waits, each tick it sends one extra input packet.
The extra packets walk over the last 48 frames, 4 frames each. The packet format stays the same. The server relays them as normal inputs.

### Reliability

`reliability.gd` follows SPEC "Reliability (UDP, from M3)": a seq for every packet, `ack` and `ack_bits`, a 64-seq window for duplicates, a resend every 100 ms (20 times, then the client reports a disconnect), an `ack` event after 20 ms without a packet, and the 5-byte explicit `ack` for a duplicate that is more than 32 seq behind.
The client takes its session ID from the first server packet. WebSocket sets the reliability fields to 0 and ignores them.
While the client waits for the opponent, it sends a `ping` every 10 s, so the server does not end the idle session (30 s).
The ping in the status line is the time between a reliable packet and its ack (UDP). On WebSocket it is the join to welcome time.
