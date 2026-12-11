module github.com/nfltr/link/peerlink/quiclink

go 1.27.0

replace github.com/nfltr/link => ../../

require (
	github.com/nfltr/link v0.14.9-0.20261211013507-806234b263a7
	github.com/nfltr/link/pathswitch v0.1.11-0.20261207145346-df307ba6a231
	github.com/nfltr/quic-go v0.63.1-nfltr.11
	golang.org/x/net v0.64.0
)

require (
	golang.org/x/crypto v0.60.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
)

replace github.com/nfltr/link/pathswitch => ../../pathswitch
