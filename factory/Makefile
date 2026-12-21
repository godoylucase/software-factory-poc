# Contrato de verificación de la factory. Son los targets del repo que la aloja
# sin los propios de su motor (glossary-check, test-depguard), para que quien
# cambia la factory la verifique desde acá sin leer archivos de afuera
# (docs/adr/0002-factory-boundary.md). `make check` es el gate.

SHELL := /bin/bash
.SHELLFLAGS := -eu -o pipefail -c

GOLANGCI_LINT_VERSION := v2.15.0
# Quien delega puede pasar su BIN_DIR para no instalar dos veces la misma
# versión: el binario lleva la versión en el nombre.
BIN_DIR ?= $(CURDIR)/bin
GOLANGCI_LINT := $(BIN_DIR)/golangci-lint-$(GOLANGCI_LINT_VERSION)

COVER_PROFILE := coverage.out

# Huella del contenido de los archivos versionados y no ignorados, para
# detectar si un comando reescribió algo sin depender de un árbol limpio.
TREE_FINGERPRINT := git ls-files -co --exclude-standard -z | xargs -0 shasum 2>/dev/null | shasum

.DEFAULT_GOAL := check

.PHONY: check fmt fmt-check lint test test-race test-integration cover vuln \
	generate generate-check tidy tidy-check build tools deploy

## check: gate completo (go.mod ordenado, formato sin reescribir, lint, tests con -race, vuln y generate sin diff)
check: tidy-check fmt-check lint test-race vuln generate-check
	@echo ">> make check (factory): OK"

## tools: instala las herramientas en la versión fijada
tools: $(GOLANGCI_LINT)

$(GOLANGCI_LINT):
	@echo ">> instalando golangci-lint $(GOLANGCI_LINT_VERSION) en $(BIN_DIR)"
	@mkdir -p "$(BIN_DIR)"
	curl -sSfL https://raw.githubusercontent.com/golangci/golangci-lint/$(GOLANGCI_LINT_VERSION)/install.sh \
		| sh -s -- -b "$(BIN_DIR)" $(GOLANGCI_LINT_VERSION)
	mv "$(BIN_DIR)/golangci-lint" "$@"

## fmt: aplica gofumpt y gci
fmt: $(GOLANGCI_LINT)
	@$(GOLANGCI_LINT) fmt

## fmt-check: falla si algún archivo no respeta gofumpt o gci (no reescribe)
fmt-check: $(GOLANGCI_LINT)
	@out="$$($(GOLANGCI_LINT) fmt --diff)"; \
	if [ -n "$$out" ]; then echo "$$out"; echo "ERROR: archivos sin formatear; corré 'make fmt'"; exit 1; fi

## lint: golangci-lint con .golangci.yml
# --allow-parallel-runners: dos targets que lintean a la vez (check y
# test-factory-standalone, por ejemplo) no fallan por el lock de golangci-lint.
lint: $(GOLANGCI_LINT)
	@$(GOLANGCI_LINT) run --allow-parallel-runners ./...

## test: tests unitarios
test:
	@go test ./...

## test-race: tests unitarios con el detector de carreras
test-race:
	@go test -race ./...

## test-integration: tests con build tag integration (verde si no hay ninguno)
test-integration:
	@pkgs="$$(grep -rlE --include='*_test.go' '^//go:build .*\bintegration\b' . | xargs -n1 dirname 2>/dev/null | sort -u || true)"; \
	if [ -z "$$pkgs" ]; then echo "sin tests de integración"; \
	else go test -race -tags integration $$pkgs; fi

## cover: perfil de cobertura y porcentaje total
cover:
	@go test -race -covermode=atomic -coverprofile=$(COVER_PROFILE) ./... && go tool cover -func=$(COVER_PROFILE) | tail -n 1

## vuln: govulncheck (directiva tool del módulo)
vuln:
	@go tool govulncheck ./...

## generate: go generate
generate:
	@go generate ./...

## generate-check: falla si go generate cambia algún archivo
generate-check:
	@before="$$($(TREE_FINGERPRINT))"; \
	go generate ./...; \
	after="$$($(TREE_FINGERPRINT))"; \
	if [ "$$before" != "$$after" ]; then git status --short; echo "ERROR: go generate dejó diferencias; commiteá el código generado"; exit 1; fi

## tidy: go mod tidy
tidy:
	@go mod tidy

## tidy-check: falla si go mod tidy cambiaría go.mod o go.sum (no reescribe)
tidy-check:
	@go mod tidy -diff || { echo "ERROR: go.mod/go.sum desordenados; corré 'make tidy'"; exit 1; }

## build: compila todos los paquetes
build:
	@go build ./...

## deploy: instala o actualiza la factory en un repo cliente (make -C factory deploy TO=<ruta absoluta>); reemplaza su factory/ entera y no commitea
deploy:
	@bash scripts/deploy.sh "$(TO)"
