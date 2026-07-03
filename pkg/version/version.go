package version

// TODO: wire these values at build time.

type Info struct {
	GitVersion string
	GitCommit  string
	BuildDate  string
}

var Default = Info{
	GitVersion: "dev",
	GitCommit:  "unknown",
	BuildDate:  "unknown",
}
