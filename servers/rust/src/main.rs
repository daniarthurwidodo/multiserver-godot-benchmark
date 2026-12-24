//! The Rust benchmark server. See protocol/SPEC.md section 6 for the contract.

mod app;
mod applog;
mod cli;
mod games;
mod match_;
mod matchmaking;
mod metrics;
mod protocol;
mod session;
mod transport;

#[cfg(test)]
mod boundary_tests;

use std::process::ExitCode;

const SERVICE_NAME: &str = "rust-server";

fn main() -> ExitCode {
    let cli = match cli::parse(std::env::args().skip(1)) {
        Ok(cli) => cli,
        Err(message) => return fail("bad flag", message),
    };
    if let Err(message) = applog::setup(SERVICE_NAME, &cli.log_level) {
        return fail("bad flag", message);
    }
    // available_parallelism reads the cgroup CPU quota, so a container with 1 CPU gets 1 worker thread.
    let worker_threads = std::thread::available_parallelism().map_or(1, |count| count.get());
    let runtime = match tokio::runtime::Builder::new_multi_thread().worker_threads(worker_threads).enable_all().build() {
        Ok(runtime) => runtime,
        Err(error) => return fail("start runtime failed", error.to_string()),
    };
    match runtime.block_on(app::run(cli.config)) {
        Ok(()) => ExitCode::SUCCESS,
        Err(message) => fail("server failed", message),
    }
}

fn fail(message: &str, error: String) -> ExitCode {
    applog::error(message, vec![("error", error.into())]);
    ExitCode::FAILURE
}
