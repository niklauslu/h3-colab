.PHONY: all web web-dev build test vet install clean-bin

PREFIX ?= /usr/local/bin

all: web build

web:
	cd web && npm run build

web-dev:
	cd web && npm run dev

build:
	cd h3ctl && go build -o h3ctl ./cmd/h3ctl

test:
	cd h3ctl && go test -v -count=1 ./...

vet:
	cd h3ctl && go vet ./...

install:
	cd h3ctl && go build -o $(PREFIX)/h3ctl ./cmd/h3ctl

clean-bin:
	rm -f h3ctl/h3ctl
