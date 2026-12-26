#!/usr/bin/env bash
# Update Go to the newest patch release of the line the Dockerfile builds with
# (golang:1.27-alpine -> 1.27.x), in the two places that must match:
#   go.mod      the version CI tests and scans with
#   Dockerfile  the digest of the image that builds the app
# Run it from the repo root. When something changed it prints the new version
# and writes version=... to $GITHUB_OUTPUT for the workflow.
set -euo pipefail

line=$(sed -nE 's/^FROM .*golang:([0-9]+\.[0-9]+)-alpine@sha256:.*/\1/p' Dockerfile)
current=$(sed -nE 's/^go ([0-9]+\.[0-9]+\.[0-9]+)$/\1/p' go.mod)
if [[ ! $line =~ ^[0-9]+\.[0-9]+$ || -z $current ]]; then
  echo "::error::could not read the Go version from Dockerfile or go.mod"
  exit 1
fi

# go.dev lists only the newest patch of each release line that still gets fixes.
feed=$(curl -fsSL --retry 3 --max-time 30 'https://go.dev/dl/?mode=json')
newest=$(grep -oE "\"go${line//./\\.}\.[0-9]+\"" <<<"$feed" | head -n1 | tr -d '"go' || true)
if [[ -z $newest ]]; then
  echo "::error::Go $line no longer gets security fixes, move the Dockerfile to a newer line"
  exit 1
fi
if [[ $newest == "$current" ]]; then
  echo "Go $current is up to date"
  exit 0
fi

# The digest of the multi-arch image for exactly this version.
token=$(curl -fsSL --retry 3 --max-time 30 \
  'https://auth.docker.io/token?service=registry.docker.io&scope=repository:library/golang:pull' |
  sed -E 's/.*"token": *"([^"]+)".*/\1/')
digest=$(curl -fsSIL --retry 3 --max-time 30 \
  -H "Authorization: Bearer $token" \
  -H 'Accept: application/vnd.oci.image.index.v1+json' \
  "https://registry-1.docker.io/v2/library/golang/manifests/$newest-alpine" |
  tr -d '\r' | sed -nE 's/^docker-content-digest: (sha256:[0-9a-f]{64})$/\1/Ip' || true)
if [[ -z $digest ]]; then
  echo "::error::Go $newest is out, but there is no golang:$newest-alpine image yet; run this workflow again later"
  exit 1
fi

sed -i -E "s/^go [0-9.]+$/go $newest/" go.mod
sed -i -E "s/(golang:${line//./\\.}-alpine@)sha256:[0-9a-f]{64}/\1$digest/" Dockerfile
echo "Go $current -> $newest ($digest)"
echo "version=$newest" >>"${GITHUB_OUTPUT:-/dev/null}"
