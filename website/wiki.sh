#!/bin/sh
# mise run docs:wiki: the pages in wiki/ become the wiki of the repository on
# GitHub. The wiki is a repository of its own, <repository>.wiki.git, which is
# there once its first page has been made on GitHub.
#
# What the wiki held is replaced, so a page is edited here and never on GitHub.
#
# The wiki is cloned into .cache/wiki, unless it is there already: the release
# workflow checks it out there. BRR_WIKI names another repository to send to.
set -eu

to=.cache/wiki
if [ -d "$to/.git" ]; then
  git -C "$to" pull -q --ff-only
else
  wiki=${BRR_WIKI:-}
  if [ -z "$wiki" ]; then
    origin=$(git remote get-url origin)
    wiki=${origin%.git}.wiki.git
  fi
  git clone -q "$wiki" "$to" || {
    echo "No wiki at $wiki: make its first page on GitHub, and run this again." >&2
    exit 1
  }
fi

find "$to" -mindepth 1 -maxdepth 1 ! -name .git -exec rm -rf {} +
cp -R wiki/. "$to/"
git -C "$to" add -A
if git -C "$to" diff --cached --quiet; then
  echo "The wiki has these pages already."
  exit 0
fi

# The commit is made in the name that commits to this repository.
number=$(cat VERSION)
git -C "$to" -c user.name="$(git config user.name)" -c user.email="$(git config user.email)" \
  commit -q -m "The guide of brr $number"
git -C "$to" push -q origin HEAD
echo "The wiki has the guide of brr $number."
