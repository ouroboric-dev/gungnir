package trackertest

import (
	"testing"
	"time"
)

func TestLimit(t *testing.T) {
	for _, tc := range []struct{ in, want time.Duration }{
		{90 * time.Second, 60 * time.Second},
		{0, 60 * time.Second},
		{-time.Second, 60 * time.Second},
		{time.Second, time.Second},
		{60 * time.Second, 60 * time.Second},
	} {
		if got := limit(tc.in); got != tc.want {
			t.Errorf("limit(%s) = %s, want %s", tc.in, got, tc.want)
		}
	}
}
