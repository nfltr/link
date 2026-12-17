module github.com/nfltr/link

// go 1.25.0: sync.WaitGroup.Go (pool.go) and testing/synctest (tests); scripts/check-go-floor.sh
go 1.25.0

// pathswitch is a package of this module since pathswitch/v0.1.15, that
// module's last version, which holds no packages: requiring it lifts any
// older pathswitch in a build to it, so the import is never ambiguous.
// go mod tidy drops this line (nothing imports from that module);
// TestPathswitchModuleRetired fails then.
require github.com/nfltr/link/pathswitch v0.1.15-0.20261217105120-10951cd21973
