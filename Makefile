APP_NAME := ascii_yt
MAIN := ./cmd/ascii_yt

.PHONY: run build build-darwin clean fmt test

run:
	go run $(MAIN)

build:
	mkdir -p bin
	go build -o bin/$(APP_NAME) $(MAIN)

build-darwin:
	mkdir -p dist
	GOOS=darwin GOARCH=amd64 go build -o dist/$(APP_NAME)-darwin-amd64 $(MAIN)
	GOOS=darwin GOARCH=arm64 go build -o dist/$(APP_NAME)-darwin-arm64 $(MAIN)

fmt:
	go fmt ./...

clean:
	rm -rf bin dist
