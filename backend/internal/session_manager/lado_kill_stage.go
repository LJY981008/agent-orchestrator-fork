package sessionmanager

// KillStage is the fixed name of the step of kill that failed. LADO logs it in
// place of the error, whose text can hold a token, a URL credential or a
// command line. It travels in KillResult rather than in the error, because the
// API mapping drops the original error chain.
type KillStage string

// The steps of kill that can fail, in the order it runs them.
const (
	KillStageCancelProvisioning  KillStage = "cancel_provisioning"
	KillStageOperationGuard      KillStage = "operation_guard"
	KillStageInterfaceTransition KillStage = "interface_transition"
	KillStageReadSession         KillStage = "read_session"
	KillStageEndSubagents        KillStage = "end_subagents"
	KillStageWorkspaceRows       KillStage = "workspace_rows"
	KillStageNativeSession       KillStage = "native_session"
	KillStagePreserveAttachments KillStage = "preserve_attachments"
	KillStageRuntime             KillStage = "runtime"
	KillStageReviewer            KillStage = "reviewer"
	// KillStageRecordTermination is the write that ends the session row, also
	// when a shell terminal that would not close kept the worktree.
	KillStageRecordTermination KillStage = "record_termination"
	KillStageLoadProject       KillStage = "load_project"
	KillStageRecordCleanup     KillStage = "record_cleanup"
	KillStagePreRemove         KillStage = "pre_remove"
	// KillStageWorkspace is a worktree that could not be removed and whose
	// preserved state could not be recorded either.
	KillStageWorkspace KillStage = "workspace"
)

// killFailed is kill's failed return: the step in the result, the error as it
// was. A nil error, which a preserved worktree ends with, names no step.
func killFailed(stage KillStage, err error) (KillResult, error) {
	if err == nil {
		return KillResult{}, nil
	}
	return KillResult{FailedStage: stage}, err
}

// failed is killFailed for the steps after kill started building its result:
// the result keeps what already happened, such as a terminated row.
func (s KillStage) failed(result KillResult, err error) (KillResult, error) {
	if err != nil {
		result.FailedStage = s
	}
	return result, err
}
