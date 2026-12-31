# Targets de la factory para el Makefile de un repo cliente, que lo incluye con
# una línea al principio:
#
#     include factory/factory.mk
#
# Incluirlo no cambia el target por defecto del cliente y sus recetas no usan
# el SHELL del cliente. El cliente define además factory-gate, el Gate del
# ticket (ver docs/referencia/contrato-del-cliente.md). Antes de tener el include,
# los archivos del cliente se crean con `make -f factory/factory.mk factory-init`.

# Directorio de la factory, sea cual sea el directorio desde el que corre make.
FACTORY_DIR := $(patsubst %/,%,$(dir $(abspath $(lastword $(MAKEFILE_LIST)))))

# El target por defecto de quien incluye este archivo: se restaura al final,
# así un include al principio no lo cambia.
factory_mk_default_goal := $(.DEFAULT_GOAL)

FACTORY_USAGE := uso: make factory ISSUE=<número de issue>
# $(call FACTORY_NEEDS_GO,<target>): el aviso de que falta Go, el mismo para
# todos los targets.
FACTORY_NEEDS_GO = make $(1) necesita Go en la máquina, aunque el repo no use Go: instalalo desde https://go.dev/dl/
# $(call FACTORY_REQUIRE_GO,<target>): frena la receta de <target> si falta Go.
FACTORY_REQUIRE_GO = command -v go >/dev/null 2>&1 || { echo '$(call FACTORY_NEEDS_GO,$(1)) y volvé a correrlo.'; exit 127; }

.PHONY: factory

# Las recetas corren con /bin/sh, no con el SHELL del cliente.
factory: SHELL := /bin/sh
factory: .SHELLFLAGS := -c
# ISSUE llega a la receta por el entorno y no escrito en ella, así un valor con
# comillas no rompe la línea que lo valida.
factory: export ISSUE := $(value ISSUE)

## factory: corre el Driver de la software factory sobre un issue (make factory ISSUE=<n>; runtime con FACTORY_RUNTIME, ver factory/docs/referencia/runtime.md)
factory:
	@case "$$ISSUE" in ''|0*|*[!0-9]*) echo '$(FACTORY_USAGE)'; exit 2;; esac
	@$(call FACTORY_REQUIRE_GO,factory)
	@cd '$(FACTORY_DIR)' && go run ./cmd/factory -issue "$$ISSUE" -repo '$(CURDIR)' -config '$(CURDIR)/factory.json'

.PHONY: factory-init

factory-init: SHELL := /bin/sh
factory-init: .SHELLFLAGS := -c

## factory-init: crea los archivos del cliente que faltan a partir de factory/templates (nunca modifica uno existente; muestra las líneas que hay que pegar)
factory-init:
	@command -v go >/dev/null 2>&1 || echo 'aviso: $(call FACTORY_NEEDS_GO,factory). factory-init sigue igual.'
	@bash '$(FACTORY_DIR)/scripts/init.sh' '$(FACTORY_DIR)' '$(CURDIR)'

.PHONY: factory-doctor

factory-doctor: SHELL := /bin/sh
factory-doctor: .SHELLFLAGS := -c

## factory-doctor: comprueba el contrato del cliente (make, archivos, git, GitHub y el runtime); lista cada falla con su arreglo y falla si hay alguna
factory-doctor:
	@$(call FACTORY_REQUIRE_GO,factory-doctor)
	@cd '$(FACTORY_DIR)' && go run ./cmd/doctor -dir '$(CURDIR)' -config '$(CURDIR)/factory.json'

.PHONY: factory-dashboard

factory-dashboard: SHELL := /bin/sh
factory-dashboard: .SHELLFLAGS := -c

## factory-dashboard: abre el Dashboard, una página local (solo 127.0.0.1) con los Runs de la .factory/ de cada worktree del repo; solo lee, Ctrl+C lo cierra
factory-dashboard:
	@$(call FACTORY_REQUIRE_GO,factory-dashboard)
	@cd '$(FACTORY_DIR)' && go run ./cmd/dashboard -dir '$(CURDIR)'

.PHONY: factory-stats

factory-stats: SHELL := /bin/sh
factory-stats: .SHELLFLAGS := -c
# SINCE llega a la receta por el entorno, como ISSUE a la de factory.
factory-stats: export SINCE := $(value SINCE)

## factory-stats: muestra qué parte de los Runs terminados fueron Autonomous Runs, las Interventions de los otros y el costo en tokens por PR mergeado y las Autonomous Decisions de cada Run (opcional SINCE=<AAAA-MM-DD>, en UTC); solo lee GitHub y git, y guarda una caché que se puede borrar en .factory/stats/
factory-stats:
	@$(call FACTORY_REQUIRE_GO,factory-stats)
	@cd '$(FACTORY_DIR)' && go run ./cmd/stats -since "$$SINCE" -config '$(CURDIR)/factory.json' -dir '$(CURDIR)'

.DEFAULT_GOAL := $(factory_mk_default_goal)
