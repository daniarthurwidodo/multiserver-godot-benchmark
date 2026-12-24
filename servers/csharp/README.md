# C# (.NET) server

Echo and room broadcast servers. They behave like `servers/go`.

## Stack

- .NET 10 (the newest LTS with `sdk` and `aspnet` images on `mcr.microsoft.com`), Release build, no ReadyToRun.
- WebSocket: ASP.NET Core Kestrel with `UseWebSockets`. Path `/ws`. `GET /healthz` answers 200.
- UDP: `System.Net.Sockets.Socket` with `ReceiveFromAsync` and a reusable buffer. A reply is a synchronous `SendTo`.
- A match is one `System.Threading.Channels` inbox and one reader task. The game code needs no locks.
- A WebSocket connection has an output queue and one send loop. The queue limit is 256 KB. A client above the limit is disconnected.

## Modules

`Server/App`, `Transport`, `Session`, `Matchmaking`, `Match`, `Games`. The shared base is `Protocol` (codec), `Metrics` and `Logging`.
`BoundaryTests` checks the module rules. It uses the same table as `servers/go/boundary`.
A new game changes only `Games/` and `App/ScenarioSetup.cs`.

## GC and runtime settings (record these with every result)

- No `DOTNET_` variable is set. The Web SDK sets `System.GC.Server=true`. With 1 CPU the runtime uses workstation GC. With 2 or more CPUs it uses server GC. Concurrent GC is on.
- The server writes `gc_server` and `gc_latency_mode` in the `server starting` log line.
- `gc_pause_max_us` comes from `GC.GetGCMemoryInfo`. The runtime keeps only the last GC of each kind. When many GCs of one kind run in one second, the value can be too low. `gc_pause_total_us` is exact.

## Differences from the Go server

- `server_proc_us` of a WebSocket reply stops when the frame goes into the output queue, not when the socket write ends. Go stops just before the write.
- A WebSocket frame above 1,201 bytes counts one error and closes the connection. Go closes without an error count.
- `heap_bytes` is `GC.GetTotalMemory(false)`.

## Commands

From the repository root:

```
docker build -f servers/csharp/Dockerfile --target test -t mpbench-csharp-test .   # unit tests
docker build -f servers/csharp/Dockerfile -t mpbench-csharp-server .               # release image
E2E_IMAGE=mpbench-csharp-server go test ./e2e/ -count=1                            # E2E tests
```
