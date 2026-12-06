module github.com/nachtschatt3n/techo5-mealie

go 1.27.0

// The Go release the published binaries are built with (build.sh, CI): a rebuild with it gives the same
// bytes.
toolchain go1.27.4

require (
	github.com/HuskerMinion/techo5/echod v0.0.0-20261205225249-be4e47393833
	golang.org/x/image v0.46.0
)

require golang.org/x/sys v0.48.0 // indirect

tool github.com/HuskerMinion/techo5/echod/cmd/mkcatalog
