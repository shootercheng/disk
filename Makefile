.PHONY: build build-disk build-disk-tool build-disk-web run run-web test clean

build: clean build-disk build-disk-tool build-disk-web

build-disk:
	@mkdir -p bin
	go build -o bin/go-disk ./cmd/disk

build-disk-tool:
	@mkdir -p bin
	go build -o bin/go-disk-tools ./cmd/disk-tools

build-disk-web:
	@mkdir -p bin
	go build -o bin/disk-web ./cmd/disk-web

run:
	go run ./cmd/disk

run-web:
	go run ./cmd/disk-web -s=scan.txt -a=advice.json -l=zh

test:
	go test -v ./...

clean:
	@rm -rf bin
