"""Write the M2 baseline scenario files to scenarios/baseline/.

Usage: python3 scenarios/make_baselines.py [--profile dev|full] [--engine docker|podman]
One file for each language, scenario, transport and CPU size. Run them with `make baselines`.
"""
import argparse
import json
import pathlib

LANGUAGES = ["go", "rust", "java", "csharp", "node", "lua", "python"]
MULTI_PROCESS_LANGUAGES = {"node", "lua", "python"}
CASES = [("echo", "udp"), ("echo", "ws"), ("room", "ws")]
CPU_SIZES = [1, 4]
PROCESSES_FOR_FOUR_CPUS = 4

UDP_PORT = 9000
WS_PORT = 9001
MULTI_WS_PORT = 9100
LOCALHOST = "127.0.0.1"
MEMORY_LIMIT = "8g"
MSG_PER_SEC = 20
PAYLOAD_BYTES = 32
LIMITS = {"rtt_p99_us": 100000, "error_rate": 0.001}

PROFILES = {
    "dev": {"step_seconds": 10, "warmup_seconds": 2},
    "full": {"step_seconds": 120, "warmup_seconds": 60},
}
# The room scenario fills rooms of 50 players, so it steps by 50.
LOAD_BY_SCENARIO = {
    "echo": {"start_clients": 100, "step_clients": 100, "max_clients": 5000},
    "room": {"start_clients": 50, "step_clients": 50, "max_clients": 1000},
}


def server_command(engine, language, scenario, cpus):
    image = f"mpbench-{language}-server"
    base = [engine, "run", "--rm", "--name", "mpbench-{run_id}", "--cpus", str(cpus), "--memory", MEMORY_LIMIT]
    tail = ["-v", "{run_dir}:/metrics", image, "-scenario", scenario]
    if cpus > 1 and language in MULTI_PROCESS_LANGUAGES:
        count = PROCESSES_FOR_FOUR_CPUS
        ports = ["-p", f"{UDP_PORT}-{UDP_PORT + count - 1}:{UDP_PORT}-{UDP_PORT + count - 1}/udp",
                 "-p", f"{MULTI_WS_PORT}-{MULTI_WS_PORT + count - 1}:{MULTI_WS_PORT}-{MULTI_WS_PORT + count - 1}"]
        flags = ["-udp", f":{UDP_PORT}", "-ws", f":{MULTI_WS_PORT}", "-processes", str(count)]
    else:
        ports = ["-p", f"{UDP_PORT}:{UDP_PORT}/udp", "-p", f"{WS_PORT}:{WS_PORT}"]
        flags = ["-udp", f":{UDP_PORT}", "-ws", f":{WS_PORT}"]
    return base + ports + tail + flags + ["-metrics", "/metrics/server.jsonl"]


def targets_for(language, transport, cpus):
    multi = cpus > 1 and language in MULTI_PROCESS_LANGUAGES
    count = PROCESSES_FOR_FOUR_CPUS if multi else 1
    base = (UDP_PORT if transport == "udp" else (MULTI_WS_PORT if multi else WS_PORT))
    return [f"{LOCALHOST}:{base + index}" for index in range(count)]


def ready_url(language, cpus):
    multi = cpus > 1 and language in MULTI_PROCESS_LANGUAGES
    return f"http://{LOCALHOST}:{MULTI_WS_PORT if multi else WS_PORT}/healthz"


def build_scenario(engine, profile, language, case, cpus):
    scenario, transport = case
    load = {**LOAD_BY_SCENARIO[scenario], **PROFILES[profile], "msg_per_sec": MSG_PER_SEC, "payload_bytes": PAYLOAD_BYTES}
    return {
        "scenario": scenario,
        "transport": transport,
        "lang": language,
        "targets": targets_for(language, transport, cpus),
        "server": {"command": server_command(engine, language, scenario, cpus), "ready_url": ready_url(language, cpus)},
        "load": load,
        "limits": LIMITS,
    }


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--profile", choices=sorted(PROFILES), default="dev")
    parser.add_argument("--engine", choices=["docker", "podman"], default="docker")
    options = parser.parse_args()
    folder = pathlib.Path(__file__).parent / "baseline"
    folder.mkdir(exist_ok=True)
    for language in LANGUAGES:
        for case in CASES:
            for cpus in CPU_SIZES:
                config = build_scenario(options.engine, options.profile, language, case, cpus)
                name = f"{language}-{case[0]}-{case[1]}-{cpus}vcpu.json"
                (folder / name).write_text(json.dumps(config, indent=2) + "\n")
    print(f"wrote {len(LANGUAGES) * len(CASES) * len(CPU_SIZES)} files to {folder}")


if __name__ == "__main__":
    main()
