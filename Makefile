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
