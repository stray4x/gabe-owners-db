BIN := bin/gabedb

# PostgreSQL that the differential tests compare with; byte-order text sorting, as our database sorts text.
PG_IMAGE := postgres:18.6
PG_CONTAINER := gabedb-postgres
PG_PORT := 55432
PG_DSN := postgres://postgres:gabedb@localhost:$(PG_PORT)/postgres

# Fuzz targets that test-long runs, as package:target.
FUZZ := internal/storage/page:FuzzPage internal/storage/tuple:FuzzDecode internal/types:FuzzFloat internal/query/parser:FuzzParse internal/query/executor:FuzzLike
FUZZTIME := 30s

.PHONY: build run test fmt vet check clean update-golden test-long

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

# Removes a container left by an interrupted run, starts PostgreSQL, rewrites tests/sql/testdata/*.golden, stops it; by hand only.
update-golden:
	-docker rm -f $(PG_CONTAINER) >/dev/null 2>&1
	docker run -d --rm --name $(PG_CONTAINER) -p $(PG_PORT):5432 -e POSTGRES_PASSWORD=gabedb -e POSTGRES_INITDB_ARGS="--locale=C --encoding=UTF8" $(PG_IMAGE) >/dev/null
	PG_DSN=$(PG_DSN) go test -count=1 ./tests/sql -run TestDifferential -update; status=$$?; docker stop $(PG_CONTAINER) >/dev/null; exit $$status

# Long checks, by hand only: every test without -short, then each fuzz target for FUZZTIME.
test-long:
	go test -race -count=1 ./...
	@for f in $(FUZZ); do pkg=$${f%%:*}; target=$${f##*:}; echo "fuzz $$target ($(FUZZTIME))"; go test -run '^$$' -fuzz "^$$target$$" -fuzztime $(FUZZTIME) ./$$pkg || exit 1; done

clean:
	rm -rf bin
