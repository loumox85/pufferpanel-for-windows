package tty

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"time"
	"unsafe"

	"github.com/shirou/gopsutil/process"
	"golang.org/x/sys/windows"
)

const (
	jobBasicAccountingInformation = 1
	jobBasicProcessIdList         = 3
	jobMaxProcesses               = 1024
)

var (
	kernel32                  = windows.NewLazySystemDLL("kernel32.dll")
	procAttachConsole         = kernel32.NewProc("AttachConsole")
	procFreeConsole           = kernel32.NewProc("FreeConsole")
	procSetConsoleCtrlHandler = kernel32.NewProc("SetConsoleCtrlHandler")
	procNtResumeProcess       = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtResumeProcess")
)

// job groups a process with everything it starts. When it is closed, even because the panel crashed, they all stop.
type job struct {
	locker sync.RWMutex
	handle windows.Handle
}

type jobAccounting struct {
	TotalUserTime             int64
	TotalKernelTime           int64
	ThisPeriodTotalUserTime   int64
	ThisPeriodTotalKernelTime int64
	TotalPageFaultCount       uint32
	TotalProcesses            uint32
	ActiveProcesses           uint32
	TotalTerminatedProcesses  uint32
}

type jobProcessIds struct {
	Assigned uint32
	Listed   uint32
	Ids      [jobMaxProcesses]uintptr
}

// allowInterrupt makes sure that the servers do not inherit an order to ignore Ctrl+C from whatever started the panel
var allowInterrupt = sync.OnceFunc(func() {
	_, _, _ = procSetConsoleCtrlHandler.Call(0, 0)
})

// startInJob starts the command suspended, so it cannot start anything before it is in the job
func startInJob(pr *exec.Cmd) (*job, error) {
	allowInterrupt()

	handle, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, fmt.Errorf("could not create job: %w", err)
	}
	j := &job{handle: handle}

	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(handle, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	if err != nil {
		j.close()
		return nil, fmt.Errorf("could not configure job: %w", err)
	}

	pr.SysProcAttr.CreationFlags |= windows.CREATE_SUSPENDED
	err = pr.Start()
	if err != nil {
		j.close()
		return nil, err
	}

	err = j.adopt(uint32(pr.Process.Pid))
	if err != nil {
		_ = pr.Process.Kill()
		_ = pr.Wait()
		j.close()
		return nil, err
	}
	return j, nil
}

func (j *job) adopt(pid uint32) error {
	handle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|windows.PROCESS_SUSPEND_RESUME, false, pid)
	if err != nil {
		return fmt.Errorf("could not open process: %w", err)
	}
	defer windows.CloseHandle(handle)

	err = windows.AssignProcessToJobObject(j.handle, handle)
	if err != nil {
		return fmt.Errorf("could not assign process to job: %w", err)
	}
	status, _, _ := procNtResumeProcess.Call(uintptr(handle))
	if status != 0 {
		return fmt.Errorf("could not resume process: %w", windows.NTStatus(status))
	}
	return nil
}

func (j *job) close() {
	j.locker.Lock()
	defer j.locker.Unlock()
	if j.handle != 0 {
		_ = windows.CloseHandle(j.handle)
		j.handle = 0
	}
}

func (j *job) terminate() error {
	j.locker.RLock()
	defer j.locker.RUnlock()
	if j.handle == 0 {
		return nil
	}
	return windows.TerminateJobObject(j.handle, 1)
}

// usage gives the CPU usage in percent of one core, and the memory in bytes
func (j *job) usage(interval time.Duration) (cpu float64, memory float64, err error) {
	before, err := j.cpuTime()
	if err != nil {
		return
	}
	start := time.Now()
	time.Sleep(interval)
	after, err := j.cpuTime()
	if err != nil {
		return
	}
	cpu = 100 * float64(after-before) / float64(time.Since(start))

	ids := &jobProcessIds{}
	err = j.query(jobBasicProcessIdList, unsafe.Pointer(ids), unsafe.Sizeof(*ids))
	if err != nil {
		return
	}
	for _, id := range ids.Ids[:min(ids.Listed, jobMaxProcesses)] {
		//it may be gone already
		pr, e := process.NewProcess(int32(id))
		if e != nil {
			continue
		}
		if info, e := pr.MemoryInfo(); e == nil {
			memory += float64(info.RSS)
		}
	}
	return
}

func (j *job) cpuTime() (time.Duration, error) {
	info := &jobAccounting{}
	err := j.query(jobBasicAccountingInformation, unsafe.Pointer(info), unsafe.Sizeof(*info))
	//in units of 100ns
	return time.Duration((info.TotalUserTime + info.TotalKernelTime) * 100), err
}

func (j *job) query(class int32, info unsafe.Pointer, size uintptr) error {
	j.locker.RLock()
	defer j.locker.RUnlock()
	if j.handle == 0 {
		return os.ErrClosed
	}
	return windows.QueryInformationJobObject(j.handle, class, uintptr(info), uint32(size), nil)
}

// SendConsoleInterrupt joins the console of a process and presses Ctrl+C in it.
// The caller loses its own console, so this has to run in a process of its own.
func SendConsoleInterrupt(pid string) error {
	id, err := strconv.ParseUint(pid, 10, 32)
	if err != nil {
		return err
	}
	_, _, _ = procFreeConsole.Call()
	if ok, _, e := procAttachConsole.Call(uintptr(id)); ok == 0 {
		return fmt.Errorf("could not attach to console: %w", e)
	}
	//we are in that console too now, so do not stop ourselves
	if ok, _, e := procSetConsoleCtrlHandler.Call(0, 1); ok == 0 {
		return fmt.Errorf("could not ignore Ctrl+C: %w", e)
	}
	return windows.GenerateConsoleCtrlEvent(windows.CTRL_C_EVENT, 0)
}
