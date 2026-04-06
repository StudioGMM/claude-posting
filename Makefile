BIN = claude-posting

.PHONY: build clean

build:
	go build -o $(BIN) .
	codesign -s - $(BIN) 2>/dev/null || true

clean:
	rm -f $(BIN)
