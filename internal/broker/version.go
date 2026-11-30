package broker

import "fmt"

// BuildVersion is the release version of this build. The verify daemon sets it
// at link time (-X .../internal/broker.BuildVersion=...); the CLI copies its own
// version into it. "dev" means an unstamped local build.
var BuildVersion = "dev"

// On-disk schema markers for admin-owned entries (REQ-MONO-075e). An entry with
// no marker is v0 and keeps loading unchanged.
const (
	RegistrySchemaV1 = "rtmx.registry/v1"
	CatalogSchemaV1  = "rtmx.catalog/v1"
)

// checkEntrySchema accepts the empty (v0) marker and the one known marker, and
// refuses anything else with the daemon version and the remedy.
func checkEntrySchema(kind, path, have, known string) error {
	if have == "" || have == known {
		return nil
	}
	return fmt.Errorf("broker: %s entry %s uses schema %q, which this broker (version %s) does not understand; upgrade rtmx and the broker (`%s`) or rewrite the entry",
		kind, path, have, BuildVersion, BrokerInstallHint)
}
