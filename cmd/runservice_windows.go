package main

import (
	"fmt"
	"os"
	"time"

	"github.com/pufferpanel/pufferpanel/v3/logging"
	"github.com/spf13/cobra"
	"golang.org/x/sys/windows/svc"
)

const ServiceName = "PufferPanel"

var runServiceCmd = &cobra.Command{
	Use:   "runService",
	Short: "Runs the panel as a service",
	Run:   executeRunService,
}

func executeRunService(cmd *cobra.Command, args []string) {
	if err := svc.Run(ServiceName, &service{}); err != nil {
		fmt.Printf("Error running as a service, use \"run\" outside of one: %s\n", err)
		os.Exit(1)
	}
}

type service struct{}

func (m *service) Execute(args []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (ssec bool, errno uint32) {
	changes <- svc.Status{State: svc.StartPending}

	term, success := internalRun()
	if !success || term == nil {
		return true, 1
	}

	//pre-shutdown comes before the regular shutdown and gives us minutes instead of seconds to stop the servers
	changes <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptPreShutdown}

	failed := false
loop:
	for {
		select {
		case <-term:
			//nobody asked us to stop, so report it as a failure and let the service manager restart us
			failed = true
			break loop
		case c := <-r:
			switch c.Cmd {
			case svc.Interrogate:
				changes <- c.CurrentStatus
			case svc.Stop, svc.PreShutdown, svc.Shutdown:
				logging.Info.Printf("Received stop command\n")
				break loop
			}
		}
	}

	//the game servers save while they stop, so do not leave before they are done
	done := make(chan bool)
	go func() {
		defer close(done)
		closePanel()
	}()

	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for checkpoint := uint32(1); ; checkpoint++ {
		changes <- svc.Status{State: svc.StopPending, CheckPoint: checkpoint, WaitHint: 20000}
		select {
		case <-done:
			if failed {
				return true, 2
			}
			return
		case <-ticker.C:
		}
	}
}
