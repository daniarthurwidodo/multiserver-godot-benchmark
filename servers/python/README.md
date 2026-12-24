# Python server

CPython 3.13, `asyncio` and `websockets`. The modules are the packages in `mpbench/`. See `protocol/SPEC.md` section 6.

The scenarios are `echo`, `room` and `fighting`. The `fighting` scenario uses the UDP reliability layer (`mpbench/session/reliability.py`).

## Build and test

Build from the repository root. The build runs the unit tests.

    docker build -f servers/python/Dockerfile -t mpbench-python-server .

## One process

    docker run --rm -p 9000:9000/udp -p 9001:9001 -v "$PWD/reports:/metrics" mpbench-python-server \
      -scenario room -udp :9000 -ws :9001 -metrics /metrics/server.jsonl

## Several processes

Use `-processes <n>` (1 to 64, default 1) on a container with several CPUs. With `n` above 1, the first process is a launcher. It starts `n` workers of the same program.

Worker `i` uses UDP port `udp + i`, WebSocket port `ws + i` and the metrics file `<metrics>.<i>`. The launcher starts workers `n-1` to 1, waits for their `/healthz`, then starts worker 0. So `/healthz` of worker 0 means that all workers are ready. The launcher stops the workers on SIGTERM and SIGINT. If one worker exits, it stops the others and exits with code 1.

Example with 4 workers (UDP 9000 to 9003, WebSocket 9100 to 9103, files `server.jsonl.0` to `server.jsonl.3`):

    docker run --rm --cpus 4 \
      -p 9000-9003:9000-9003/udp -p 9100-9103:9100-9103 \
      -v "$PWD/reports:/metrics" mpbench-python-server \
      -scenario room -udp :9000 -ws :9100 -processes 4 -metrics /metrics/server.jsonl

The scenario file lists the four WebSocket (or UDP) addresses in `targets`.
