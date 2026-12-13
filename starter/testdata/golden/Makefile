# Example Studio: a fixture of the renderer's tests, not the runtime realm's template.
.DEFAULT_GOAL := help

help:
	@echo "lint test"

lint:
	docker run --rm -v "$(CURDIR)/repos/api:/work" -w /work mcr.microsoft.com/devcontainers/go:1.26@sha256:3333333333333333333333333333333333333333333333333333333333333333 sh -c 'test -z "$$(gofmt -l .)" && go vet ./...'
	docker run --rm -v "$(CURDIR)/repos/web:/work" -w /work mcr.microsoft.com/devcontainers/javascript-node:24@sha256:4444444444444444444444444444444444444444444444444444444444444444 sh -c 'npm run lint'

test:
	docker run --rm -v "$(CURDIR)/repos/api:/work" -w /work mcr.microsoft.com/devcontainers/go:1.26@sha256:3333333333333333333333333333333333333333333333333333333333333333 sh -c 'go test ./...'
	docker run --rm -v "$(CURDIR)/repos/web:/work" -w /work mcr.microsoft.com/devcontainers/javascript-node:24@sha256:4444444444444444444444444444444444444444444444444444444444444444 sh -c 'npm test'
