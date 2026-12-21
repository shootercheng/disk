.PHONY: build run test clean

build: clean build-disk build-disk-tool

build-disk:
	@mkdir -p bin
	go build -o bin/go-disk ./cmd/disk

build-disk-tool: 
	@mkdir -p bin
	go build -o bin/go-disk-tools ./cmd/disk-tools

run:
	go run .

test:
	go test ./...

clean:
	@rm -rf bin
