.PHONY: web build test run tidy docker clean

DATA_DIR ?= ./data
LISTEN ?= 127.0.0.1:8080

web:
	cd web && npm install && npm run build

tidy:
	go mod tidy

build: web
	CGO_ENABLED=0 go build -o bin/arecibo ./cmd/arecibo

build-go:
	CGO_ENABLED=0 go build -o bin/arecibo ./cmd/arecibo

test:
	CGO_ENABLED=0 go test ./...

run: build-go
	./bin/arecibo --data-dir $(DATA_DIR) --listen $(LISTEN)

run-demo: build-go
	./bin/arecibo --demo --data-dir $(DATA_DIR) --listen $(LISTEN)

docker:
	docker build -t arecibo:latest .

clean:
	rm -rf bin data web/node_modules
