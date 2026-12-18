#!/usr/bin/env bash
# Prueba la separación entre la factory y este repo (factory/docs/adr/0002):
#
# 1. El comando del cliente: `make factory` sin ISSUE, con ISSUE vacío, no
#    numérico o en cero falla con el mensaje de uso. Corre sin las variables de
#    make del entorno y con un límite de tiempo, para que una regresión que
#    lance un Driver real se corte en segundos y no siga corriendo.
# 2. La factory sola: copia los archivos de factory/ que git no ignora a un directorio
#    temporal fuera del repo, hace `git init` y corre ahí `make check`. Falla si
#    algo de la factory, un test por ejemplo, lee un archivo de la raíz.
#
# Borra el directorio temporal al salir, también si falla o se interrumpe.
#
# Uso: scripts/check-factory-standalone.sh [<bin dir>]   (lo invoca `make test-factory-standalone`)
# Con <bin dir>, la factory usa las herramientas ya instaladas ahí en vez de
# instalarlas de nuevo en el directorio temporal.
set -uo pipefail

bin_dir=${1:-}
root=$(cd "$(dirname "$0")/.." && pwd)
usage='uso: make factory ISSUE=<número de issue>'
deadline=30

tmp_base=${TMPDIR:-/tmp}
tmp=$(mktemp -d "${tmp_base%/}/factory-standalone.XXXXXX") || exit 2
watchdog=
cleanup() {
  if [[ -n $watchdog ]]; then kill -KILL -- "-$watchdog" 2>/dev/null; fi
  rm -rf "$tmp"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

# Sin las variables que make pasa a sus recetas: bajo `make ... ISSUE=<n>`,
# MAKEFLAGS le daría ese ISSUE al make del caso sin ISSUE, que lanzaría un
# Driver real. La marca de un Run (FACTORY_RUN) queda: si un ISSUE pasara por
# otro lado, frena a ese Driver.
clean_env=(env -u MAKEFLAGS -u MFLAGS -u MAKELEVEL -u MAKEOVERRIDES -u ISSUE)

failures=0

# with_deadline <salida> <comando...>: corre el comando en su propio grupo de
# procesos y lo mata entero, con el go run y el Driver que haya debajo, si pasa
# $deadline segundos. Devuelve 124 si lo cortó el límite.
with_deadline() {
  local out=$1 pid rc
  shift
  set -m
  "$@" >"$out" 2>&1 &
  pid=$!
  (sleep "$deadline" && kill -KILL -- "-$pid") >/dev/null 2>&1 &
  watchdog=$!
  set +m
  wait "$pid"
  rc=$?
  if ! kill -KILL -- "-$watchdog" 2>/dev/null; then rc=124; fi
  wait "$watchdog" 2>/dev/null
  watchdog=
  return "$rc"
}

# probe_make_factory <nombre> [<argumento de ISSUE>]
probe_make_factory() {
  local name=$1 out=$tmp/make-factory.out rc
  shift
  with_deadline "$out" "${clean_env[@]}" make --no-print-directory -C "$root" factory "$@"
  rc=$?
  if ((rc == 124)); then
    echo "FALLA make factory $name: no terminó en ${deadline}s; seguramente lanzó un Driver"
    failures=$((failures + 1))
  elif ((rc == 0)); then
    echo "FALLA make factory $name: terminó bien y tenía que fallar"
    failures=$((failures + 1))
  elif ! grep -qF "$usage" "$out"; then
    echo "FALLA make factory $name: falló sin el mensaje de uso"
    sed 's/^/      /' "$out" | head -5
    failures=$((failures + 1))
  else
    echo "ok    make factory $name"
  fi
}

probe_make_factory "sin ISSUE"
probe_make_factory "con ISSUE vacío" "ISSUE="
probe_make_factory "con ISSUE no numérico" "ISSUE=abc"
probe_make_factory "con ISSUE en cero" "ISSUE=0"

# Los archivos versionados que siguen en el árbol, más los nuevos que git no
# ignora, para probar también un cambio sin commitear. Lo ignorado (bin/,
# coverage.out) no viaja. El cat lee el relleno que el tar que extrae puede dejar
# en el pipe, como en factory/scripts/deploy.sh.
standalone=$tmp/factory
mkdir "$standalone" || exit 2
if ! (cd "$root/factory" && git ls-files -z --cached --others --exclude-standard |
  while IFS= read -r -d '' f; do [[ -e $f ]] && printf '%s\0' "$f"; done |
  tar --null -T - -cf - | { tar -xf - -C "$standalone" && cat >/dev/null; }); then
  echo "FALLA no se pudo copiar factory/ a $standalone"
  exit 1
fi
git -C "$standalone" init -q || exit 2

echo ">> make check de la factory sola en $standalone"
make_args=(--no-print-directory -C "$standalone" check)
if [[ -n $bin_dir ]]; then make_args+=(BIN_DIR="$bin_dir"); fi
if "${clean_env[@]}" make "${make_args[@]}"; then
  echo "ok    make check de la factory sola"
else
  echo "FALLA make check de la factory sola: algo de factory/ depende de la raíz del repo"
  failures=$((failures + 1))
fi

if ((failures > 0)); then
  echo "ERROR: $failures comprobaciones de la separación fallaron"
  exit 1
fi
echo ">> make test-factory-standalone: OK"
