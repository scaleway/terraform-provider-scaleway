// Package env contains a list of environment variables used to modify the behaviour of the provider
package env

const (
	// RetryDelay is a duration string (parsed with time.ParseDuration) will change how long the SDK will wait between to attempts
	RetryDelay = "TF_RETRY_DELAY"
	// UpdateCassettes if set to "true" will trigger the cassettes to be recorded
	UpdateCassettes = "TF_UPDATE_CASSETTES"
	// TestDomain is the DNS domain used during our tests
	TestDomain = "TF_TEST_DOMAIN"
	// TestDomainZone is the DNS zone used during our tests
	TestDomainZone = "TF_TEST_DOMAIN_ZONE"
	// AppendUserAgent is appended to the user agent of the underlying SDK go
	AppendUserAgent = "TF_APPEND_USER_AGENT"
	// AccDomainRegistration if set to "true" will trigger acceptance test for domain registration
	AccDomainRegistration = "TF_ACC_DOMAIN_REGISTRATION"
	// AccWebhosting if set to "true" will trigger the live webhosting acceptance test
	// while recording cassettes (it creates a real, commitment-locked hosting)
	AccWebhosting = "TF_ACC_WEBHOSTING"
	// AccRunningOpenTofu is set to "true" in the CI to document that we are using OpenTofu. It can be helpful to skip
	// tests that are not yet compatible with OpenTofu
	AccRunningOpenTofu = "TF_ACC_OPENTOFU"
	// TestDatadogAPIKey is the name of the env var that holds the Datadog key for live
	// cockpit exporter acceptance tests (not a credential value itself).
	TestDatadogAPIKey = "TF_TEST_DATADOG_API_KEY" //nolint: gosec // G101: env var name, not a secret
)
