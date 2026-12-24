# Lua (LuaJIT) server

The server runs on LuaJIT with `luv` (libuv). It has the echo, room and fighting scenarios.
UDP sessions of the fighting scenario use the reliability layer (`src/session/reliability.lua`).

## Build and test

Run these commands from the repository root:

```
docker build -f servers/lua/Dockerfile -t mpbench-lua-server .
E2E_IMAGE=mpbench-lua-server E2E_CONTAINER_ENGINE=docker go test ./e2e/ -count=1
```

The Docker build runs the unit tests (`luajit test/run.lua`). The build fails when a test fails.
The boundary check is `luajit boundary/check.lua`.

## One process

```
docker run --rm --cpus 1 -p 9000:9000/udp -p 9001:9001 -v $PWD/reports:/metrics mpbench-lua-server \
  -scenario room -udp :9000 -ws :9001 -metrics /metrics/server.jsonl
```

## Several processes

Use `-processes <n>` (1 to 64, default 1) on a container with several vCPUs.
With `n` above 1, the first process is a launcher. It starts `n` workers of the same program.
Worker `i` listens on UDP port `udp + i` and WebSocket port `ws + i`. It writes `<metrics>.<i>`.

The launcher starts workers `n-1` to 1 first. It waits for their `/healthz`. Then it starts worker 0.
So `/healthz` of worker 0 means that all workers are ready.
The launcher forwards SIGTERM and SIGINT to the workers. It exits 0 after they stop.
When one worker exits by itself, the launcher stops the others and exits 1.

Example with 4 workers (UDP 9000 to 9003, WebSocket 9100 to 9103):

```
docker run --rm --cpus 4 \
  -p 9000-9003:9000-9003/udp -p 9100-9103:9100-9103 -v $PWD/reports:/metrics mpbench-lua-server \
  -scenario room -udp :9000 -ws :9100 -processes 4 -metrics /metrics/server.jsonl
```

The metrics files are `server.jsonl.0` to `server.jsonl.3`.
In the scenario file, list the four WebSocket (or UDP) ports in `targets`.
