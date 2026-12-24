#!/bin/bash
# release-guard.sh refuses a tag that must not be published.
#
# Required:
#   TAG            the tag name (v1.2.3). Defaults to the TAG or GITHUB_REF_NAME env.
#   RELEASE_SHA    the tagged commit. Defaults to GITHUB_SHA.
#   MAIN_SHA       the tip of main. Defaults to origin/main after a fetch,
#                  or MAIN_SHA if already set.
#
# Optional:
#   CHANGELOG, OPENAPI paths (defaults as in the repo).
#   EXISTING_RELEASES  space- or newline-separated tags already published.
#                      When unset, `gh release list` is used if available,
#                      otherwise every git tag except TAG.
set -euo pipefail

TAG=${TAG:-${GITHUB_REF_NAME:-}}
RELEASE_SHA=${RELEASE_SHA:-${GITHUB_SHA:-}}
CHANGELOG=${CHANGELOG:-CHANGELOG.md}
OPENAPI=${OPENAPI:-internal/server/openapi.json}

if [ -z "$TAG" ]; then
  echo "release-guard: TAG is not set" >&2
  exit 2
fi
if ! echo "$TAG" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$'; then
  echo "tag must look like v1.2.3, got $TAG" >&2
  exit 1
fi

if [ -z "${MAIN_SHA:-}" ]; then
  MAIN_SHA=$(git rev-parse origin/main)
fi
if [ -z "${RELEASE_SHA:-}" ]; then
  echo "release-guard: RELEASE_SHA is not set" >&2
  exit 2
fi
# MAIN_CHECK=tip (default): the tag is exactly the tip of main; checked
# before CI starts. MAIN_CHECK=ancestor: the tag is on main; checked again
# at publish time, after CI, when main may have moved on.
if [ "${MAIN_CHECK:-tip}" = ancestor ]; then
  if ! git merge-base --is-ancestor "$RELEASE_SHA" "$MAIN_SHA"; then
    echo "tag $TAG ($RELEASE_SHA) is not on main" >&2
    exit 1
  fi
elif [ "$RELEASE_SHA" != "$MAIN_SHA" ]; then
  echo "tag $TAG ($RELEASE_SHA) is not the tip of main ($MAIN_SHA)" >&2
  exit 1
fi

if [ ! -f "$CHANGELOG" ] || ! grep -q "^## $TAG " "$CHANGELOG"; then
  echo "CHANGELOG.md has no '## $TAG' section" >&2
  exit 1
fi

if [ ! -f "$OPENAPI" ]; then
  echo "openapi document not found: $OPENAPI" >&2
  exit 1
fi
want=${TAG#v}
got=""
for py in python3 python; do
  if command -v "$py" >/dev/null 2>&1; then
    got=$("$py" -c 'import json,sys; print(json.load(open(sys.argv[1]))["info"]["version"])' "$OPENAPI") || true
    [ -n "$got" ] && break
  fi
done
if [ -z "$got" ]; then
  got=$(awk '
    $0 ~ /"info"/ { i=1 }
    i && $0 ~ /"version"/ {
      sub(/.*"version"[[:space:]]*:[[:space:]]*"/, "")
      sub(/".*/, "")
      print
      exit
    }' "$OPENAPI")
fi
if [ "$got" != "$want" ]; then
  echo "openapi version $got does not match tag $TAG" >&2
  exit 1
fi

if [ -z "${EXISTING_RELEASES+x}" ]; then
  if command -v gh >/dev/null 2>&1 && [ -n "${GH_TOKEN:-${GITHUB_TOKEN:-}}" ]; then
    # A failed lookup stops the release: an empty list would let any version through.
    if ! EXISTING_RELEASES=$(gh release list --limit 100 --json tagName -q '.[].tagName'); then
      echo "release-guard: cannot list the published releases" >&2
      exit 1
    fi
    # A release made by hand on github.com for this very tag has no files
    # yet and the workflow fills it in. One that already holds files is a
    # finished release and stays in the list. A lookup that fails or
    # answers with anything but a number stops the release.
    if printf '%s\n' "$EXISTING_RELEASES" | grep -qx "$TAG"; then
      if ! files=$(gh release view "$TAG" --json assets -q '.assets | length') ||
        ! printf '%s' "$files" | grep -Eq '^[0-9]+$'; then
        echo "release-guard: cannot read the release $TAG" >&2
        exit 1
      fi
      if [ "$files" -eq 0 ]; then
        EXISTING_RELEASES=$(printf '%s\n' "$EXISTING_RELEASES" | grep -vx "$TAG" || true)
      fi
    fi
  else
    # The tag being pushed is already in the git tag list; it is not a
    # published release yet, so it is left out of the comparison.
    EXISTING_RELEASES=$(git tag -l 'v[0-9]*' | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | grep -vx "$TAG" || true)
  fi
fi

highest=""
while IFS= read -r rel; do
  [ -z "$rel" ] && continue
  if [ -z "$highest" ]; then
    highest=$rel
    continue
  fi
  # sort -V: the last of the two is the greater.
  higher=$(printf '%s\n%s\n' "$highest" "$rel" | sort -V | tail -1)
  highest=$higher
done <<EOF_REL
$(printf '%s\n' $EXISTING_RELEASES)
EOF_REL

if [ -n "$highest" ]; then
  higher=$(printf '%s\n%s\n' "$highest" "$TAG" | sort -V | tail -1)
  if [ "$higher" != "$TAG" ] || [ "$TAG" = "$highest" ]; then
    echo "tag $TAG is not greater than the highest existing release $highest" >&2
    exit 1
  fi
fi

echo "release-guard: $TAG at $RELEASE_SHA is ok (main tip, newer than ${highest:-none})"
