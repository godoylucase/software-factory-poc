#!/usr/bin/env bash
# Instala o actualiza la factory en un repo cliente: reemplaza <destino>/factory
# entera por los archivos de esta factory que git no ignora, incluidos los
# cambios sin commitear (y avisa si los hay), y borra los que la versión nueva
# ya no tiene. TO tiene que ser la ruta absoluta de la raíz del repo cliente:
# make -C cambia de directorio antes de leerla. No toca
# nada fuera de factory/ ni commitea: la actualización se revisa en un PR del
# cliente.
#
# Se niega, sin cambiar el destino, si falta el destino, si no es la raíz de un
# repo de git, si es el propio repo de origen o si su factory/ tiene cambios
# sin commitear.
#
# Uso: scripts/deploy.sh <ruta absoluta del repo cliente>   (lo invoca `make deploy TO=<ruta>`)
set -euo pipefail

usage='uso: make -C factory deploy TO=<ruta absoluta del repo cliente>'

fail() {
  echo "deploy: $1" >&2
  exit 2
}

to=${1:-}
if [[ -z $to ]]; then
  fail "falta TO, el repo cliente en el que instalar la factory. $usage"
fi
if [[ $to != /* ]]; then
  fail "TO tiene que ser una ruta absoluta y es «${to}»: make -C cambia de directorio, así que una ruta relativa sería ambigua. $usage"
fi
if [[ ! -d $to ]]; then
  fail "TO «${to}» no es un directorio. $usage"
fi

src=$(cd "$(dirname "$0")/.." && pwd -P)
dest=$(cd "$to" && pwd -P)

if ! dest_top=$(git -C "$dest" rev-parse --show-toplevel 2>/dev/null); then
  fail "TO «${to}» no es un repo de git. Inicializalo con 'git init' o apuntá TO a la raíz del repo cliente."
fi
dest_top=$(cd "$dest_top" && pwd -P)
if [[ $dest_top != "$dest" ]]; then
  fail "TO «${to}» está dentro de un repo de git, pero no es su raíz. Apuntá TO a $dest_top."
fi

common_dir() {
  local dir
  dir=$(git -C "$1" rev-parse --path-format=absolute --git-common-dir 2>/dev/null) || return 1
  (cd "$dir" && pwd -P)
}
if src_common=$(common_dir "$src") && [[ $src_common == "$(common_dir "$dest")" ]]; then
  fail "TO «${to}» es el propio repo de origen de la factory. Apuntá TO a otro repo."
fi

if [[ -n $(git -C "$dest" status --porcelain --untracked-files=all -- factory) ]]; then
  git -C "$dest" status --short --untracked-files=all -- factory >&2
  fail "factory/ tiene cambios sin commitear en $dest. Commitealos o descartalos antes de actualizar: el cliente no edita factory/."
fi

# La copia incluye los cambios sin commitear del origen, así quien cambia la
# factory la prueba en un cliente antes de commitear; deploy lo avisa, porque
# entonces VERSION no describe la copia.
source_changes=$(git -C "$src" status --porcelain --untracked-files=all -- .)

version=$(tr -d '[:space:]' <"$src/VERSION")
previous=
if [[ -f $dest/factory/VERSION ]]; then
  previous=$(tr -d '[:space:]' <"$dest/factory/VERSION")
fi

# Arma la copia al lado del destino y recién después reemplaza factory/, para
# no dejar una factory a medias si la copia falla. El cat lee lo que quede del
# pipe: el tar que extrae puede terminar antes de leer el relleno del final, y
# entonces el que crea el archivo fallaría al escribirlo.
staging=$(mktemp -d "$dest/.factory-deploy.XXXXXX")
trap 'rm -rf "$staging"' EXIT
(cd "$src" && git ls-files -z --cached --others --exclude-standard |
  while IFS= read -r -d '' f; do [[ -e $f ]] && printf '%s\0' "$f"; done |
  tar --null -T - -cf -) | { tar -xf - -C "$staging" && cat >/dev/null; }

rm -rf "$dest/factory"
mv "$staging" "$dest/factory"
chmod 755 "$dest/factory"
trap - EXIT

if [[ -z $previous ]]; then
  echo "deploy: factory $version instalada en $dest/factory."
else
  echo "deploy: factory actualizada de $previous a $version en $dest/factory."
fi
if [[ -n $source_changes ]]; then
  echo "deploy: aviso: la factory de origen tiene cambios sin commitear y se copiaron igual, así que la copia no corresponde a ningún commit aunque VERSION diga $version. Para instalar una versión, deployá desde un checkout limpio."
fi
echo "deploy: no se commiteó nada; revisá el cambio con 'git -C $dest status' y commitealo en un PR del cliente."
