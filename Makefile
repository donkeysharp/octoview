.PHONY: dev build web test test-go test-web lint lint-go lint-web e2e

web/node_modules: web/package-lock.json
	cd web && npm ci
	touch web/node_modules

web: web/node_modules
	cd web && npm run build

build: web
	go build -o bin/octoview ./cmd/octoview

dev: web/node_modules
	trap 'kill 0' INT TERM EXIT; \
	go run ./cmd/octoview serve & \
	(cd web && npm run dev) & \
	wait

test: test-go test-web

test-go:
	go test -race ./...

test-web: web/node_modules
	cd web && npm test

lint: lint-go lint-web

lint-go:
	@test -z "$$(gofmt -l cmd internal web/embed.go)" || (gofmt -l cmd internal web/embed.go; exit 1)
	go vet ./...

lint-web: web/node_modules
	cd web && npm run lint

e2e: build
	go build -o bin/fakegithub ./cmd/fakegithub
	cd web && npm run e2e
