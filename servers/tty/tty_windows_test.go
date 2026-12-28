package tty

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/pufferpanel/pufferpanel/v3"
	"github.com/pufferpanel/pufferpanel/v3/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"
)

// TestMain lets this program play the role of a server, and of the panel when it sends Ctrl+C
func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == ConsoleInterruptCommand {
		if err := SendConsoleInterrupt(os.Args[2]); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	switch os.Getenv("FAKE_SERVER") {
	case "":
		os.Exit(m.Run())
	case "args":
		dir, _ := os.Getwd()
		fmt.Printf("args=%q dir=%s home=%s", os.Args[1:], filepath.Base(dir), filepath.Base(os.Getenv("HOME")))
	case "stdin":
		var line string
		fmt.Println("ready")
		_, _ = fmt.Scanln(&line)
		fmt.Printf("got=%s", line)
	case "interrupt":
		c := make(chan os.Signal, 1)
		signal.Notify(c, os.Interrupt)
		fmt.Println("ready")
		<-c
		time.Sleep(200 * time.Millisecond)
		fmt.Print("saved")
	case "parent":
		self, _ := os.Executable()
		child := exec.Command(self)
		child.Env = append(os.Environ(), "FAKE_SERVER=child")
		_ = child.Start()
		fmt.Printf("child=%d\n", child.Process.Pid)
		_ = child.Wait()
	case "child":
		time.Sleep(time.Minute)
	}
	os.Exit(0)
}

type output struct {
	sync.Mutex
	bytes.Buffer
}

func (o *output) Write(p []byte) (int, error) {
	o.Lock()
	defer o.Unlock()
	return o.Buffer.Write(p)
}

func (o *output) String() string {
	o.Lock()
	defer o.Unlock()
	return o.Buffer.String()
}

func startServer(t *testing.T, mode, command string) (*pufferpanel.Environment, *output) {
	out := &output{}
	env := &pufferpanel.Environment{
		ServerId:       "test",
		RootDirectory:  filepath.Join(t.TempDir(), "my server"),
		ConsoleTracker: pufferpanel.CreateTracker(),
		StatusTracker:  pufferpanel.CreateTracker(),
		StatsTracker:   pufferpanel.CreateTracker(),
		ConsoleBuffer:  pufferpanel.CreateCache(),
		Wait:           &sync.Mutex{},
		Wrapper:        out,
		Implementation: &tty{},
	}
	require.NoError(t, os.Mkdir(env.RootDirectory, 0755))
	require.NoError(t, env.ExecuteAsync(pufferpanel.ExecutionData{
		Command:     command,
		Environment: map[string]string{"FAKE_SERVER": mode},
	}))
	t.Cleanup(func() { _ = env.Kill(); _ = env.WaitForMainProcess() })
	return env, out
}

func self(t *testing.T) string {
	path, err := os.Executable()
	require.NoError(t, err)
	return `"` + path + `"`
}

func waitFor(t *testing.T, out *output, text string) {
	require.Eventually(t, func() bool { return strings.Contains(out.String(), text) }, 15*time.Second, 20*time.Millisecond, "no %q in the console", text)
}

func Test_tty_Arguments(t *testing.T) {
	env, out := startServer(t, "args", self(t)+` -Xmx8G @libraries/net/win_args.txt "a b" C:\some\path "c & d"`)
	require.NoError(t, env.WaitForMainProcess())
	assert.Contains(t, out.String(), `args=["-Xmx8G" "@libraries/net/win_args.txt" "a b" "C:\\some\\path" "c & d"]`)
	assert.Contains(t, out.String(), "dir=my server home=my server")
	assert.Equal(t, 0, env.GetLastExitCode())
}

func Test_tty_Stdin(t *testing.T) {
	env, out := startServer(t, "stdin", self(t))
	waitFor(t, out, "ready")
	assert.ErrorIs(t, env.ExecuteAsync(pufferpanel.ExecutionData{Command: self(t)}), pufferpanel.ErrProcessRunning)
	require.NoError(t, env.ExecuteInMainProcess("stop"))
	require.NoError(t, env.WaitForMainProcess())
	assert.Contains(t, out.String(), "got=stop")
}

func Test_tty_Interrupt(t *testing.T) {
	env, out := startServer(t, "interrupt", self(t))
	waitFor(t, out, "ready")
	require.NoError(t, env.SendCode(int(syscall.SIGINT)))
	require.NoError(t, env.WaitForMainProcessFor(15*time.Second))
	assert.Contains(t, out.String(), "saved")
	assert.Equal(t, 0, env.GetLastExitCode())
}

func Test_tty_KillStopsChildren(t *testing.T) {
	env, out := startServer(t, "parent", self(t))
	waitFor(t, out, "child=")
	var pid uint32
	_, err := fmt.Sscanf(out.String()[strings.Index(out.String(), "child="):], "child=%d", &pid)
	require.NoError(t, err)

	stats, err := env.GetStats()
	require.NoError(t, err)
	assert.Greater(t, stats.Memory, float64(1024*1024))

	child, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
	require.NoError(t, err)
	defer windows.CloseHandle(child)

	require.NoError(t, env.Kill())
	require.NoError(t, env.WaitForMainProcess())
	event, err := windows.WaitForSingleObject(child, 5000)
	require.NoError(t, err)
	assert.Equal(t, uint32(windows.WAIT_OBJECT_0), event)
	assert.Equal(t, 1, env.GetLastExitCode())

	running, _ := env.IsRunning()
	assert.False(t, running)
}

func Test_createCmd(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "start.bat"), []byte("@echo off\r\n"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "real.exe"), nil, 0644))
	require.NoError(t, utils.LinkBinary("real.exe", filepath.Join(root, "java17")))

	pr, err := createCmd(root, "", "start.bat nogui")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(root, "start.bat"), pr.Path)

	pr, err = createCmd(root, "", "./start.bat")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(root, "start.bat"), pr.Path)

	_, err = createCmd(root, "", "start.bat a & calc")
	assert.ErrorIs(t, err, ErrUnsafeBatchCommand)

	pr, err = createCmd(root, "", "java17 -version")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(root, "real.exe"), pr.Path)

	_, err = createCmd(root, "", "")
	assert.Error(t, err)
	_, err = createCmd(root, "", "does-not-exist")
	assert.Error(t, err)
}
