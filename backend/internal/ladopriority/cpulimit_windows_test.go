//go:build windows

package ladopriority

import (
	"context"
	"errors"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// fakeJob records the job calls capCPU makes.
type fakeJob struct {
	created  int
	info     *jobCPURateControl
	assigned []windows.Handle
	closed   []windows.Handle
	setErr   error
}

func installFakeJob(t *testing.T, f *fakeJob, cpus int) {
	t.Helper()
	oldCreate, oldSet, oldAssign, oldClose, oldNum, oldJob := createJobObject, setJobCPURate, assignToJob, closeHandle, numCPU, cpuJob
	t.Cleanup(func() {
		createJobObject, setJobCPURate, assignToJob, closeHandle, numCPU, cpuJob = oldCreate, oldSet, oldAssign, oldClose, oldNum, oldJob
	})
	createJobObject = func(*windows.SecurityAttributes, *uint16) (windows.Handle, error) {
		f.created++
		return windows.Handle(7), nil
	}
	setJobCPURate = func(_ windows.Handle, info *jobCPURateControl) error {
		copied := *info
		f.info = &copied
		return f.setErr
	}
	assignToJob = func(job, _ windows.Handle) error {
		f.assigned = append(f.assigned, job)
		return nil
	}
	closeHandle = func(h windows.Handle) error {
		f.closed = append(f.closed, h)
		return nil
	}
	numCPU = func() int { return cpus }
}

func TestLadoCPURateIsTheLimitsShareOfTheMachine(t *testing.T) {
	for _, tc := range []struct {
		limit, cpus int
		rate        uint32
		capped      bool
	}{
		{2, 16, 1250, true},
		{3, 8, 3750, true},
		{1, 20000, 1, true},
		{8, 8, fullCPURate, false},
		{64, 4, fullCPURate, false},
	} {
		rate, capped := cpuRate(tc.limit, tc.cpus)
		if rate != tc.rate || capped != tc.capped {
			t.Fatalf("cpuRate(%d, %d) = %d, %v, want %d, %v", tc.limit, tc.cpus, rate, capped, tc.rate, tc.capped)
		}
	}
}

func TestLadoCapCPUPutsThisProcessInAHardCappedJob(t *testing.T) {
	f := &fakeJob{}
	installFakeJob(t, f, 16)
	note := capCPU(2)
	if note != "cpu limit 2 (job cpu rate 1250/10000)" {
		t.Fatalf("capCPU() = %q", note)
	}
	if f.info == nil ||
		f.info.ControlFlags != jobCPURateControlEnable|jobCPURateControlHardCap || f.info.CpuRate != 1250 {
		t.Fatalf("job info %+v", f.info)
	}
	if len(f.assigned) != 1 || len(f.closed) != 0 || cpuJob != windows.Handle(7) {
		t.Fatalf("assigned %v closed %v held %v, want the job kept open", f.assigned, f.closed, cpuJob)
	}
}

func TestLadoCapCPUNeedsNoJobForEveryProcessor(t *testing.T) {
	f := &fakeJob{}
	installFakeJob(t, f, 4)
	if note := capCPU(4); Failed(note) || f.created != 0 {
		t.Fatalf("capCPU() = %q after %d jobs, want no job", note, f.created)
	}
}

func TestLadoCapCPUReportsAFailureAndClosesTheJob(t *testing.T) {
	f := &fakeJob{setErr: errors.New("The parameter is incorrect.")}
	installFakeJob(t, f, 16)
	if note := capCPU(2); !Failed(note) || !strings.Contains(note, "parameter is incorrect") {
		t.Fatalf("capCPU() = %q, want a failure", note)
	}
	if len(f.assigned) != 0 || len(f.closed) != 1 {
		t.Fatalf("assigned %v closed %v, want the job closed unassigned", f.assigned, f.closed)
	}
}

// The priority setting off still caps; the cap off still lowers.
func TestLadoApplyCapsAndLowersIndependently(t *testing.T) {
	set := stubClass(t, windows.NORMAL_PRIORITY_CLASS, nil)
	f := &fakeJob{}
	installFakeJob(t, f, 16)
	if notes := apply(context.Background(), options{cpuLimit: 2}); len(notes) != 1 || !strings.HasPrefix(notes[0], "cpu limit 2") || len(*set) != 0 {
		t.Fatalf("cap only: apply() = %v, priority calls %v", notes, *set)
	}
	if notes := apply(context.Background(), options{low: true}); len(notes) != 1 || notes[0] != "priority class below normal" || f.created != 1 {
		t.Fatalf("low only: apply() = %v after %d jobs", notes, f.created)
	}
}
