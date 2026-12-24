# Build from the repository root: docker build -f servers/lua/Dockerfile -t mpbench-lua-server .
# Stages: luv (build the libuv binding), test (run the unit tests), final image (runtime only).

FROM debian:bookworm-slim AS luv
RUN apt-get update \
    && apt-get install -y --no-install-recommends luajit libluajit-5.1-dev cmake gcc g++ make git ca-certificates \
    && rm -rf /var/lib/apt/lists/*
RUN git clone --depth 1 --branch 1.48.0-2 --recurse-submodules --shallow-submodules \
    https://github.com/luvit/luv.git /luv
WORKDIR /luv
RUN cmake -B build -DCMAKE_BUILD_TYPE=Release -DWITH_LUA_ENGINE=LuaJIT -DLUA_BUILD_TYPE=System \
      -DWITH_SHARED_LIBUV=Off -DBUILD_MODULE=On -DBUILD_SHARED_LIBS=Off -DBUILD_STATIC_LIBS=Off \
    && cmake --build build -j4

FROM debian:bookworm-slim AS runtime-base
RUN apt-get update \
    && apt-get install -y --no-install-recommends luajit \
    && rm -rf /var/lib/apt/lists/*
COPY --from=luv /luv/build/luv.so /usr/local/lib/lua/5.1/luv.so

FROM runtime-base AS test
RUN apt-get update \
    && apt-get install -y --no-install-recommends lua-dkjson \
    && rm -rf /var/lib/apt/lists/*
ENV LUA_PATH="/usr/share/lua/5.1/?.lua;;"
ENV MPBENCH_PROTOCOL_DIR=/protocol
COPY protocol/constants.json /protocol/constants.json
COPY protocol/vectors /protocol/vectors
COPY servers/lua /app
WORKDIR /app
RUN luajit test/run.lua

FROM runtime-base
COPY --from=test /app/main.lua /app/main.lua
COPY --from=test /app/src /app/src
ENTRYPOINT ["luajit", "/app/main.lua"]
