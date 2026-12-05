#!/bin/sh
# Builds the Mealie add-on for the devices: static, no cgo.
#   bin/techo5-mealie-arm    32-bit ARM (GOARM=7): every Echo Show build, the Show 5 included
#   bin/techo5-mealie-arm64  64-bit ARM: the boards with a 64-bit kernel
#   bin/addon.json           the manifest TECHO5's add-on manager installs it by, as it is
#   bin/SHA256SUMS           the three files' SHA-256
# VERSION=v1.2.3 ./build.sh stamps a version (CI passes the tag); otherwise it is the git description.
set -eu
cd "$(dirname "$0")"
GO=${GO:-go}
version=${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}
manifest_version=$(sed -n 's/.*"version":[[:space:]]*"\([^"]*\)".*/\1/p' addon.json | head -n 1)
if [ -n "${VERSION:-}" ] && [ "${VERSION#v}" != "$manifest_version" ]; then
	echo "build.sh: addon.json says version $manifest_version, not ${VERSION#v}: update it in the release's commit" >&2
	exit 1
fi
# A release builds only from what anyone can fetch: a replace pointing into this computer's folders
# would build code that is not in the repository.
if $GO mod edit -json | grep -q '"Path": "[./]'; then
	echo "build.sh: go.mod replaces a module with a local folder; a release builds only from published modules" >&2
	exit 1
fi
# The Go release go.mod's toolchain line names, exactly: the binaries' bytes depend on it, so a rebuild
# with it gives the release's files (sha256sum -c SHA256SUMS). Go fetches it when another is installed;
# GOTOOLCHAIN=local (or another) in the environment overrides it, for a build that need not match.
toolchain=$(sed -n 's/^toolchain[[:space:]]*\(go[0-9.]*\)$/\1/p' go.mod)
[ -n "$toolchain" ] || { echo "build.sh: go.mod names no toolchain" >&2; exit 1; }
export GOTOOLCHAIN=${GOTOOLCHAIN:-$toolchain}
goversion=$($GO env GOVERSION)
if [ -n "${VERSION:-}" ] && [ "$goversion" != "$toolchain" ]; then
	echo "build.sh: a release builds with $toolchain (go.mod), not $goversion" >&2
	exit 1
fi
ldflags="-s -w -X main.version=$version"
mkdir -p bin
export CGO_ENABLED=0 GOOS=linux
GOARCH=arm GOARM=7 $GO build -trimpath -ldflags "$ldflags" -o bin/techo5-mealie-arm ./cmd/techo5-mealie
GOARCH=arm64 $GO build -trimpath -ldflags "$ldflags" -o bin/techo5-mealie-arm64 ./cmd/techo5-mealie
cp addon.json bin/addon.json
# Static: no cgo in the build, and no interpreter (dynamic loader) asked for in the binary.
for b in bin/techo5-mealie-arm bin/techo5-mealie-arm64; do
	$GO version -m "$b" | grep -q 'CGO_ENABLED=0' || { echo "build.sh: $b was built with cgo" >&2; exit 1; }
	if grep -q 'ld-linux' "$b"; then echo "build.sh: $b asks for a dynamic loader" >&2; exit 1; fi
done
(cd bin && if command -v sha256sum >/dev/null; then sha256sum techo5-mealie-arm techo5-mealie-arm64 addon.json; else shasum -a 256 techo5-mealie-arm techo5-mealie-arm64 addon.json; fi > SHA256SUMS)
echo "built $version with $goversion:"
ls -l bin/techo5-mealie-arm bin/techo5-mealie-arm64 bin/addon.json
cat bin/SHA256SUMS
