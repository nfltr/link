module github.com/nfltr/link/soak

// go 1.26.0: github.com/nfltr/quic-go and golang.org/x/net, x/crypto, x/sys require go 1.26.0; scripts/check-go-floor.sh
go 1.26.0

require (
	github.com/nfltr/link v0.14.9
	github.com/nfltr/link/peerlink/quiclink v0.4.0
	github.com/nfltr/quic-go v0.63.1-nfltr.13.0.20261226210513-5000b98ebcab
)

require (
	golang.org/x/crypto v0.60.0 // indirect
	golang.org/x/net v0.64.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
)

replace github.com/nfltr/link => ../

replace github.com/nfltr/link/peerlink/quiclink => ../peerlink/quiclink

replace github.com/nfltr/link/pathswitch => ../pathswitch
