# Contrato de verificación del repo: humanos, agentes, CI y la software factory
# corren estos mismos targets. El código está todo en factory/, que tiene su
# propio Makefile; acá cada target delega en él, así la raíz no duplica recetas.
# Este repo es también el primer cliente de la factory: `make factory ISSUE=<n>`
# corre el Driver sobre los issues de la propia factory (AGENTS.md).

SHELL := /bin/bash
.SHELLFLAGS := -eu -o pipefail -c

# Targets de la software factory: make factory, factory-init, factory-doctor,
# factory-dashboard y factory-stats.
include factory/factory.mk

# Las herramientas se instalan una vez, en bin/ de la raíz, y factory/ las usa.
BIN_DIR := $(CURDIR)/bin

FACTORY_TARGETS := check fmt fmt-check lint test test-race test-integration \
	cover vuln generate generate-check tidy tidy-check build tools deploy

.DEFAULT_GOAL := check

.PHONY: $(FACTORY_TARGETS) test-factory-standalone factory-gate help

# Los targets de factory/Makefile se corren igual desde acá; su descripción
# está allá y la muestra `make help`.
$(FACTORY_TARGETS):
	@$(MAKE) --no-print-directory -C factory $@ BIN_DIR="$(BIN_DIR)"

## test-factory-standalone: verifica que factory/ copiada fuera del repo pasa su make check y que make factory rechaza un ISSUE ausente o inválido (fuera de check por lento; lo corre CI)
test-factory-standalone:
	@$(MAKE) --no-print-directory -C factory tools BIN_DIR="$(BIN_DIR)"
	@bash scripts/check-factory-standalone.sh "$(BIN_DIR)"

## factory-gate: Gate de cada ticket de la software factory (check y test-integration)
factory-gate: check test-integration

## help: lista los targets de este Makefile y de factory/Makefile
help:
	@grep -hE '^## ' $(MAKEFILE_LIST) factory/Makefile | sed 's/^## /  /'
