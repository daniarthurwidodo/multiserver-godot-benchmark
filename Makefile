# One command for each job. Run `make help` to list them.
SCENARIO ?= scenarios/echo-udp.json
SERVER_IMAGE := mpbench-go-server
# Use ENGINE=podman if Docker gives a permission error.
ENGINE ?= docker


help:
	@echo "make check   - format check, vet, unit tests and the module boundary check"
	@echo "make build   - build bin/bench and bin/go-server"
	@echo "make image   - build the Go server Docker image"
	@echo "make e2e     - run the server E2E tests against a fresh Docker container"
	@echo "make bench SCENARIO=scenarios/echo-udp.json - run a scenario and make a report"
	@echo "make build-stats SERVER=go - clean image build of one server; saves build time and image size"
	@echo "make build-stats-all - the same for every server that has a Dockerfile"
	@echo "make baselines PROFILE=dev FILTER=go- - write the baseline scenarios and run each one, one at a time"
	@echo "make verify - run every check: Go checks, dashboard checks, build all images, E2E for every language"
	@echo "make dashboard-data - write dashboard/public/data/runs.json from reports/benchmark.db"
	@echo "make dashboard      - start the dashboard (npm run dev)"

check:
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed:"; gofmt -l .; exit 1)
	go vet ./...
	go test $$(go list ./... | grep -v /e2e)

build:
	go build -o bin/bench ./loadgen/cmd/bench
	go build -o bin/go-server ./servers/go/cmd/server

image:
	$(ENGINE) build -f servers/go/Dockerfile -t $(SERVER_IMAGE) .

e2e: image
	E2E_CONTAINER_ENGINE=$(ENGINE) go test ./e2e/ -count=1

bench: check build image
	./bin/bench run $(SCENARIO)

dashboard-data: build
	./bin/bench export

dashboard:
	cd dashboard && npm install && npm run dev

SERVER ?= go
SERVERS_WITH_DOCKERFILE := $(patsubst servers/%/Dockerfile,%,$(wildcard servers/*/Dockerfile))

build-stats: build
	./bin/bench build $(SERVER) -engine $(ENGINE)

build-stats-all: build
	for server in $(SERVERS_WITH_DOCKERFILE); do ./bin/bench build $$server -engine $(ENGINE) || exit 1; done

PROFILE ?= dev
FILTER ?=

baseline-files:
	python3 scenarios/make_baselines.py --profile $(PROFILE) --engine $(ENGINE)

baselines: build baseline-files
	files=$$(ls scenarios/baseline/$(FILTER)*.json); total=$$(echo "$$files" | wc -l | tr -d ' '); index=0; \
	for file in $$files; do index=$$((index + 1)); \
	MPBENCH_QUEUE=$$index/$$total ./bin/bench run $$file || echo "FAILED $$file"; \
	./bin/bench export || echo "export failed"; done

dashboard-check:
	cd dashboard && npm install --no-audit --no-fund && npm run typecheck && npm test && npm run build

images-all:
	for server in $(SERVERS_WITH_DOCKERFILE); do $(ENGINE) build -f servers/$$server/Dockerfile -t mpbench-$$server-server . || exit 1; done

e2e-all: images-all
	for server in $(SERVERS_WITH_DOCKERFILE); do echo "E2E $$server"; E2E_IMAGE=mpbench-$$server-server E2E_CONTAINER_ENGINE=$(ENGINE) go test ./e2e/ -count=1 || exit 1; done

verify: check dashboard-check e2e-all
