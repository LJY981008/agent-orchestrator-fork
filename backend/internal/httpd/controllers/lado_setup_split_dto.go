package controllers

// LADO fork: DTOs for repository harness splits (issue #119,
// service/ladosetup repo_split*.go). No response carries a secret: a split
// never moves an entry with a literal credential, and an entry's content is
// what the repository already held at the base commit or what LADO holds
// for the project now.

import "time"

// LadoSetupRepoSplitIDParam names a repository harness split.
type LadoSetupRepoSplitIDParam struct {
	SplitID string `path:"splitId" description:"LADO repository harness split id."`
}

// LadoSetupRepoSplitEntryResponse is one entry of a repository's harness, as
// the split preview classifies it.
type LadoSetupRepoSplitEntryResponse struct {
	Tool         string   `json:"tool" enum:"claude-code,codex"`
	Kind         string   `json:"kind" enum:"instructions,setting,skill,agent,command,output_style,hook_script,mcp_server"`
	Name         string   `json:"name" description:"The item's name for an item target (the settings key, the skill folder, the path under agents/ or commands/), the repository path of an instruction file and of a .codex or .agents entry, and the server's name."`
	RepoPath     string   `json:"repoPath" description:"The file or folder in the repository, relative to its root with slashes."`
	Key          string   `json:"key" description:"The settings key or server name in repoPath; empty for a whole file or folder."`
	SHA256       string   `json:"sha256" description:"The entry as the repository holds it at the base commit: the file's bytes, the key's JSON value as written, or the folder's manifest."`
	Size         int64    `json:"size"`
	Target       string   `json:"target" enum:"item,instructions,connector" description:"Where the entry moves: a LADO item of the project, a block of the project's instructions, or a project connector."`
	ConnectorKey string   `json:"connectorKey" description:"The connector key a server would get; empty for other targets."`
	Proposal     string   `json:"proposal" enum:"move,keep,decide"`
	Reason       string   `json:"reason" description:"Why the entry has its proposal or cannot move, a stable code the app translates."`
	Movable      bool     `json:"movable" description:"False when the entry cannot move; reason says why. Choosing it to move is refused with LADO_SETUP_SPLIT_NOT_MOVABLE."`
	Warnings     []string `json:"warnings" description:"Stable codes, such as connector_key_renamed or literal_credentials."`
}

// LadoSetupRepoSplitViewEntryResponse is one entry a split moves, with its
// stored content.
type LadoSetupRepoSplitViewEntryResponse struct {
	Position          int    `json:"position"`
	Target            string `json:"target" enum:"item,instructions,connector"`
	EntryState        string `json:"entryState" enum:"pending,active,skipped,reverted"`
	SkipReason        string `json:"skipReason" description:"Why a skipped connector was not created, such as connector_key_taken; empty for the others."`
	Tool              string `json:"tool" enum:"claude-code,codex"`
	Kind              string `json:"kind" enum:"instructions,setting,skill,agent,command,output_style,hook_script,mcp_server"`
	Name              string `json:"name"`
	RepoPath          string `json:"repoPath"`
	Key               string `json:"key"`
	SHA256            string `json:"sha256" description:"The entry as the repository held it at the base commit."`
	ContentSHA256     string `json:"contentSha256" description:"The moved content LADO stored: the item's version 1, the block's text or the server's definition."`
	Size              int64  `json:"size"`
	InstructionTarget string `json:"instructionTarget" description:"worker, orchestrator or both for an instruction file; empty for other targets."`
	ConnectorKey      string `json:"connectorKey" description:"The connector key of a server; empty for other targets."`
	ItemID            string `json:"itemId" description:"The item an activated item entry created; empty before."`
	ConnectorID       string `json:"connectorId" description:"The connector a connector entry created; empty before."`
	Content           string `json:"content" description:"The moved content as text, at most 64 KiB; a folder shows its manifest."`
	Truncated         bool   `json:"truncated" description:"The content has more than the 64 KiB shown."`
}

// LadoSetupRepoSplitResponse is a split as the app shows it.
type LadoSetupRepoSplitResponse struct {
	ID                  string                                `json:"id"`
	ProjectID           string                                `json:"projectId"`
	State               string                                `json:"state" enum:"pending_merge,active,reverting,reverted,abandoned"`
	AbandonReason       string                                `json:"abandonReason" description:"Why an abandoned split ended: task_cancelled, task_closed_unmerged, task_missing or discarded; empty otherwise."`
	BaseRef             string                                `json:"baseRef" description:"The remote default branch the split read the repository at."`
	BaseCommit          string                                `json:"baseCommit"`
	PlanSHA256          string                                `json:"planSha256" description:"The plan the approval's confirmation signed."`
	OS                  string                                `json:"os"`
	Actor               string                                `json:"actor"`
	CreatedAt           time.Time                             `json:"createdAt"`
	ActivatedAt         *time.Time                            `json:"activatedAt,omitempty"`
	RevertRequestedAt   *time.Time                            `json:"revertRequestedAt,omitempty"`
	EndedAt             *time.Time                            `json:"endedAt,omitempty" description:"When it was reverted or abandoned."`
	TaskID              string                                `json:"taskId" description:"The cleanup task; empty until it is recorded."`
	TaskState           string                                `json:"taskState" description:"The cleanup task's state; empty without a task. A failed one keeps the split pending_merge."`
	IssueURL            string                                `json:"issueUrl"`
	RevertTaskID        string                                `json:"revertTaskId" description:"The latest revert's task; empty before one."`
	RevertTaskState     string                                `json:"revertTaskState"`
	RevertIssueURL      string                                `json:"revertIssueUrl"`
	Error               string                                `json:"error" description:"The last error of the loop that drives the split; empty once a step succeeds."`
	InstructionsMissing bool                                  `json:"instructionsMissing" description:"A block of an activated split is no longer in the project's instructions."`
	Entries             []LadoSetupRepoSplitViewEntryResponse `json:"entries"`
	StillInRepo         []string                              `json:"stillInRepo" description:"The moved paths (with #<key> for a key) the main checkout still holds after activation: it was not pulled yet."`
}

// LadoSetupRepoSplitPreviewResponse is what a project's repository harness
// split would move, and the project's splits.
type LadoSetupRepoSplitPreviewResponse struct {
	ProjectID           string                            `json:"projectId"`
	BaseRef             string                            `json:"baseRef" description:"The remote default branch the preview read, such as origin/main; empty when the repository has none."`
	BaseCommit          string                            `json:"baseCommit" description:"Its tip; empty when the repository has none, which refuses an approval with LADO_SETUP_SPLIT_NO_BASE."`
	HeadDiffers         bool                              `json:"headDiffers" description:"The main checkout's HEAD is not the base commit."`
	OS                  string                            `json:"os"`
	OSVerified          bool                              `json:"osVerified" description:"LADO measured that sessions get project items on this OS; an approval needs it."`
	LadoMode            bool                              `json:"ladoMode"`
	RepositoryConnected bool                              `json:"repositoryConnected"`
	Entries             []LadoSetupRepoSplitEntryResponse `json:"entries"`
	Splits              []LadoSetupRepoSplitResponse      `json:"splits" description:"The project's splits, newest first."`
}

// LadoSetupRepoSplitChoiceRequest names a preview entry and what to do with
// it.
type LadoSetupRepoSplitChoiceRequest struct {
	Tool              string `json:"tool" enum:"claude-code,codex"`
	Kind              string `json:"kind" enum:"instructions,setting,skill,agent,command,output_style,hook_script,mcp_server"`
	Name              string `json:"name"`
	Action            string `json:"action" enum:"move,keep"`
	InstructionTarget string `json:"instructionTarget,omitempty" enum:"worker,orchestrator,both" description:"Where a moved instruction file goes; both when left out."`
}

// SplitLadoSetupRepoRequest previews a split with dryRun, or approves the
// plan the preview hashed. Entries the request does not name stay in the
// repository.
type SplitLadoSetupRepoRequest struct {
	Entries    []LadoSetupRepoSplitChoiceRequest `json:"entries"`
	DryRun     bool                              `json:"dryRun,omitempty" description:"Preview the split without making it; needs no presence proof."`
	PlanSHA256 string                            `json:"planSha256,omitempty" description:"The preview's planSha256; an approval refuses another one with LADO_SETUP_CHANGED."`
}

// LadoSetupRepoSplitInstructionResponse is a moved instruction file and
// where it goes.
type LadoSetupRepoSplitInstructionResponse struct {
	RepoPath          string `json:"repoPath"`
	InstructionTarget string `json:"instructionTarget" enum:"worker,orchestrator,both"`
}

// LadoSetupRepoSplitConnectorResponse is a moved server and its connector
// key.
type LadoSetupRepoSplitConnectorResponse struct {
	Name string `json:"name"`
	Key  string `json:"key"`
}

// LadoSetupRepoSplitKeyEditResponse is a key the cleanup removes from a
// file.
type LadoSetupRepoSplitKeyEditResponse struct {
	Path string `json:"path"`
	Key  string `json:"key"`
}

// LadoSetupRepoSplitWarningResponse is a warning about one entry, or about
// the whole split when repoPath is empty.
type LadoSetupRepoSplitWarningResponse struct {
	RepoPath string `json:"repoPath"`
	Key      string `json:"key"`
	Code     string `json:"code"`
}

// LadoSetupRepoSplitConflictResponse is a problem that refuses the approval.
type LadoSetupRepoSplitConflictResponse struct {
	Code    string         `json:"code" description:"An API error code, such as LADO_SETUP_SPLIT_NOT_MOVABLE."`
	Details map[string]any `json:"details" nullable:"false" description:"The entry and its reason."`
}

// LadoSetupRepoSplitApproveResponse is a split's dry run, or the split an
// approval recorded. The dry run fills the plan fields; an approval sets
// applied and split.
type LadoSetupRepoSplitApproveResponse struct {
	PlanSHA256          string                                  `json:"planSha256" description:"The hash the desktop app's confirmation signs (presence action setup.repo_split)."`
	OS                  string                                  `json:"os"`
	OSVerified          bool                                    `json:"osVerified"`
	LadoMode            bool                                    `json:"ladoMode"`
	RepositoryConnected bool                                    `json:"repositoryConnected"`
	Items               int                                     `json:"items" description:"How many entries become project items."`
	Instructions        []LadoSetupRepoSplitInstructionResponse `json:"instructions"`
	Connectors          []LadoSetupRepoSplitConnectorResponse   `json:"connectors"`
	Kept                int                                     `json:"kept" description:"How many entries stay in the repository."`
	DeletePaths         []string                                `json:"deletePaths" description:"The files and folders the cleanup removes."`
	EditKeys            []LadoSetupRepoSplitKeyEditResponse     `json:"editKeys" description:"The keys and servers the cleanup removes from a file."`
	Warnings            []LadoSetupRepoSplitWarningResponse     `json:"warnings"`
	Conflicts           []LadoSetupRepoSplitConflictResponse    `json:"conflicts" description:"The entries chosen to move that cannot (LADO_SETUP_SPLIT_NOT_MOVABLE)."`
	Pending             bool                                    `json:"pending" description:"The project has a split pending_merge or reverting, which refuses an approval with LADO_SETUP_SPLIT_PENDING."`
	Applied             bool                                    `json:"applied" description:"False for a dry run, which changes nothing."`
	Split               *LadoSetupRepoSplitResponse             `json:"split,omitempty" description:"The split an approval recorded; omitted for a dry run."`
	TaskWarnings        []string                                `json:"taskWarnings" description:"What went wrong after the split was recorded, such as LADO_ISSUE_CREATE_UNCONFIRMED for a cleanup task whose issue LADO could not confirm."`
}

// RevertLadoSetupRepoSplitRequest previews a revert with dryRun, or starts
// it.
type RevertLadoSetupRepoSplitRequest struct {
	DryRun bool `json:"dryRun,omitempty" description:"Preview the revert without starting it; needs no presence proof."`
}

// LadoSetupRepoSplitRevertEntryResponse is one entry a revert puts back.
type LadoSetupRepoSplitRevertEntryResponse struct {
	Target          string `json:"target" enum:"item,instructions,connector"`
	Name            string `json:"name"`
	RepoPath        string `json:"repoPath"`
	Key             string `json:"key"`
	OriginalSHA256  string `json:"originalSha256" description:"The moved content's hash."`
	CurrentSHA256   string `json:"currentSha256" description:"What LADO holds now."`
	Version         int    `json:"version" description:"The item's latest version; 1 for what is not an item."`
	Changed         bool   `json:"changed" description:"LADO's content differs from what moved; the revert puts the current content back."`
	SecretSuspected bool   `json:"secretSuspected" description:"The changed content looks like it holds a secret, which the revert's commit would publish; the revert is refused with LADO_SETUP_SPLIT_REVERT_SECRET."`
}

// LadoSetupRepoSplitRevertResponse is a revert's dry run, or the split now
// reverting.
type LadoSetupRepoSplitRevertResponse struct {
	SplitID      string                                  `json:"splitId"`
	Entries      []LadoSetupRepoSplitRevertEntryResponse `json:"entries"`
	ChangedCount int                                     `json:"changedCount"`
	Applied      bool                                    `json:"applied" description:"False for a dry run, which changes nothing."`
	Split        *LadoSetupRepoSplitResponse             `json:"split,omitempty" description:"The split now reverting; omitted for a dry run."`
	TaskWarnings []string                                `json:"taskWarnings" description:"What went wrong after the revert started, such as LADO_ISSUE_CREATE_UNCONFIRMED."`
}

// LadoSetupRepoSplitDiscardResponse is a split a discard abandoned.
type LadoSetupRepoSplitDiscardResponse struct {
	Split LadoSetupRepoSplitResponse `json:"split"`
}
