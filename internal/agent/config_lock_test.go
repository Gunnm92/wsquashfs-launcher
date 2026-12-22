package agent

import (
	"fmt"
	"sync"
	"testing"
)

// Association et réglages écrits en même temps dans agent.json : aucun n'efface l'autre (TASK-047).
func TestAgentConfigConcurrentUpdates(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	const n = 20
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			if _, err := updateConfig(func(c *Config) error {
				c.Machines = upsertMachine(c.Machines, Machine{ID: fmt.Sprint("m", i)})
				return nil
			}); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if _, err := updateConfig(func(c *Config) error { c.GamesDir = fmt.Sprint("/jeux/", i); return nil }); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got := len(loadConfig().Machines); got != n {
		t.Errorf("%d machines gardées, attendu %d", got, n)
	}
}
