# Godot client

This folder holds the Godot 4.8 test client for the benchmark.
The client speaks the packet format in `protocol/SPEC.md`.

## Files

- `protocol_codec.gd`: packet encode and decode (`ProtocolCodec`).
- `echo_check.gd`: headless echo check over UDP and WebSocket.
- `web_echo.tscn` and `web_echo.gd`: main scene. It runs the echo test over WebSocket in the web build.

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
