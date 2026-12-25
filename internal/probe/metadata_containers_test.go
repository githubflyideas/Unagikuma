package probe

import "testing"

// A check aimed at a container credential endpoint is refused like the
// instance metadata service, unless its record lifts the guard.
func TestContainerCredentialEndpointsAreGuarded(t *testing.T) {
	for _, target := range []string{"http://169.254.170.2/v2/credentials/x", "http://169.254.170.23/v1/credentials", "http://[fd00:ec2::23]/"} {
		want(t, run(t, Spec{Type: "HTTP", Target: target}), VoteAbstain, ReasonConfig)
	}
}
