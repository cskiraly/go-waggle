//go:build pollinate_e2e

package pollinate

import (
	"fmt"
	"testing"
	"time"
)

// TestE2E runs one subnet at full size. Env vars: POLLINATE_NODES, POLLINATE_VALS, POLLINATE_DEGREE,
// POLLINATE_SEED, POLLINATE_VAL_DELAY, POLLINATE_REQ_TIMEOUT and POLLINATE_WALL (wall clock limit for each sub-test).
func TestE2E(t *testing.T) {
	cfg := DefaultConfig()
	cfg.RequestTimeout = envDur(t, "POLLINATE_REQ_TIMEOUT", cfg.RequestTimeout)
	for _, bw := range []struct{ up, down int }{{25, 50}, {50, 100}} {
		t.Run(fmt.Sprintf("home-%d-%d", bw.up, bw.down), func(t *testing.T) {
			runE2E(t, e2eParams{
				nodes:    envInt(t, "POLLINATE_NODES", 100),
				vals:     envInt(t, "POLLINATE_VALS", 20),
				degree:   envInt(t, "POLLINATE_DEGREE", 30),
				seed:     uint64(envInt(t, "POLLINATE_SEED", 1)),
				valDelay: envDur(t, "POLLINATE_VAL_DELAY", 0),
				homeUp:   bw.up,
				homeDown: bw.down,
				wall:     envDur(t, "POLLINATE_WALL", 12*time.Minute),
				cfg:      cfg,
			})
		})
	}
}
