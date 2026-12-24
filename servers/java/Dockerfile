# Build from the repository root: docker build -f servers/java/Dockerfile -t mpbench-java-server .
#
# Release settings (the JVM flags are in ENTRYPOINT below):
#   GC mode:  G1 (-XX:+UseG1GC). The flag is explicit, because a JVM with 1 CPU would pick Serial GC by itself.
#   Heap:     -XX:MaxRAMPercentage=75 of the container memory (the JVM reads the cgroup limit).
#   Threads:  Netty sizes its event loops from availableProcessors(), which follows the container CPU limit.
#   Netty:    leak detection off, native epoll transport on Linux (NIO is the fallback).
#   No debug agents, no JMX, no remote debugging.
FROM maven:3.9-eclipse-temurin-21 AS build
WORKDIR /src/servers/java
COPY protocol/constants.json /src/protocol/constants.json
COPY protocol/vectors/packets.json /src/protocol/vectors/packets.json
COPY servers/java/pom.xml ./
COPY servers/java/src ./src
RUN mvn -B -q package

FROM eclipse-temurin:21-jre
COPY --from=build /src/servers/java/target/server.jar /app/server.jar
ENTRYPOINT ["java", "-XX:+UseG1GC", "-XX:MaxRAMPercentage=75", "-XX:+ExitOnOutOfMemoryError", \
  "-Dio.netty.leakDetection.level=disabled", "-jar", "/app/server.jar"]
