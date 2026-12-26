SHELL := /bin/bash

ROOT_DIR := $(dir $(abspath $(lastword $(MAKEFILE_LIST))))
SERVER_DIR := $(ROOT_DIR)seven-framework-server
WEB_DIR := $(ROOT_DIR)seven-framework-web
include $(ROOT_DIR)scripts/go-toolchain.mk
VERSION ?= dev
SMOKE_DB ?= all

.PHONY: help doctor server-check web-install web-check check db-check db-new smoke-test release-test build release security-scan clean

help:
	@echo "Seven Framework monorepo"
	@echo "  make doctor         Check local tools, configuration and connections"
	@echo "  make server-check   Format, vet, and test the Go service"
	@echo "  make web-install    Install frozen frontend dependencies"
	@echo "  make web-check      Type-check, lint, and build the Web app"
	@echo "  make check          Run server and Web checks"
	@echo "  make db-new NAME=x  Create paired MySQL and PostgreSQL migrations"
	@echo "  make db-check       Check migration contracts without a database"
	@echo "  make smoke-test     Test migrations, login and permissions (SMOKE_DB=all|mysql|postgres)"
	@echo "  make release-test   Test a native release archive (set VERSION or ARCHIVE)"
	@echo "  make release        Build a local release package"

doctor:
	"$(ROOT_DIR)scripts/dev/doctor.sh"

server-check:
	$(MAKE) -C "$(SERVER_DIR)" fmt-check
	$(MAKE) -C "$(SERVER_DIR)" vet
	$(MAKE) -C "$(SERVER_DIR)" test
	"$(ROOT_DIR)scripts/check-ddd.sh"

web-install:
	cd "$(WEB_DIR)" && pnpm install --frozen-lockfile

web-check:
	cd "$(WEB_DIR)" && pnpm exec tsc -b
	cd "$(WEB_DIR)" && pnpm lint
	cd "$(WEB_DIR)" && pnpm build

check: server-check web-check

db-new:
	$(MAKE) -C "$(SERVER_DIR)" migrate-create

db-check:
	"$(ROOT_DIR)scripts/check-database-contracts.sh"

ARCHIVE ?= $(ROOT_DIR)dist/release/seven-framework-server_$(VERSION)_$(shell GOTOOLCHAIN=local go env GOHOSTOS)_$(shell GOTOOLCHAIN=local go env GOHOSTARCH).tar.gz
release-test: export SEVEN_ARCHIVE = $(ARCHIVE)
release-test: export SEVEN_SMOKE_DB = $(SMOKE_DB)
release-test:
	"$(ROOT_DIR)scripts/release/smoke.sh"

smoke-test: export SEVEN_SMOKE_DB = $(SMOKE_DB)
smoke-test: export SEVEN_SMOKE_RELEASE_DIR =
smoke-test:
	cd "$(SERVER_DIR)" && go test -v -count=1 -timeout=20m ./test/smoke

build:
	$(MAKE) -C "$(SERVER_DIR)" build-release VERSION="$(VERSION)"
	cd "$(WEB_DIR)" && pnpm build

release:
	"$(ROOT_DIR)scripts/release/build.sh" "$(VERSION)"

security-scan:
	gitleaks detect --source "$(ROOT_DIR)" --no-banner --redact

clean:
	$(MAKE) -C "$(SERVER_DIR)" clean
	rm -rf "$(WEB_DIR)dist" "$(ROOT_DIR)dist"
