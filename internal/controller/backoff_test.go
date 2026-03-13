package controller

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestRequeueBackoff(t *testing.T) {
	tests := []struct {
		retryCount int
		want       time.Duration
	}{
		{retryCount: 0, want: 10 * time.Second},
		{retryCount: 1, want: 20 * time.Second},
		{retryCount: 2, want: 40 * time.Second},
		{retryCount: 3, want: 80 * time.Second},
		{retryCount: 5, want: 320 * time.Second},
		{retryCount: 100, want: 10 * time.Minute},
		{retryCount: -1, want: 10 * time.Second},
	}

	for _, tc := range tests {
		t.Run("", func(t *testing.T) {
			got := requeueBackoff(tc.retryCount)
			assert.Equal(t, tc.want, got, "retryCount=%d", tc.retryCount)
		})
	}
}
