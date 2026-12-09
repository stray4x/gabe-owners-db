BIN := bin/gabedb

.PHONY: build run test fmt vet check clean

build:
	go build -o $(BIN) ./cmd/gabedb

# Example: make run ARGS="init data"
run: build
	./$(BIN) $(ARGS)

test:
	go test -race -short ./...

fmt:
	gofmt -w .

vet:
	go vet ./...

# Same checks as CI.
check:
	@unformatted=$$(gofmt -l .); if [ -n "$$unformatted" ]; then echo "These files need gofmt:"; echo "$$unformatted"; exit 1; fi
	go vet ./...
	go test -race -short ./...

clean:
	rm -rf bin
