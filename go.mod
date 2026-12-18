module github.com/local/samsung-csc-manager

go 1.27

require (
	go.bug.st/serial v1.8.0
	golang.org/x/sys v0.49.0
)

// The two dependencies are bundled under third_party/ as verbatim, hash-pinned
// copies of their upstream releases (see docs/SECURITY.md), so the project
// builds fully offline with no module proxy. The vendored trees hash-match the
// official go.sum values for these versions.
replace go.bug.st/serial => ./third_party/serial

replace golang.org/x/sys => ./third_party/x-sys
