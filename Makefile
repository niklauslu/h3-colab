.PHONY: all web web-dev build test vet install clean-bin

PREFIX ?= /usr/local/bin

all: web build

web:
	cd web && npm run build

web-dev:
	cd web && npm run dev

build:
	go build -o h3ctl/h3ctl ./h3ctl/cmd/h3ctl

test:
	go test -v -count=1 ./h3ctl/... ./runtime/...

vet:
	go vet ./h3ctl/... ./runtime/...

install:
	go build -o $(PREFIX)/h3ctl ./h3ctl/cmd/h3ctl

clean-bin:
	rm -f h3ctl/h3ctl
