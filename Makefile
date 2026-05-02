BINARIES := claude-context-monitor claude-statusline
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: all clean $(BINARIES)

all: $(BINARIES)

claude-context-monitor:
	go build -ldflags "$(LDFLAGS)" -o $@ ./cmd/$@

claude-statusline:
	go build -ldflags "$(LDFLAGS)" -o $@ ./cmd/$@

clean:
	rm -f $(BINARIES)

install: all
	install -m 755 claude-context-monitor $(GOPATH)/bin/ 2>/dev/null || install -m 755 claude-context-monitor $(HOME)/go/bin/
	install -m 755 claude-statusline $(GOPATH)/bin/ 2>/dev/null || install -m 755 claude-statusline $(HOME)/go/bin/
