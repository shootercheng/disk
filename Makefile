.PHONY: build run test clean

build: clean
	@mkdir bin
	go build -o bin/go-disk .

run:
	go run .

test:
	go test ./...

clean:
	@rm -rf bin
