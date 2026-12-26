# metasucherengine — build, test and packaging helpers.
#
# POSIX make and /bin/sh recipes only: no bashisms, no GNU-make extensions,
# no generated files.

BINARY   ?= metasucherengine
PKG      ?= ./cmd/metasucherengine
SETTINGS ?= settings.yml
IMAGE    ?= metasucherengine:latest
GO       ?= go

.PHONY: all build run test vet fmt lint clean docker

all: build

# build: static binary in the repository root
build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "-s -w" -o $(BINARY) $(PKG)

# run: start the instance with settings.yml
run:
	$(GO) run $(PKG) -c $(SETTINGS)

# test: offline test suite (fixtures live in internal/**/testdata)
test:
	$(GO) test ./...

# vet: static analysis over every package
vet:
	$(GO) vet ./...

# fmt: rewrite every package with gofmt
fmt:
	gofmt -w $$($(GO) list -f '{{.Dir}}' ./...)

# lint: fail if any file needs gofmt, then vet
lint:
	@unformatted=$$(gofmt -l $$($(GO) list -f '{{.Dir}}' ./...)); \
	if [ -n "$$unformatted" ]; then \
		echo "gofmt needed:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi
	$(GO) vet ./...

# clean: remove build output and coverage files
clean:
	rm -f $(BINARY) $(BINARY).exe coverage.out coverage.html
	rm -rf bin

# docker: build the image (no push)
docker:
	docker build -t $(IMAGE) .
