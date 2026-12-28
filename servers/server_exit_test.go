package servers

import (
	"container/list"
	"io"
	"testing"

	"github.com/pufferpanel/pufferpanel/v3"
	"github.com/stretchr/testify/require"
)

func TestAfterExit(t *testing.T) {
	previousQueue, previousRunning := queue, running
	defer func() { queue, running = previousQueue, previousRunning }()
	running = true

	for name, test := range map[string]struct {
		stopRequested, autoRestart bool
		exitCode, starts           int
	}{
		"crash":                            {exitCode: 1, starts: 1},
		"normal exit":                      {exitCode: 0, starts: 0},
		"stopped on request":               {stopRequested: true, exitCode: 0xc000013a, starts: 0},
		"stopped on request, auto restart": {stopRequested: true, autoRestart: true, exitCode: 0xc000013a, starts: 1},
	} {
		t.Run(name, func(t *testing.T) {
			queue = list.New()
			server := CreateProgram()
			server.RunningEnvironment = &pufferpanel.Environment{Wrapper: io.Discard, ConsoleBuffer: pufferpanel.CreateCache(), ConsoleTracker: pufferpanel.CreateTracker()}
			server.Execution.AutoRestartFromCrash = true
			server.Execution.AutoRestartFromGraceful = test.autoRestart
			server.stopRequested.Store(test.stopRequested)

			server.isUnsafeRunning.Lock()
			server.afterExit(test.exitCode)
			require.Equal(t, test.starts, queue.Len())
			require.False(t, server.stopRequested.Load())
		})
	}
}
