# Build from the repository root: docker build -f servers/csharp/Dockerfile -t mpbench-csharp-server .
# Run the unit tests:           docker build -f servers/csharp/Dockerfile --target test -t mpbench-csharp-test .
#
# Runtime: .NET 10 (the newest LTS with sdk and aspnet images on mcr.microsoft.com).
# The image holds a Release build and the default runtime settings. No DOTNET_ variable is set.
#   GC mode       The Web SDK sets System.GC.Server=true in runtimeconfig.json. With 1 CPU the runtime
#                 uses workstation GC. With 2 or more CPUs it uses server GC. Concurrent GC stays on.
#   Tiered PGO    on (the .NET 10 default). No ReadyToRun.
# The server writes the GC mode in its "server starting" log line.
FROM mcr.microsoft.com/dotnet/sdk:10.0 AS restore
WORKDIR /src/servers/csharp
COPY servers/csharp/MpBench.slnx ./
COPY servers/csharp/src/Server/Server.csproj src/Server/
COPY servers/csharp/tests/Server.Tests/Server.Tests.csproj tests/Server.Tests/
RUN dotnet restore MpBench.slnx

FROM restore AS test
COPY servers/csharp ./
COPY protocol/constants.json /src/protocol/constants.json
COPY protocol/vectors /src/protocol/vectors
RUN dotnet test MpBench.slnx -c Release --no-restore

FROM restore AS publish
COPY servers/csharp/src ./src
RUN dotnet publish src/Server/Server.csproj -c Release --no-restore -o /out

FROM mcr.microsoft.com/dotnet/aspnet:10.0
WORKDIR /app
COPY --from=publish /out ./
# The server sets its own ports with -udp and -ws. The base image port setting only makes a warning.
ENV ASPNETCORE_HTTP_PORTS=
ENTRYPOINT ["dotnet", "/app/Server.dll"]
