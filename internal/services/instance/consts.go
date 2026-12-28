package instance

import "time"

const (
	gb uint64 = 1000 * 1000 * 1000

	// InstanceServerStateStopped transient state of the instance event stop
	InstanceServerStateStopped = "stopped"
	// InstanceServerStateStarted transient state of the instance event start
	InstanceServerStateStarted = "started"
	// InstanceServerStateStandby transient state of the instance event waiting third action or rescue mode
	InstanceServerStateStandby = "standby"

	DefaultInstanceServerWaitTimeout                  = 20 * time.Minute
	defaultInstancePrivateNetworkInterfaceWaitTimeout = 10 * time.Minute
	defaultInstanceVolumeDeleteTimeout                = 10 * time.Minute
	defaultInstanceSecurityGroupTimeout               = 1 * time.Minute
	defaultInstanceSecurityGroupRuleTimeout           = 1 * time.Minute
	defaultInstancePlacementGroupTimeout              = 1 * time.Minute
	defaultInstanceIPTimeout                          = 1 * time.Minute
	defaultInstanceIPReverseDNSTimeout                = 10 * time.Minute

	defaultInstanceSnapshotWaitTimeout = 1 * time.Hour

	defaultInstanceImageTimeout = 1 * time.Hour
)
