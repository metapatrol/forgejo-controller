package woodpecker

import (
	"testing"

	"github.com/stretchr/testify/assert"
	wp "go.woodpecker-ci.org/woodpecker/v3/woodpecker-go/woodpecker"
)

func TestDefaultSecretEvents_AreValidWoodpeckerConstants(t *testing.T) {
	validEvents := map[string]bool{
		wp.EventPush:         true,
		wp.EventPull:         true,
		wp.EventPullClosed:   true,
		wp.EventPullMetadata: true,
		wp.EventTag:          true,
		wp.EventRelease:      true,
		wp.EventDeploy:       true,
		wp.EventCron:         true,
		wp.EventManual:       true,
	}

	assert.NotEmpty(t, defaultSecretEvents, "defaultSecretEvents must not be empty")
	for _, event := range defaultSecretEvents {
		assert.True(t, validEvents[event], "invalid default event: %q", event)
	}
}

func TestDefaultSecretEvents_ContainsCoreEvents(t *testing.T) {
	events := make(map[string]bool, len(defaultSecretEvents))
	for _, e := range defaultSecretEvents {
		events[e] = true
	}
	assert.True(t, events[wp.EventPush], "must include push")
	assert.True(t, events[wp.EventTag], "must include tag")
	assert.True(t, events[wp.EventPull], "must include pull_request")
	assert.True(t, events[wp.EventDeploy], "must include deployment")
}
