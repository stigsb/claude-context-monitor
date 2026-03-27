BINARIES := gsd-context-monitor gsd-statusline
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: all clean $(BINARIES)

all: $(BINARIES)

gsd-context-monitor:
	go build -ldflags "$(LDFLAGS)" -o $@ ./cmd/$@

gsd-statusline:
	go build -ldflags "$(LDFLAGS)" -o $@ ./cmd/$@

clean:
	rm -f $(BINARIES)

install: all
	install -m 755 gsd-context-monitor $(GOPATH)/bin/ 2>/dev/null || install -m 755 gsd-context-monitor $(HOME)/go/bin/
	install -m 755 gsd-statusline $(GOPATH)/bin/ 2>/dev/null || install -m 755 gsd-statusline $(HOME)/go/bin/
