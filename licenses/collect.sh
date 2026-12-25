#!/bin/sh
# Prints the licenses of everything that ends up in the binary. Run it in the root of the
# repository after "npm ci" in src/web/. The Dockerfile does this, so the list is always current.
set -eu

section() {
  title=$1
  shift
  printf '\n%s\n%s\n%s\n' "$line" "$title" "$line"
  for file in "$@"; do
    [ -s "$file" ] || { echo "No license found for $title" >&2; exit 1; }
    printf '\n'
    cat "$file"
  done
}
line=================================================================

echo "ImmichUpload is licensed under the AGPL-3.0 and contains the following software, fonts and icons."
section "Vue" src/web/node_modules/vue/LICENSE
section "Google Sans" src/web/public/fonts/OFL.txt
section "Material Design Icons by Pictogrammers" licenses/Apache-2.0.txt
section "Go" "$(go env GOROOT)/LICENSE"

modules=$(go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}|{{.Dir}}{{end}}{{end}}' . | sort -u)
[ -n "$modules" ] || { echo "No Go modules found" >&2; exit 1; }
while IFS='|' read -r module dir; do
  section "$module" "$dir"/LICENSE*
done <<EOF
$modules
EOF
