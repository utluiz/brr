#!/bin/sh
# Runs the tests and the window's check on Ubuntu, in Docker: mise run test:linux.
# The programs are built on this machine, for Linux, and only run in the
# container, which needs no Go. UBUNTU names another release: UBUNTU=24.04.
set -eu
cd "$(dirname "$0")/../.."
ubuntu=${UBUNTU:-26.04}
case "$(uname -m)" in arm64 | aarch64) arch=arm64 ;; *) arch=amd64 ;; esac
out=.cache/linux
rm -rf "$out" && mkdir -p "$out/tests"

export GOOS=linux GOARCH=$arch CGO_ENABLED=0
go list -tags purego -f '{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}} {{.Dir}}{{end}}' \
  ./core/... ./ai/... ./regexlib/... ./panels/... ./gui/... ./platform/... ./cmd/... ./tools/... |
  while read -r package dir; do
    name=$(echo "${package#brr/}" | tr / -)
    go test -c -tags purego -o "$out/tests/$name" "$package"
    echo "$name ${dir#"$PWD"/}" >>"$out/tests/list"
  done
go build -tags purego -o "$out/brr-gui" ./cmd/brr-gui

docker build -q --build-arg "UBUNTU=$ubuntu" -t "brr-linux-test:$ubuntu" tools/linux >/dev/null
# The web view's sandbox makes a user namespace, which Docker's defaults deny.
# --init: xvfb-run waits for a signal that the first process of a container never gets.
docker run --rm --init --user 1000:1000 -e HOME=/tmp/home \
  --security-opt seccomp=unconfined --security-opt systempaths=unconfined \
  -v "$PWD:/src:ro" "brr-linux-test:$ubuntu" \
  xvfb-run -a dbus-run-session -- sh /src/tools/linux/run.sh
