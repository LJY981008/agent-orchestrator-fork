//go:build windows

package ladopriority

import (
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// jobCPURateControl is JOBOBJECT_CPU_RATE_CONTROL_INFORMATION with the
// CpuRate member of its union: a hard cap in hundredths of a percent of all
// the machine's processors. x/sys/windows has no type for it.
type jobCPURateControl struct {
	ControlFlags uint32
	CpuRate      uint32
}

const (
	jobCPURateControlEnable  = 0x1 // JOB_OBJECT_CPU_RATE_CONTROL_ENABLE
	jobCPURateControlHardCap = 0x4 // JOB_OBJECT_CPU_RATE_CONTROL_HARD_CAP
	// fullCPURate is CpuRate for every processor: 100% in hundredths.
	fullCPURate = 10000
)

// The job calls and the processor count are replaced in tests.
var (
	createJobObject = windows.CreateJobObject
	setJobCPURate   = func(job windows.Handle, info *jobCPURateControl) error {
		_, err := windows.SetInformationJobObject(job, windows.JobObjectCpuRateControlInformation,
			uintptr(unsafe.Pointer(info)), uint32(unsafe.Sizeof(*info)))
		return err
	}
	assignToJob = windows.AssignProcessToJobObject
	closeHandle = windows.CloseHandle
	numCPU      = runtime.NumCPU
)

// cpuJob is the job capCPU put this process in. It stays open for the
// process's life: the job, and the cap on every process in it, would end
// with its last handle.
var cpuJob windows.Handle

// capCPU puts this process in a new job object whose CPU rate is hard-capped
// at limit cores' share of the machine. Child processes start in the job, so
// the agent and everything it runs share the cap. The job has no kill-on-close
// limit: it only caps. A limit of every processor or more needs no job.
func capCPU(limit int) string {
	rate, capped := cpuRate(limit, numCPU())
	if !capped {
		return fmt.Sprintf("cpu limit %d (no cap: %d processors)", limit, numCPU())
	}
	step := fmt.Sprintf("cpu limit %d", limit)
	job, err := createJobObject(nil, nil)
	if err != nil {
		return failure(step, err)
	}
	info := jobCPURateControl{ControlFlags: jobCPURateControlEnable | jobCPURateControlHardCap, CpuRate: rate}
	if err := setJobCPURate(job, &info); err != nil {
		_ = closeHandle(job)
		return failure(step, err)
	}
	if err := assignToJob(job, windows.CurrentProcess()); err != nil {
		_ = closeHandle(job)
		return failure(step, err)
	}
	cpuJob = job
	return fmt.Sprintf("%s (job cpu rate %d/%d)", step, rate, fullCPURate)
}

// cpuRate is the job's CpuRate for limit cores on a machine with cpus
// processors, and whether that caps anything at all.
func cpuRate(limit, cpus int) (uint32, bool) {
	if cpus < 1 || limit >= cpus {
		return fullCPURate, false
	}
	rate := limit * fullCPURate / cpus
	if rate < 1 {
		rate = 1
	}
	return uint32(rate), true
}
