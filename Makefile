.PHONY: build run test clean

build: build-disk

build-disk: clean
	@mkdir bin
	go build -o bin/go-disk ./cmd/disk

run:
	go run .

test:
	go test ./...

clean:
	@rm -rf bin
