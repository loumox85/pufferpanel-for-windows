package tty

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/pufferpanel/pufferpanel/v3"
	"github.com/pufferpanel/pufferpanel/v3/logging"
	"github.com/pufferpanel/pufferpanel/v3/utils"
	"golang.org/x/sys/windows"
)

// ConsoleInterruptCommand is the hidden command which sends Ctrl+C to the console of a process, see SendConsoleInterrupt
const ConsoleInterruptCommand = "consoleInterrupt"

var ErrUnsafeBatchCommand = errors.New("special characters must be quoted in the command of a batch file")

// tty runs the servers directly on the host. Each server lives in its own job object, so that what it starts
// (npm starts node, a script starts java...) is measured and stopped with it.
type tty struct {
	locker       sync.Mutex
	mainProcess  *exec.Cmd
	job          *job
	statLocker   sync.Mutex
	lastStats    *pufferpanel.ServerStats
	lastStatTime time.Time

	//only used on Linux, but they are part of the server definition
	DisableUnshare bool     `json:"disableUnshare"`
	Mounts         []string `json:"mounts"`
}

func (t *tty) ExecuteAsyncImpl(environment *pufferpanel.Environment, steps pufferpanel.ExecutionData) error {
	pr, err := createCmd(environment.GetRootDirectory(), steps.WorkingDirectory, steps.Command)
	if err != nil {
		return err
	}

	pr.Env = createEnv(environment.GetRootDirectory(), steps.Environment)
	pr.Stdout = environment.Wrapper
	pr.Stderr = environment.Wrapper
	stdin, err := pr.StdinPipe()
	if err != nil {
		return err
	}

	environment.DisplayToConsole(true, "Starting process: %s", steps.Command)
	environment.Log(logging.Info, "Starting process in directory [%s]: %s", pr.Dir, steps.Command)

	processJob, err := startInJob(pr)
	if err != nil {
		return err
	}

	t.locker.Lock()
	t.mainProcess = pr
	t.job = processJob
	t.locker.Unlock()

	t.statLocker.Lock()
	t.lastStats = nil
	t.lastStatTime = time.Time{}
	t.statLocker.Unlock()

	_ = environment.StatusTracker.WriteMessage(pufferpanel.Transmission{
		Message: pufferpanel.ServerRunning{
			Running:    true,
			Installing: environment.IsInstalling(),
		},
		Type: pufferpanel.MessageTypeStatus,
	})

	environment.CreateConsoleStdinProxy(steps.StdInConfig, stdin)
	environment.Console.Start()

	go t.handleClose(environment, pr, processJob, steps.Callback)
	return nil
}

func (t *tty) current() (*exec.Cmd, *job) {
	t.locker.Lock()
	defer t.locker.Unlock()
	return t.mainProcess, t.job
}

func (t *tty) KillImpl(*pufferpanel.Environment) error {
	_, processJob := t.current()
	if processJob == nil {
		return nil
	}
	return processJob.terminate()
}

func (t *tty) GetStatsImpl(environment *pufferpanel.Environment) (*pufferpanel.ServerStats, error) {
	stats := &pufferpanel.ServerStats{}
	if environment.Server.Stats.Type == "jcmd" {
		//the attach API of Java which the panel speaks only exists on Linux
		stats.Jvm = &utils.JvmStats{}
	}

	_, processJob := t.current()
	if processJob == nil {
		return stats, nil
	}

	t.statLocker.Lock()
	defer t.statLocker.Unlock()

	//only fetch stats once every 5 seconds, to avoid excessive spam
	if t.lastStats != nil && t.lastStatTime.Add(5*time.Second).After(time.Now()) {
		return t.lastStats, nil
	}

	cpu, memory, err := processJob.usage(time.Second)
	if err != nil {
		if errors.Is(err, os.ErrClosed) {
			//it stopped while we were measuring
			return stats, nil
		}
		return nil, err
	}
	stats.Cpu = cpu
	stats.Memory = memory

	t.lastStats = stats
	t.lastStatTime = time.Now()
	return stats, nil
}

// SendCodeImpl Windows has no signals. SIGINT and SIGTERM become a Ctrl+C, so the server can still save before it stops.
// Everything else can only mean to stop now.
func (t *tty) SendCodeImpl(environment *pufferpanel.Environment, code int) error {
	process, processJob := t.current()
	if process == nil {
		return nil
	}

	switch syscall.Signal(code) {
	case syscall.SIGINT, syscall.SIGTERM:
		self, err := os.Executable()
		if err != nil {
			return err
		}
		//a process can only have one console, so another one has to join the console of the server
		helper := exec.Command(self, ConsoleInterruptCommand, strconv.Itoa(process.Process.Pid))
		helper.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.DETACHED_PROCESS}
		err = helper.Run()
		if err != nil {
			return fmt.Errorf("could not send Ctrl+C: %w", err)
		}
		return nil
	default:
		return processJob.terminate()
	}
}

func (t *tty) GetUidImpl(*pufferpanel.Environment) int {
	return -1
}

func (t *tty) GetGidImpl(*pufferpanel.Environment) int {
	return -1
}

func (t *tty) IsRunningImpl(*pufferpanel.Environment) (bool, error) {
	process, _ := t.current()
	return process != nil, nil
}

func (t *tty) handleClose(environment *pufferpanel.Environment, pr *exec.Cmd, processJob *job, callback func(exitCode int)) {
	err := pr.Wait()

	//stops whatever the server left behind
	processJob.close()

	_ = environment.Console.Close()

	exitCode := 1
	if pr.ProcessState != nil {
		exitCode = pr.ProcessState.ExitCode()
		environment.Log(logging.Debug, "%s\n", pr.ProcessState.String())
	}
	environment.LastExitCode = exitCode

	if err != nil {
		environment.Log(logging.Error, "Error waiting on process: %s\n", err)
	}

	t.locker.Lock()
	t.mainProcess = nil
	t.job = nil
	t.locker.Unlock()

	_ = environment.StatusTracker.WriteMessage(pufferpanel.Transmission{
		Message: pufferpanel.ServerRunning{
			Running:    false,
			Installing: environment.IsInstalling(),
		},
		Type: pufferpanel.MessageTypeStatus,
	})

	environment.Wait.Unlock()

	if callback != nil {
		callback(exitCode)
	}
}

func createCmd(rootDir, workDir, commandLine string) (*exec.Cmd, error) {
	//CreateProcess looks for the program from the directory of the panel, not from the one of the server
	rootDir, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, err
	}
	workDir = filepath.Join(rootDir, workDir)

	program, arguments := splitProgram(commandLine)
	if program == "" {
		return nil, exec.ErrNotFound
	}

	path, err := findProgram(program, workDir)
	if err != nil {
		return nil, err
	}
	path = utils.ResolveBinaryLink(path)

	switch strings.ToLower(filepath.Ext(path)) {
	case ".bat", ".cmd":
		//Windows gives these to cmd.exe, which would run what follows a special character
		if hasUnquotedSpecial(arguments) {
			return nil, ErrUnsafeBatchCommand
		}
	}

	pr := exec.Command(path)
	pr.Dir = workDir
	pr.SysProcAttr = &syscall.SysProcAttr{
		//programs do not agree on how to read quotes, so give them the arguments as they were written
		CmdLine: strings.TrimSpace(`"` + path + `" ` + arguments),
		//gives it a console without a window, which Ctrl+C needs
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	return pr, nil
}

// splitProgram separates the program from its arguments, which are kept as is
func splitProgram(commandLine string) (program, arguments string) {
	commandLine = strings.TrimSpace(commandLine)
	if strings.HasPrefix(commandLine, `"`) {
		program, arguments, _ = strings.Cut(commandLine[1:], `"`)
	} else if i := strings.IndexAny(commandLine, " \t\r\n"); i >= 0 {
		program, arguments = commandLine[:i], commandLine[i:]
	} else {
		program = commandLine
	}
	return program, strings.TrimSpace(arguments)
}

func findProgram(program, workDir string) (string, error) {
	program = filepath.FromSlash(program)
	if filepath.IsAbs(program) {
		return exec.LookPath(program)
	}
	if !strings.Contains(program, `\`) {
		path, err := exec.LookPath(program)
		if err == nil {
			return path, nil
		}
	}
	return exec.LookPath(filepath.Join(workDir, program))
}

func hasUnquotedSpecial(arguments string) bool {
	quoted := false
	for _, v := range arguments {
		switch v {
		case '"':
			quoted = !quoted
		case '\r', '\n':
			return true
		case '&', '|', '<', '>', '^':
			if !quoted {
				return true
			}
		}
	}
	return false
}

func createEnv(rootDir string, custom map[string]string) []string {
	//names are not case-sensitive on Windows, PATH and Path are the same variable
	type variable struct{ name, value string }
	variables := make(map[string]variable)
	set := func(name, value string) {
		variables[strings.ToUpper(name)] = variable{name, value}
	}

	for _, v := range os.Environ() {
		//hidden variables, such as "=C:=C:\", start with an equal sign
		name, value, valid := strings.Cut(v, "=")
		if !valid || name == "" || strings.HasPrefix(strings.ToUpper(name), "PUFFER_") {
			continue
		}
		set(name, value)
	}
	set("HOME", rootDir)
	set("TERM", "xterm-256color")
	for k, v := range custom {
		set(k, v)
	}

	result := make([]string, 0, len(variables))
	for _, v := range variables {
		result = append(result, v.name+"="+v.value)
	}
	return result
}
