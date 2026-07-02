APP=logmind

.PHONY: build run test bench clean docker-build docker-run lint

build:
	go build -ldflags="-w -s" -o $(APP) ./cmd/$(APP)

run:
	go run ./cmd/$(APP)

test:
	go test ./... -race

bench:
	go test ./tests/bench/... -bench=. -benchmem

clean:
	rm -f $(APP)

docker-build:
	docker build -t $(APP)/engine .

docker-run:
	docker compose up -d

lint:
	golangci-lint run ./...

git-hooks:
	git config core.hooksPath .githooks
