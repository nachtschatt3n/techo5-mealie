module github.com/nachtschatt3n/techo5-mealie

go 1.27.0

// The Go release the published binaries are built with (build.sh, CI): a rebuild with it gives the same
// bytes.
toolchain go1.27.4

require (
	github.com/HuskerMinion/techo5/echod v0.0.0-20261202180505-51f5840abbc8
	golang.org/x/image v0.46.0
)

require golang.org/x/sys v0.48.0 // indirect

// The add-on API (pkg/addonapi) with the #720 additions not yet in a TECHO5 release: the name bar's
// chips (#861), the dots block (#863), the small stepper (#864) and the line card. They are taken from
// a commit on the author's TECHO5 fork that has them, on v1.6.63, fetched through the module proxy.
// Only the Go types come from there: what the add-on sends a device is chosen by the device's release
// (scene.FeaturesFor), so a release gets nothing it would refuse. Once a TECHO5 release has all of
// them, this replace goes and the require names that release.
replace github.com/HuskerMinion/techo5/echod => github.com/nachtschatt3n/techo5/echod v0.0.0-20261204093134-17637076a841

tool github.com/HuskerMinion/techo5/echod/cmd/mkcatalog
