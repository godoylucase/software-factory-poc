#!/usr/bin/env bash
# Crea en el repo cliente los archivos que le faltan, a partir de los templates
# de la factory. Nunca modifica un archivo existente: si a uno le falta una
# línea que la factory necesita, la muestra para que el cliente la pegue. No
# habla con GitHub ni con git, así que correrlo dos veces da el mismo
# resultado.
#
# Solo usa builtins de bash, mkdir y cp.
#
# Uso: scripts/init.sh <directorio de la factory> <raíz del repo cliente>
# (lo invoca `make -f factory/factory.mk factory-init`)
set -euo pipefail

factory=$1
client=$2
templates=$factory/templates

# Cada archivo del cliente y el template del que sale, relativo a templates/.
files=(
  "Makefile:Makefile"
  "factory.json:factory.json"
  "AGENTS.md:AGENTS.md"
  "CODING_STANDARDS.md:CODING_STANDARDS.md"
  "GLOSSARY.md:GLOSSARY.md"
  "AUTONOMY.md:AUTONOMY.md"
  "CLAUDE.md:CLAUDE.md"
  ".gitignore:gitignore"
  ".github/ISSUE_TEMPLATE/factory.yml:issue-form.yml"
)

# has_line <archivo> <regex>: el archivo tiene una línea que cumple la regex.
has_line() {
  local line
  while IFS= read -r line || [[ -n $line ]]; do
    if [[ $line =~ $2 ]]; then return 0; fi
  done <"$1"
  return 1
}

# Las líneas que la factory necesita en un archivo existente: el archivo, la
# regex que reconoce la línea y la línea para pegar.
include_line='include factory/factory.mk'
ignore_line='.factory/'
rule_link='factory/docs/to-tickets.md'
# La línea del enlace a la regla de /to-tickets sale del template de AGENTS.md,
# para que su redacción viva en un solo lugar.
rule_line=
while IFS= read -r line || [[ -n $line ]]; do
  if [[ $line == *"$rule_link"* ]]; then
    rule_line=$line
    break
  fi
done <"$templates/AGENTS.md"
if [[ -z $rule_line ]]; then
  echo "factory-init: factory/templates/AGENTS.md no enlaza $rule_link; la factory está incompleta." >&2
  exit 1
fi
import_line='@AGENTS.md'

missing=()
# need <archivo> <regex> <línea>: anota la línea si el archivo existente no la tiene.
need() {
  if ! has_line "$client/$1" "$2"; then
    missing+=("$1" "$3")
  fi
}

created=0
existing=()
for entry in "${files[@]}"; do
  name=${entry%%:*}
  tmpl=${entry#*:}
  if [[ -e $client/$name ]]; then
    existing+=("$name")
    continue
  fi
  if [[ $name == */* ]]; then mkdir -p "$client/${name%/*}"; fi
  cp "$templates/$tmpl" "$client/$name"
  echo "factory-init: $name creado desde factory/templates/$tmpl."
  created=$((created + 1))
done

# ${a[@]+...}: con set -u, el bash 3 de macOS falla al expandir un array vacío.
for name in ${existing[@]+"${existing[@]}"}; do
  case $name in
  Makefile) need "$name" '^[[:space:]]*-?include[[:space:]]+factory/factory\.mk[[:space:]]*$' "$include_line" ;;
  .gitignore) need "$name" '^/?\.factory/?[[:space:]]*$' "$ignore_line" ;;
  AGENTS.md) need "$name" 'factory/docs/to-tickets\.md' "$rule_line" ;;
  CLAUDE.md) need "$name" '^[[:space:]]*@AGENTS\.md[[:space:]]*$' "$import_line" ;;
  esac
done

if ((created == 0)); then
  echo "factory-init: no faltaba ningún archivo; no se creó nada."
fi
for ((i = 0; i < ${#missing[@]}; i += 2)); do
  echo
  echo "factory-init: ${missing[i]} ya existe y no se modificó. Le falta esta línea; pegala vos:"
  echo
  echo "${missing[i + 1]}"
done
echo
echo "factory-init: completá cada TODO(factory): de los archivos del cliente y pegá las líneas que faltan (ver «Crear los archivos del cliente» en factory/docs/referencia/instalar.md)."
