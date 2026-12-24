# Build from the repository root: docker build -f servers/rust/Dockerfile -t mpbench-rust-server .
# Run the unit tests: docker build -f servers/rust/Dockerfile --target test -t mpbench-rust-test .
FROM rust:1-slim-bookworm AS deps
ENV CARGO_BUILD_JOBS=2
WORKDIR /src/servers/rust
COPY servers/rust/Cargo.toml servers/rust/Cargo.lock ./
# Build the dependencies once with a dummy source, so a change in src/ does not rebuild them.
RUN mkdir src && echo 'fn main() {}' > src/main.rs \
    && cargo build --release --locked \
    && cargo test --release --locked --no-run

FROM deps AS test
COPY protocol/constants.json /src/protocol/constants.json
COPY protocol/vectors /src/protocol/vectors
COPY servers/rust/src ./src
# Cargo compares file times, so touch the crate root to force a rebuild of the real source.
RUN touch src/main.rs && cargo test --release --locked

FROM deps AS build
COPY servers/rust/src ./src
RUN touch src/main.rs && cargo build --release --locked

FROM gcr.io/distroless/cc-debian12
COPY --from=build /src/servers/rust/target/release/mpbench-server /server
ENTRYPOINT ["/server"]
