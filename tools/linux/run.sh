#!/bin/sh
# Inside the container of test.sh: each package's tests in its own folder,
# then the window's check.
set -u
mkdir -p "$HOME"
failed=""
while read -r name dir; do
  echo "== $dir"
  (cd "/src/$dir" && "/src/.cache/linux/tests/$name") || failed="$failed $dir"
done </src/.cache/linux/tests/list
echo "== the window's check"
# With --shots, as mise run test:window gives it: a step that asks for a
# picture goes the way it does there.
/src/.cache/linux/brr-gui --check --shots /tmp/check || failed="$failed the-window"
if [ -n "$failed" ]; then
  echo "FAILED:$failed"
  exit 1
fi
echo "Everything passes on $(. /etc/os-release && echo "$PRETTY_NAME")."
