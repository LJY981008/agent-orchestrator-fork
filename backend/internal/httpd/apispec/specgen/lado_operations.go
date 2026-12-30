package specgen

// LADO fork: LADO's API operations and schema names (docs/LJY-PRD/TDD.md
// §1.1 and §13). build.go only appends ladoOperations(); the schema names join
// schemaNames here so LADO stays out of that upstream map.

import (
	"net/http"
	"slices"

	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
)

func init() {
	for defaultName, clean := range ladoSchemaNames {
		schemaNames[defaultName] = clean
	}
	for defaultName, clean := range ladoReviewMetricsSchemaNames {
		schemaNames[defaultName] = clean
	}
	for defaultName, clean := range ladoCompletionSchemaNames {
		schemaNames[defaultName] = clean
	}
}

var ladoSchemaNames = map[string]string{ //nolint:gosec // G101: schema names, not credentials.
	// Merge verdict of a session's LADO execution (issue #267).
	"DomainLadoMergeVerdict": "LadoMergeVerdict",
	// Connector access and Slack drafts (issue #253).
	"ControllersLadoConnectorIDParam":              "LadoConnectorIDParam",
	"ControllersLadoSlackDraftIDParam":             "LadoSlackDraftIDParam",
	"ControllersListLadoSlackDraftsQuery":          "ListLadoSlackDraftsQuery",
	"ControllersLadoConnectorAppRequest":           "LadoConnectorAppRequest",
	"ControllersLadoConnectorAppResponse":          "LadoConnectorApp",
	"ControllersLadoConnectorInfo":                 "LadoConnectorInfo",
	"ControllersLadoSlackIdentity":                 "LadoSlackIdentity",
	"ControllersLadoSlackChannel":                  "LadoSlackChannel",
	"ControllersLadoBlockedTool":                   "LadoBlockedTool",
	"ControllersLadoConnectorAccessResponse":       "LadoConnectorAccess",
	"ControllersUpdateLadoConnectorAccessRequest":  "UpdateLadoConnectorAccessRequest",
	"ControllersLadoSlackDraftResponse":            "LadoSlackDraft",
	"ControllersListLadoSlackDraftsResponse":       "ListLadoSlackDraftsResponse",
	"ControllersLadoSlackDraftEnvelope":            "LadoSlackDraftEnvelope",
	"ControllersApproveLadoSlackDraftRequest":      "ApproveLadoSlackDraftRequest",
	"ControllersLadoConnectorRedirectsResponse":    "LadoConnectorRedirects",
	"ControllersLadoProjectIDParam":                "LadoProjectIDParam",
	"ControllersLadoProjectSettingsResponse":       "LadoProjectSettingsResponse",
	"ControllersUpdateLadoProjectSettingsRequest":  "UpdateLadoProjectSettingsRequest",
	"ControllersCheckLadoConnectionRequest":        "CheckLadoConnectionRequest",
	"ControllersCreateLadoConnectionRequest":       "CreateLadoConnectionRequest",
	"ControllersLadoPermissionResponse":            "LadoPermissionResponse",
	"ControllersLadoTokenCheckResponse":            "LadoTokenCheckResponse",
	"ControllersLadoSSHCheckResponse":              "LadoSSHCheckResponse",
	"ControllersLadoLinkedProjectResponse":         "LadoLinkedProjectResponse",
	"ControllersLadoConnectionCheckResponse":       "LadoConnectionCheckResponse",
	"ControllersLadoConnectionResponse":            "LadoConnectionResponse",
	"ControllersLadoCredentialHostParam":           "LadoCredentialHostParam",
	"ControllersStoreLadoCredentialRequest":        "StoreLadoCredentialRequest",
	"ControllersLadoCredentialResponse":            "LadoCredentialResponse",
	"ControllersLadoCredentialListResponse":        "LadoCredentialListResponse",
	"ControllersLadoTaskIDParam":                   "LadoTaskIDParam",
	"ControllersLadoPlanRequestIDParam":            "LadoPlanRequestIDParam",
	"ControllersLadoPlanWorkerResponse":            "LadoPlanWorkerResponse",
	"ControllersLadoPlanFindingResponse":           "LadoPlanFindingResponse",
	"ControllersLadoPlanCritiqueResponse":          "LadoPlanCritiqueResponse",
	"ControllersLadoPlanSessionUsageResponse":      "LadoPlanSessionUsageResponse",
	"ControllersLadoPlanMetricsResponse":           "LadoPlanMetricsResponse",
	"ControllersSubmitLadoPlanRequest":             "SubmitLadoPlanRequest",
	"ControllersLadoPlanFindingInput":              "LadoPlanFindingInput",
	"ControllersSubmitLadoCritiqueRequest":         "SubmitLadoCritiqueRequest",
	"ControllersLadoPlanReviewSettingsDTO":         "LadoPlanReviewSettings",
	"ControllersListLadoTasksQuery":                "ListLadoTasksQuery",
	"ControllersLadoTaskIssueResponse":             "LadoTaskIssueResponse",
	"ControllersLadoTaskResponse":                  "LadoTaskResponse",
	"ControllersLadoTaskListResponse":              "LadoTaskListResponse",
	"ControllersCreateLadoTaskRequest":             "CreateLadoTaskRequest",
	"ControllersUpdateLadoTaskRequest":             "UpdateLadoTaskRequest",
	"ControllersImportLadoTasksRequest":            "ImportLadoTasksRequest",
	"ControllersImportLadoTasksResponse":           "ImportLadoTasksResponse",
	"ControllersLadoIssueResponse":                 "LadoIssueResponse",
	"ControllersLadoProjectIssuesResponse":         "LadoProjectIssuesResponse",
	"ControllersLadoRepositoryResponse":            "LadoRepositoryResponse",
	"ControllersLadoRepositoryFailureResponse":     "LadoRepositoryFailureResponse",
	"ControllersLadoProjectRepositoriesResponse":   "LadoProjectRepositoriesResponse",
	"ControllersLadoPlanIDParam":                   "LadoPlanIDParam",
	"ControllersLadoPresenceHeaderParam":           "LadoPresenceHeaderParam",
	"ControllersLadoPlanRevisionSummaryResponse":   "LadoPlanRevisionSummaryResponse",
	"ControllersLadoTaskPlanResponse":              "LadoTaskPlanResponse",
	"ControllersLadoPlanProblemResponse":           "LadoPlanProblemResponse",
	"ControllersLadoPlanRevisionResponse":          "LadoPlanRevisionResponse",
	"ControllersLadoPlanRequestResponse":           "LadoPlanRequestResponse",
	"ControllersLadoPlanApprovalResponse":          "LadoPlanApprovalResponse",
	"ControllersLadoPlanHistoryResponse":           "LadoPlanHistoryResponse",
	"ControllersLadoPlanContentResponse":           "LadoPlanContentResponse",
	"ControllersLadoPlanResponse":                  "LadoPlanResponse",
	"ControllersCreateLadoPlanRequestRequest":      "CreateLadoPlanRequestRequest",
	"ControllersApproveLadoPlanRequest":            "ApproveLadoPlanRequest",
	"ControllersLadoIssueTextResponse":             "LadoIssueTextResponse",
	"ControllersLadoIssueCommentResponse":          "LadoIssueCommentResponse",
	"ControllersLadoTaskViewResponse":              "LadoTaskViewResponse",
	"ControllersLadoIssueChangesResponse":          "LadoIssueChangesResponse",
	"ControllersLadoIssueCommentChangeResponse":    "LadoIssueCommentChangeResponse",
	"ControllersLadoRuleIDParam":                   "LadoRuleIDParam",
	"ControllersListLadoRulesQuery":                "ListLadoRulesQuery",
	"ControllersLadoEffectiveQuery":                "LadoEffectiveQuery",
	"ControllersLadoRuleCeiling":                   "LadoRuleCeiling",
	"ControllersLadoRuleOverrideResponse":          "LadoRuleOverrideResponse",
	"ControllersLadoRuleResponse":                  "LadoRuleResponse",
	"ControllersLadoRuleListResponse":              "LadoRuleListResponse",
	"ControllersLadoRuleVersionResponse":           "LadoRuleVersionResponse",
	"ControllersLadoRuleDetailResponse":            "LadoRuleDetailResponse",
	"ControllersLadoImpactProjectResponse":         "LadoImpactProjectResponse",
	"ControllersLadoImpactTaskResponse":            "LadoImpactTaskResponse",
	"ControllersLadoRuleImpactResponse":            "LadoRuleImpactResponse",
	"ControllersLadoRuleChangeResponse":            "LadoRuleChangeResponse",
	"ControllersCreateLadoRuleRequest":             "CreateLadoRuleRequest",
	"ControllersUpdateLadoRuleRequest":             "UpdateLadoRuleRequest",
	"ControllersSetLadoBindingRequest":             "SetLadoBindingRequest",
	"ControllersLadoEffectiveAgentResponse":        "LadoEffectiveAgentResponse",
	"ControllersLadoRuleSourceResponse":            "LadoRuleSourceResponse",
	"ControllersLadoEffectiveRuleResponse":         "LadoEffectiveRuleResponse",
	"ControllersLadoAORuleResponse":                "LadoAORuleResponse",
	"ControllersLadoCapabilityResponse":            "LadoCapabilityResponse",
	"ControllersLadoPolicyProblemResponse":         "LadoPolicyProblemResponse",
	"ControllersLadoApprovedRulesResponse":         "LadoApprovedRulesResponse",
	"ControllersLadoEffectiveResponse":             "LadoEffectiveResponse",
	"ControllersListLadoQueueQuery":                "ListLadoQueueQuery",
	"ControllersLadoQueueItemResponse":             "LadoQueueItemResponse",
	"ControllersLadoQueueResponse":                 "LadoQueueResponse",
	"ControllersLadoTaskQueueResponse":             "LadoTaskQueueResponse",
	"ControllersLadoTaskPartsResponse":             "LadoTaskPartsResponse",
	"ControllersLadoTaskPartResponse":              "LadoTaskPartResponse",
	"ControllersLadoPartReviewIDParam":             "LadoPartReviewIDParam",
	"ControllersSubmitLadoPartReviewRequest":       "SubmitLadoPartReviewRequest",
	"ControllersLadoPartReviewResponse":            "LadoPartReviewResponse",
	"ControllersLadoTaskPartRepoResponse":          "LadoTaskPartRepoResponse",
	"ControllersLadoPartRunRepoResponse":           "LadoPartRunRepoResponse",
	"ControllersLadoTaskPartsSummaryResponse":      "LadoTaskPartsSummaryResponse",
	"ControllersLadoTimingsQuery":                  "LadoTimingsQuery",
	"ControllersCreateLadoRelayRequest":            "CreateLadoRelayRequest",
	"ControllersLadoRelayResponse":                 "LadoRelayResponse",
	"ControllersLadoRelayListResponse":             "LadoRelayListResponse",
	"ControllersCheckLadoIssueWriteRequest":        "CheckLadoIssueWriteRequest",
	"ControllersLadoIssueWriteCheckResponse":       "LadoIssueWriteCheckResponse",
	"ControllersLadoTimingPointResponse":           "LadoTimingPointResponse",
	"ControllersLadoTaskTimelineResponse":          "LadoTaskTimelineResponse",
	"ControllersLadoSessionMetricsResponse":        "LadoSessionMetricsResponse",
	"ControllersLadoTaskTimingsResponse":           "LadoTaskTimingsResponse",
	"ControllersLadoTimingGapResponse":             "LadoTimingGapResponse",
	"ControllersLadoInvestigationSummaryResponse":  "LadoInvestigationSummaryResponse",
	"ControllersLadoTimingsSummaryResponse":        "LadoTimingsSummaryResponse",
	"ControllersLadoUsageTotalsResponse":           "LadoUsageTotalsResponse",
	"ControllersLadoSessionUsageResponse":          "LadoSessionUsageResponse",
	"ControllersLadoTaskUsageSummaryResponse":      "LadoTaskUsageSummaryResponse",
	"ControllersLadoTaskUsageResponse":             "LadoTaskUsageResponse",
	"ControllersLadoProjectUsageResponse":          "LadoProjectUsageResponse",
	"ControllersLadoWatchSettingsValues":           "LadoWatchSettingsValues",
	"ControllersLadoWatchSettingsResolved":         "LadoWatchSettingsResolved",
	"ControllersLadoWatchSettingsResponse":         "LadoWatchSettingsResponse",
	"ControllersUpdateLadoWatchSettingsRequest":    "UpdateLadoWatchSettingsRequest",
	"ControllersLadoAlertIDParam":                  "LadoAlertIDParam",
	"ControllersListLadoAlertsQuery":               "ListLadoAlertsQuery",
	"ControllersLadoAlertResponse":                 "LadoAlertResponse",
	"ControllersLadoAlertListResponse":             "LadoAlertListResponse",
	"ControllersLadoUnseenAlertCountResponse":      "LadoUnseenAlertCountResponse",
	"ControllersLadoUnseenAlertCountsResponse":     "LadoUnseenAlertCountsResponse",
	"ControllersLadoCompactWarningResponse":        "LadoCompactWarningResponse",
	"ControllersLadoPlanPartResponse":              "LadoPlanPartResponse",
	"ControllersLadoPlanPartWarningResponse":       "LadoPlanPartWarningResponse",
	"ControllersLadoExecutionPRResponse":           "LadoExecutionPRResponse",
	"ControllersLadoExecutionResolveResponse":      "LadoExecutionResolveResponse",
	"ControllersLadoExecutionTrackedPRResponse":    "LadoExecutionTrackedPRResponse",
	"ControllersLadoTrackedPRVerificationResponse": "LadoTrackedPRVerificationResponse",
	"ControllersLadoTrackedPRIntegrationResponse":  "LadoTrackedPRIntegrationResponse",
	"ControllersLadoTaskExecutionResponse":         "LadoTaskExecutionResponse",
	"ControllersLadoSessionIDParam":                "LadoSessionIDParam",
	"ControllersLadoExecutionTaskResponse":         "LadoExecutionTaskResponse",
	"ControllersLadoExecutionPlanResponse":         "LadoExecutionPlanResponse",
	"ControllersLadoExecutionRuleResponse":         "LadoExecutionRuleResponse",
	"ControllersLadoExecutionSnapshotResponse":     "LadoExecutionSnapshotResponse",
	"ControllersLadoExecutionBaseResponse":         "LadoExecutionBaseResponse",
	"ControllersLadoExecutionResponse":             "LadoExecutionResponse",
	"ControllersLadoDispatchSettingsResponse":      "LadoDispatchSettingsResponse",
	"ControllersLadoClaudeChromeSettingsResponse":  "LadoClaudeChromeSettingsResponse",
	"ControllersUpdateLadoClaudeChromeRequest":     "UpdateLadoClaudeChromeRequest",
	"ControllersLadoSessionClaudeChromeResponse":   "LadoSessionClaudeChromeResponse",
	"ControllersLadoKnowledgeSlugParam":            "LadoKnowledgeSlugParam",
	"ControllersLadoKnowledgeNoteResponse":         "LadoKnowledgeNoteResponse",
	"ControllersLadoKnowledgeOwnerResponse":        "LadoKnowledgeOwnerResponse",
	"ControllersLadoKnowledgeImportableResponse":   "LadoKnowledgeImportableResponse",
	"ControllersLadoKnowledgeResponse":             "LadoKnowledgeResponse",
	"ControllersWriteLadoKnowledgeNoteRequest":     "WriteLadoKnowledgeNoteRequest",
	"ControllersImportLadoKnowledgeRequest":        "ImportLadoKnowledgeRequest",
	"ControllersLadoKnowledgeImportSkipResponse":   "LadoKnowledgeImportSkipResponse",
	"ControllersLadoKnowledgeImportResponse":       "LadoKnowledgeImportResponse",
	"ControllersUpdateLadoDispatchSettingsRequest": "UpdateLadoDispatchSettingsRequest",
	"ControllersLadoSetupItemIDParam":              "LadoSetupItemIDParam",
	"ControllersLadoSetupAdoptionIDParam":          "LadoSetupAdoptionIDParam",
	"ControllersLadoSetupAcceptanceIDParam":        "LadoSetupAcceptanceIDParam",
	"ControllersLadoSetupScopeQuery":               "LadoSetupScopeQuery",
	"ControllersLadoSetupDryRunQuery":              "LadoSetupDryRunQuery",
	"ControllersLadoSetupEntryResponse":            "LadoSetupEntryResponse",
	"ControllersLadoSetupRootResponse":             "LadoSetupRootResponse",
	"ControllersLadoSetupProjectScanResponse":      "LadoSetupProjectScanResponse",
	"ControllersLadoSetupDriftResponse":            "LadoSetupDriftResponse",
	"ControllersLadoSetupAdoptionResponse":         "LadoSetupAdoptionResponse",
	"ControllersLadoSetupItemStateResponse":        "LadoSetupItemStateResponse",
	"ControllersLadoSetupInventoryResponse":        "LadoSetupInventoryResponse",
	"ControllersLadoSetupItemListResponse":         "LadoSetupItemListResponse",
	"ControllersLadoSetupConflictResponse":         "LadoSetupConflictResponse",
	"ControllersLadoSetupConflictListResponse":     "LadoSetupConflictListResponse",
	"ControllersLadoSetupAdoptEntryRequest":        "LadoSetupAdoptEntryRequest",
	"ControllersAdoptLadoSetupRequest":             "AdoptLadoSetupRequest",
	"ControllersLadoSetupPreviewEntryResponse":     "LadoSetupPreviewEntryResponse",
	"ControllersLadoSetupHookRewriteResponse":      "LadoSetupHookRewriteResponse",
	"ControllersLadoSetupRunningSessionResponse":   "LadoSetupRunningSessionResponse",
	"ControllersLadoSetupRunningProcessResponse":   "LadoSetupRunningProcessResponse",
	"ControllersLadoSetupPreconditionsResponse":    "LadoSetupPreconditionsResponse",
	"ControllersLadoSetupAdoptionPreviewResponse":  "LadoSetupAdoptionPreviewResponse",
	"ControllersLadoSetupAdoptedItemResponse":      "LadoSetupAdoptedItemResponse",
	"ControllersLadoSetupVerifyCheckResponse":      "LadoSetupVerifyCheckResponse",
	"ControllersLadoSetupAdoptResponse":            "LadoSetupAdoptResponse",
	"ControllersLadoSetupBackupEntryResponse":      "LadoSetupBackupEntryResponse",
	"ControllersLadoSetupRestoredEntryResponse":    "LadoSetupRestoredEntryResponse",
	"ControllersLadoSetupRestoreReportResponse":    "LadoSetupRestoreReportResponse",
	"ControllersLadoSetupAdoptionDetailResponse":   "LadoSetupAdoptionDetailResponse",
	"ControllersLadoSetupRestoreResponse":          "LadoSetupRestoreResponse",
	"ControllersLadoSetupItemResponse":             "LadoSetupItemResponse",
	"ControllersLadoSetupItemVersionResponse":      "LadoSetupItemVersionResponse",
	"ControllersLadoSetupTreeFileResponse":         "LadoSetupTreeFileResponse",
	"ControllersLadoSetupContentResponse":          "LadoSetupContentResponse",
	"ControllersLadoSetupVersionDetailResponse":    "LadoSetupVersionDetailResponse",
	"ControllersLadoSetupItemDetailResponse":       "LadoSetupItemDetailResponse",
	"ControllersCreateLadoSetupItemRequest":        "CreateLadoSetupItemRequest",
	"ControllersUpdateLadoSetupItemRequest":        "UpdateLadoSetupItemRequest",
	"ControllersSetLadoSetupBindingRequest":        "SetLadoSetupBindingRequest",
	"ControllersResolveLadoSetupDriftRequest":      "ResolveLadoSetupDriftRequest",
	"ControllersAcceptLadoSetupConflictRequest":    "AcceptLadoSetupConflictRequest",
	"ControllersLadoSetupBindingResponse":          "LadoSetupBindingResponse",
	"ControllersLadoSetupAcceptanceResponse":       "LadoSetupAcceptanceResponse",
	"ControllersLadoSetupChangeResponse":           "LadoSetupChangeResponse",
	"ControllersLadoSetupAcceptedConflictResponse": "LadoSetupAcceptedConflictResponse",
	"ControllersLadoEffectiveSetupResponse":        "LadoEffectiveSetupResponse",
	"ControllersLadoSnapshotSetupItemResponse":     "LadoSnapshotSetupItemResponse",
	"ControllersLadoExecutionSetupItemResponse":    "LadoExecutionSetupItemResponse",
	"ControllersLadoCheckCommandBody":              "LadoCheckCommandBody",
	"ControllersLadoOrchestratorAutoClearBody":     "LadoOrchestratorAutoClearBody",
	"ControllersLadoBrowserRolesBody":              "LadoBrowserRolesBody",
	"ControllersLadoRulePaths":                     "LadoRulePaths",
	"ControllersLadoRuleOperationRequest":          "LadoRuleOperationRequest",
	"ControllersLadoRuleObservationResponse":       "LadoRuleObservationResponse",
	"ControllersLadoRuleObservationsResponse":      "LadoRuleObservationsResponse",
	"ControllersLadoCheckRunLogParams":             "LadoCheckRunLogParams",
	"ControllersLadoProjectProtectionQuery":        "LadoProjectProtectionQuery",
	"ControllersLadoVerifyCheckResponse":           "LadoVerifyCheckResponse",
	"ControllersLadoVerifyCommandRunResponse":      "LadoVerifyCommandRunResponse",
	"ControllersLadoVerifyCommitResponse":          "LadoVerifyCommitResponse",
	"ControllersLadoVerifyTextResponse":            "LadoVerifyTextResponse",
	"ControllersLadoVerifyCommitUpstreamResponse":  "LadoVerifyCommitUpstreamResponse",
	"ControllersLadoReflogEntryResponse":           "LadoReflogEntryResponse",
	"ControllersLadoEvidenceRefResponse":           "LadoEvidenceRefResponse",
	"ControllersLadoEvidenceCriterionResponse":     "LadoEvidenceCriterionResponse",
	"ControllersLadoVerifyItemDetailsResponse":     "LadoVerifyItemDetailsResponse",
	"ControllersLadoVerifyPartReviewResponse":      "LadoVerifyPartReviewResponse",
	"ControllersLadoVerifyItemResponse":            "LadoVerifyItemResponse",
	"ControllersLadoVerificationResponse":          "LadoVerificationResponse",
	"ControllersLadoIntegrationApprovalResponse":   "LadoIntegrationApprovalResponse",
	"ControllersApproveLadoIntegrationRequest":     "ApproveLadoIntegrationRequest",
	"ControllersLadoIntegrationApproveResponse":    "LadoIntegrationApproveResponse",
	"ControllersApproveLadoIntegrationPR":          "ApproveLadoIntegrationPR",
	"ControllersLadoIntegrationApprovePRResponse":  "LadoIntegrationApprovePRResponse",
	"ControllersLadoIntegrationStatusQuery":        "LadoIntegrationStatusQuery",
	"ControllersLadoRunChecksResponse":             "LadoRunChecksResponse",
	"ControllersLadoBranchProtectionResponse":      "LadoBranchProtectionResponse",
	"ControllersLadoProjectProtectionResponse":     "LadoProjectProtectionResponse",

	// Run evidence and the project's verify skill (issue #123).
	"ControllersLadoRunEvidenceResponse":            "LadoRunEvidenceResponse",
	"ControllersLadoRunArtifactResponse":            "LadoRunArtifactResponse",
	"ControllersLadoProjectVerifySkillResponse":     "LadoProjectVerifySkillResponse",
	"ControllersLadoProjectVerifySkillRepoResponse": "LadoProjectVerifySkillRepoResponse",

	// The production log watch (issue #87).
	"ControllersLadoLogSourceIDParam":                "LadoLogSourceIDParam",
	"ControllersLadoLogFingerprintIDParam":           "LadoLogFingerprintIDParam",
	"ControllersLadoLogTLSStoredResponse":            "LadoLogTLSStoredResponse",
	"ControllersLadoLogSourceStatusResponse":         "LadoLogSourceStatusResponse",
	"ControllersLadoLogTargetStatusResponse":         "LadoLogTargetStatusResponse",
	"ControllersLadoLogTargetResponse":               "LadoLogTargetResponse",
	"ControllersLadoLogSourceResponse":               "LadoLogSourceResponse",
	"ControllersLadoLogWatchResponse":                "LadoLogWatchResponse",
	"ControllersUpdateLadoLogTargetRequest":          "UpdateLadoLogTargetRequest",
	"ControllersUpdateLadoLogSourceRequest":          "UpdateLadoLogSourceRequest",
	"ControllersUpdateLadoLogWatchRequest":           "UpdateLadoLogWatchRequest",
	"ControllersImportLadoLogTLSRequest":             "ImportLadoLogTLSRequest",
	"ControllersCheckLadoLogSourceRequest":           "CheckLadoLogSourceRequest",
	"ControllersLadoLogInstanceResponse":             "LadoLogInstanceResponse",
	"ControllersLadoLogWatchCheckResponse":           "LadoLogWatchCheckResponse",
	"ControllersLadoLogCIHostResponse":               "LadoLogCIHostResponse",
	"ControllersLadoLogCIFileResponse":               "LadoLogCIFileResponse",
	"ControllersLadoLogCIImportResponse":             "LadoLogCIImportResponse",
	"ControllersLadoLogInstanceCountResponse":        "LadoLogInstanceCountResponse",
	"ControllersLadoLogFingerprintResponse":          "LadoLogFingerprintResponse",
	"ControllersLadoLogIncidentListResponse":         "LadoLogIncidentListResponse",
	"ControllersSetLadoLogFingerprintIgnoredRequest": "SetLadoLogFingerprintIgnoredRequest",

	// The account usage limits (issue #92).
	"ControllersLadoAccountKeyParam":             "LadoAccountKeyParam",
	"ControllersLadoAccountLimitResponse":        "LadoAccountLimitResponse",
	"ControllersLadoAccountLimitListResponse":    "LadoAccountLimitListResponse",
	"ControllersReleaseLadoAccountLimitRequest":  "ReleaseLadoAccountLimitRequest",
	"ControllersReleaseLadoAccountLimitResponse": "ReleaseLadoAccountLimitResponse",

	// The production database changes tied to the integration approval
	// (issue #97).
	"ControllersLadoDBChangeFileParams":            "LadoDBChangeFileParams",
	"ControllersLadoDBChangeRepoSettingsResponse":  "LadoDBChangeRepoSettingsResponse",
	"ControllersLadoDBChangeSettingsResponse":      "LadoDBChangeSettingsResponse",
	"ControllersLadoDBChangeSecretsRequest":        "LadoDBChangeSecretsRequest",
	"ControllersUpdateLadoDBChangeSettingsRequest": "UpdateLadoDBChangeSettingsRequest",
	"ControllersLadoDBChangeSummaryResponse":       "LadoDBChangeSummaryResponse",
	"ControllersLadoDBChangeSummaryListResponse":   "LadoDBChangeSummaryListResponse",
	"ControllersLadoDBChangeFileRefBody":           "LadoDBChangeFileRefBody",
	"ControllersLadoDBChangeModifiedResponse":      "LadoDBChangeModifiedResponse",
	"ControllersLadoDBChangeFileResponse":          "LadoDBChangeFileResponse",
	"ControllersLadoDBChangeRunResponse":           "LadoDBChangeRunResponse",
	"ControllersLadoDBChangePRResponse":            "LadoDBChangePRResponse",
	"ControllersLadoDBChangeExecutionResponse":     "LadoDBChangeExecutionResponse",
	"ControllersLadoDBChangeFileContentResponse":   "LadoDBChangeFileContentResponse",
	"ControllersApplyLadoDBChangesRequest":         "ApplyLadoDBChangesRequest",

	// The model and effort of each stage's workers (issue #103).
	"ControllersLadoStageAgentResponse":              "LadoStageAgentResponse",
	"ControllersLadoStageAgentsByStage":              "LadoStageAgentsByStage",
	"ControllersLadoStageAgentsResponse":             "LadoStageAgentsResponse",
	"ControllersUpdateLadoStageAgentsRequest":        "UpdateLadoStageAgentsRequest",
	"ControllersLadoStageResolvedResponse":           "LadoStageResolvedResponse",
	"ControllersLadoProjectStageAgentResponse":       "LadoProjectStageAgentResponse",
	"ControllersLadoProjectStageAgentsResponse":      "LadoProjectStageAgentsResponse",
	"ControllersLadoEffectiveStagesResponse":         "LadoEffectiveStagesResponse",
	"ControllersLadoSnapshotStageAgentResponse":      "LadoSnapshotStageAgentResponse",
	"ControllersLadoExecutionSnapshotStagesResponse": "LadoExecutionSnapshotStagesResponse",

	// The chat retention (issue #110).
	"ControllersLadoChatRetentionResponse":         "LadoChatRetentionResponse",
	"ControllersLadoChatRetentionDatabaseResponse": "LadoChatRetentionDatabaseResponse",
	"ControllersLadoChatRetentionCompactResponse":  "LadoChatRetentionCompactResponse",
	"ControllersLadoChatRetentionJobResponse":      "LadoChatRetentionJobResponse",
	"ControllersLadoChatRetentionEstimateResponse": "LadoChatRetentionEstimateResponse",
	"ControllersLadoChatRetentionRunResponse":      "LadoChatRetentionRunResponse",
	"ControllersUpdateLadoChatRetentionRequest":    "UpdateLadoChatRetentionRequest",
	"ControllersConfirmLadoChatRetentionRequest":   "ConfirmLadoChatRetentionRequest",

	// The upstream sync (issue #136).
	"ControllersLadoUpstreamSyncResponse":      "LadoUpstreamSyncResponse",
	"ControllersLadoUpstreamCheckResponse":     "LadoUpstreamCheckResponse",
	"ControllersUpdateLadoUpstreamSyncRequest": "UpdateLadoUpstreamSyncRequest",

	// The workspace asset folder list (issues #22, #137).
	"ControllersLadoWorkspaceAssetsResponse":      "LadoWorkspaceAssetsResponse",
	"ControllersLadoWorkspaceAssetFolderResponse": "LadoWorkspaceAssetFolderResponse",

	// Repository harness splits (issue #119).
	"ControllersLadoSetupRepoSplitIDParam":             "LadoSetupRepoSplitIDParam",
	"ControllersLadoSetupRepoSplitEntryResponse":       "LadoSetupRepoSplitEntryResponse",
	"ControllersLadoSetupRepoSplitViewEntryResponse":   "LadoSetupRepoSplitViewEntryResponse",
	"ControllersLadoSetupRepoSplitResponse":            "LadoSetupRepoSplitResponse",
	"ControllersLadoSetupRepoSplitPreviewResponse":     "LadoSetupRepoSplitPreviewResponse",
	"ControllersLadoSetupRepoSplitChoiceRequest":       "LadoSetupRepoSplitChoiceRequest",
	"ControllersSplitLadoSetupRepoRequest":             "SplitLadoSetupRepoRequest",
	"ControllersLadoSetupRepoSplitInstructionResponse": "LadoSetupRepoSplitInstructionResponse",
	"ControllersLadoSetupRepoSplitConnectorResponse":   "LadoSetupRepoSplitConnectorResponse",
	"ControllersLadoSetupRepoSplitKeyEditResponse":     "LadoSetupRepoSplitKeyEditResponse",
	"ControllersLadoSetupRepoSplitWarningResponse":     "LadoSetupRepoSplitWarningResponse",
	"ControllersLadoSetupRepoSplitConflictResponse":    "LadoSetupRepoSplitConflictResponse",
	"ControllersLadoSetupRepoSplitApproveResponse":     "LadoSetupRepoSplitApproveResponse",
	"ControllersRevertLadoSetupRepoSplitRequest":       "RevertLadoSetupRepoSplitRequest",
	"ControllersLadoSetupRepoSplitRevertEntryResponse": "LadoSetupRepoSplitRevertEntryResponse",
	"ControllersLadoSetupRepoSplitRevertResponse":      "LadoSetupRepoSplitRevertResponse",
	"ControllersLadoSetupRepoSplitDiscardResponse":     "LadoSetupRepoSplitDiscardResponse",

	// The Claude in Chrome native host diagnosis (issue #185).
	"ControllersLadoClaudeChromeNativeHostsResponse": "LadoClaudeChromeNativeHostsResponse",
	"ControllersLadoClaudeChromeNativeHostResponse":  "LadoClaudeChromeNativeHostResponse",
}

func ladoOperations() []operation {
	projectID := []any{controllers.LadoProjectIDParam{}}
	taskID := []any{controllers.LadoTaskIDParam{}}
	revisionID := []any{controllers.LadoPlanIDParam{}}
	credentialHost := []any{controllers.LadoCredentialHostParam{}}
	ruleID := []any{controllers.LadoRuleIDParam{}}
	return append([]operation{
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/settings", id: "getLadoProjectSettings", tag: "lado",
			summary:    "Get a project's LADO settings",
			pathParams: projectID,
			resps: []respUnit{
				{http.StatusOK, controllers.LadoProjectSettingsResponse{}},
				{http.StatusNotFound, envelope.APIError{}},
				{http.StatusInternalServerError, envelope.APIError{}},
				{http.StatusNotImplemented, envelope.APIError{}},
			},
		},
		{
			method: http.MethodPut, path: "/api/v1/lado/projects/{projectId}/settings", id: "updateLadoProjectSettings", tag: "lado",
			summary:    "Change a project's LADO mode, its cap on running executions or its check commands and their time limit; turning LADO mode off and changing the check commands need a human-presence proof",
			pathParams: []any{controllers.LadoProjectIDParam{}, controllers.LadoPresenceHeaderParam{}},
			reqBody:    controllers.UpdateLadoProjectSettingsRequest{},
			resps: []respUnit{
				{http.StatusOK, controllers.LadoProjectSettingsResponse{}},
				{http.StatusBadRequest, envelope.APIError{}},
				{http.StatusForbidden, envelope.APIError{}},
				{http.StatusNotFound, envelope.APIError{}},
				{http.StatusConflict, envelope.APIError{}},
				{http.StatusInternalServerError, envelope.APIError{}},
				{http.StatusNotImplemented, envelope.APIError{}},
			},
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/issues", id: "listLadoProjectIssues", tag: "lado",
			summary:    "List the open issues without a task in each of a project's repositories",
			pathParams: projectID,
			resps:      ladoResps(http.StatusOK, controllers.LadoProjectIssuesResponse{}, http.StatusNotFound, http.StatusConflict, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/repositories", id: "listLadoProjectRepositories", tag: "lado",
			summary:    "List the repositories a project's issues can live in",
			pathParams: projectID,
			resps:      ladoResps(http.StatusOK, controllers.LadoProjectRepositoriesResponse{}, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/connections/check", id: "checkLadoConnection", tag: "lado",
			summary: "Check a repository token, repository access and SSH; writes nothing",
			reqBody: controllers.CheckLadoConnectionRequest{},
			resps:   ladoResps(http.StatusOK, controllers.LadoConnectionCheckResponse{}, http.StatusBadRequest),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/connections", id: "createLadoConnection", tag: "lado",
			summary: "Store the host token, then link or clone the project",
			reqBody: controllers.CreateLadoConnectionRequest{},
			resps:   ladoResps(http.StatusOK, controllers.LadoConnectionResponse{}, http.StatusBadRequest, http.StatusConflict),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/credentials", id: "listLadoCredentials", tag: "lado",
			summary: "List the hosts with a stored token; no response carries a token",
			resps:   ladoResps(http.StatusOK, controllers.LadoCredentialListResponse{}),
		},
		{
			method: http.MethodPut, path: "/api/v1/lado/credentials/{host}", id: "storeLadoCredential", tag: "lado",
			summary:    "Check a host token with the host, then store it",
			pathParams: credentialHost,
			reqBody:    controllers.StoreLadoCredentialRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoCredentialResponse{}, http.StatusBadRequest, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodDelete, path: "/api/v1/lado/credentials/{host}", id: "deleteLadoCredential", tag: "lado",
			summary:    "Delete a host's stored token",
			pathParams: credentialHost,
			resps:      ladoResps(http.StatusNoContent, nil, http.StatusBadRequest),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/tasks", id: "listLadoTasks", tag: "lado",
			summary:    "List a project's tasks",
			pathParams: []any{controllers.ListLadoTasksQuery{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoTaskListResponse{}, http.StatusBadRequest, http.StatusNotFound),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/tasks", id: "createLadoTask", tag: "lado",
			summary: "Create an issue on the project's repository, then its task",
			reqBody: controllers.CreateLadoTaskRequest{},
			resps:   ladoResps(http.StatusCreated, controllers.LadoTaskResponse{}, http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/tasks/imports", id: "importLadoTasks", tag: "lado",
			summary: "Import open issues as tasks; writes nothing to the tracker",
			reqBody: controllers.ImportLadoTasksRequest{},
			resps:   ladoResps(http.StatusOK, controllers.ImportLadoTasksResponse{}, http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/tasks/{taskId}", id: "getLadoTask", tag: "lado",
			summary:    "Get the task view: the task, its issue and comments read again, and its plan history",
			pathParams: taskID,
			resps:      ladoResps(http.StatusOK, controllers.LadoTaskViewResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodPatch, path: "/api/v1/lado/tasks/{taskId}", id: "updateLadoTask", tag: "lado",
			summary:    "Change a task's agent or model",
			pathParams: taskID,
			reqBody:    controllers.UpdateLadoTaskRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoTaskResponse{}, http.StatusBadRequest, http.StatusNotFound),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/tasks/{taskId}/cancel", id: "cancelLadoTask", tag: "lado",
			summary:    "Cancel a task; the issue is never closed or edited",
			pathParams: taskID,
			resps:      ladoResps(http.StatusOK, controllers.LadoTaskResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/tasks/{taskId}/plan-requests", id: "requestLadoPlan", tag: "lado",
			summary:    "Pin the issue with its trusted comments and ask a plan worker for a plan or a changed plan",
			pathParams: taskID,
			reqBody:    controllers.CreateLadoPlanRequestRequest{},
			resps:      ladoResps(http.StatusCreated, controllers.LadoPlanRequestResponse{}, http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/tasks/{taskId}/plans", id: "listLadoPlans", tag: "lado",
			summary:    "List a task's plan requests, revisions and approvals",
			pathParams: taskID,
			resps:      ladoResps(http.StatusOK, controllers.LadoPlanHistoryResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/plans/{revisionId}", id: "getLadoPlan", tag: "lado",
			summary:    "Get a plan revision with its pinned content",
			pathParams: revisionID,
			resps:      ladoResps(http.StatusOK, controllers.LadoPlanResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/plans/{revisionId}/approve", id: "approveLadoPlan", tag: "lado",
			summary:    "Approve one exact plan revision; needs a human-presence proof from the AO desktop app",
			pathParams: []any{controllers.LadoPlanIDParam{}, controllers.LadoPresenceHeaderParam{}},
			reqBody:    controllers.ApproveLadoPlanRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoPlanApprovalResponse{}, http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/plan-requests/{requestId}/submit", id: "submitLadoPlan", tag: "lado",
			summary:    "Submit a plan worker's draft or final plan; only the request's designer session may",
			pathParams: []any{controllers.LadoPlanRequestIDParam{}},
			reqBody:    controllers.SubmitLadoPlanRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoPlanRequestResponse{}, http.StatusBadRequest, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/plan-requests/{requestId}/critique", id: "submitLadoPlanCritique", tag: "lado",
			summary:    "Submit a critic's findings on a plan worker's draft; only the request's running critic session may",
			pathParams: []any{controllers.LadoPlanRequestIDParam{}},
			reqBody:    controllers.SubmitLadoCritiqueRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoPlanCritiqueResponse{}, http.StatusBadRequest, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/rules", id: "listLadoRules", tag: "lado",
			summary:    "List the rules with their active versions and bindings",
			pathParams: []any{controllers.ListLadoRulesQuery{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoRuleListResponse{}, http.StatusBadRequest),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/rules", id: "createLadoRule", tag: "lado",
			summary: "Create a user rule, or show what creating it reaches with dryRun",
			reqBody: controllers.CreateLadoRuleRequest{},
			resps:   ladoResps(http.StatusOK, controllers.LadoRuleChangeResponse{}, http.StatusBadRequest, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/rules/{ruleId}", id: "getLadoRule", tag: "lado",
			summary:    "Get a rule with its versions",
			pathParams: ruleID,
			resps:      ladoResps(http.StatusOK, controllers.LadoRuleDetailResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodPatch, path: "/api/v1/lado/rules/{ruleId}", id: "updateLadoRule", tag: "lado",
			summary:    "Edit, archive or unarchive a rule, or show what the change reaches with dryRun; the permission ceiling's mode, the protected paths' globs and a rule's operating mode need a human-presence proof",
			pathParams: []any{controllers.LadoRuleIDParam{}, controllers.LadoPresenceHeaderParam{}},
			reqBody:    controllers.UpdateLadoRuleRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoRuleChangeResponse{}, http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodDelete, path: "/api/v1/lado/rules/{ruleId}", id: "deleteLadoRule", tag: "lado",
			summary:    "Delete a user rule no approval used",
			pathParams: ruleID,
			resps:      ladoResps(http.StatusNoContent, nil, http.StatusForbidden, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/rules/{ruleId}/observations", id: "listLadoRuleObservations", tag: "lado",
			summary:    "List the verdicts a rule in observe let through, newest first, with its run and head counts",
			pathParams: []any{controllers.LadoRuleIDParam{}, controllers.LadoRuleObservationsQuery{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoRuleObservationsResponse{}, http.StatusBadRequest, http.StatusNotFound),
		},
		{
			method: http.MethodPut, path: "/api/v1/lado/bindings", id: "setLadoBinding", tag: "lado",
			summary: "Turn a rule on or off at Global, or force it for a project or task, or show what that reaches with dryRun",
			reqBody: controllers.SetLadoBindingRequest{},
			resps:   ladoResps(http.StatusOK, controllers.LadoRuleChangeResponse{}, http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/effective", id: "getLadoEffective", tag: "lado",
			summary:    "Resolve the rules for a project, or for a task at its latest plan revision",
			pathParams: []any{controllers.LadoEffectiveQuery{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoEffectiveResponse{}, http.StatusBadRequest, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/queue", id: "listLadoQueue", tag: "lado",
			summary:    "List the approved plans waiting for the dispatcher, in the order it takes them",
			pathParams: []any{controllers.ListLadoQueueQuery{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoQueueResponse{}),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/tasks/{taskId}/parts", id: "getLadoTaskParts", tag: "lado",
			summary:    "Get the parts run of a task's newest approval: its integration branch and each part's progress",
			pathParams: []any{controllers.LadoTaskIDParam{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoTaskPartsResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/part-reviews/{reviewId}/submit", id: "submitLadoPartReview", tag: "lado",
			summary:    "Submit a part reviewer's verdict on its part's range; only the review's running reviewer session may, once",
			pathParams: []any{controllers.LadoPartReviewIDParam{}},
			reqBody:    controllers.SubmitLadoPartReviewRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoPartReviewResponse{}, http.StatusBadRequest, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/tasks/{taskId}/timings", id: "getLadoTaskTimings", tag: "lado",
			summary:    "Get how long a task's stages took, from intake to merge, and what each of its plan and execution sessions spent on investigation",
			pathParams: []any{controllers.LadoTaskIDParam{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoTaskTimingsResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/relays", id: "createLadoRelay", tag: "lado",
			summary: "Relay a developer's instruction from a LADO project's Chat orchestrator to a running execution worker of a task; LADO checks the caller, the task, the worker and that the evidence is a sentence the developer typed in the orchestrator's conversation, marks an instruction beyond that evidence or outside the approved plan, sends it as LADO and records the relay",
			reqBody: controllers.CreateLadoRelayRequest{},
			resps:   ladoResps(http.StatusCreated, controllers.LadoRelayResponse{}, http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/issue-write-checks", id: "checkLadoIssueWrite", tag: "lado",
			summary: "Ask whether a LADO orchestrator may comment on an issue or edit its title or body; LADO refuses, and records the refusal, when the issue belongs to a task of the session's LADO project with a plan revision or a plan request waiting for one, because the write would keep the plan from being approved",
			reqBody: controllers.CheckLadoIssueWriteRequest{},
			resps:   ladoResps(http.StatusOK, controllers.LadoIssueWriteCheckResponse{}, http.StatusBadRequest),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/tasks/{taskId}/relays", id: "listLadoTaskRelays", tag: "lado",
			summary:    "List the developer instructions LADO relayed to a task's workers, newest first",
			pathParams: []any{controllers.LadoTaskIDParam{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoRelayListResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/tasks/{taskId}/usage", id: "getLadoTaskUsage", tag: "lado",
			summary:    "Get what a task's sessions spent: the estimated cost at API prices, tokens, the subagents' share and the elapsed time together, and each plan and execution session's cost, tokens, context size and compactions",
			pathParams: []any{controllers.LadoTaskIDParam{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoTaskUsageResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/usage", id: "getLadoProjectUsage", tag: "lado",
			summary:    "Get the usage totals of each of a project's tasks that is not cancelled, for its board",
			pathParams: projectID,
			resps:      ladoResps(http.StatusOK, controllers.LadoProjectUsageResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/watch-settings", id: "getLadoWatchSettings", tag: "lado",
			summary: "Get the global worker watch settings: the compact window, the cost and compaction alert thresholds, the stall time and the wake messages",
			resps:   ladoResps(http.StatusOK, controllers.LadoWatchSettingsResponse{}),
		},
		{
			method: http.MethodPut, path: "/api/v1/lado/watch-settings", id: "updateLadoWatchSettings", tag: "lado",
			summary: "Replace the global worker watch settings; null follows the default, and a change applies from each session's next start",
			reqBody: controllers.UpdateLadoWatchSettingsRequest{},
			resps:   ladoResps(http.StatusOK, controllers.LadoWatchSettingsResponse{}, http.StatusBadRequest),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/watch-settings", id: "getLadoProjectWatchSettings", tag: "lado",
			summary:    "Get a project's worker watch settings over the global ones",
			pathParams: projectID,
			resps:      ladoResps(http.StatusOK, controllers.LadoWatchSettingsResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodPut, path: "/api/v1/lado/projects/{projectId}/watch-settings", id: "updateLadoProjectWatchSettings", tag: "lado",
			summary:    "Replace a project's worker watch settings; null follows the global value, and a change applies from each session's next start",
			pathParams: projectID,
			reqBody:    controllers.UpdateLadoWatchSettingsRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoWatchSettingsResponse{}, http.StatusBadRequest, http.StatusNotFound),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/alerts", id: "listLadoProjectAlerts", tag: "lado",
			summary:    "List a project's one-line worker watch alerts, newest first: cost and compaction thresholds, usage limits and stalls",
			pathParams: []any{controllers.LadoProjectIDParam{}, controllers.ListLadoAlertsQuery{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoAlertListResponse{}, http.StatusBadRequest, http.StatusNotFound),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/alerts/unseen-counts", id: "countLadoUnseenAlerts", tag: "lado",
			summary:    "Count each of a project's tasks' alerts nobody marked seen, over all of them, for the board's badges",
			pathParams: projectID,
			resps:      ladoResps(http.StatusOK, controllers.LadoUnseenAlertCountsResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/alerts/{alertId}/seen", id: "markLadoAlertSeen", tag: "lado",
			summary:    "Mark an alert seen; an alert seen before keeps its first time",
			pathParams: []any{controllers.LadoAlertIDParam{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoAlertResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/timings", id: "getLadoTimings", tag: "lado",
			summary:    "Get a project's timing baseline: its newest tasks' timings, the median and longest time between adjacent stages, and each session role's median investigation",
			pathParams: []any{controllers.LadoTimingsQuery{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoTimingsSummaryResponse{}, http.StatusBadRequest, http.StatusNotFound),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/executions/{sessionId}", id: "getLadoExecution", tag: "lado",
			summary:    "Get the execution a worker session runs: its task, plan, rule snapshot, base and run, and what LADO verified about its PR's current head",
			pathParams: []any{controllers.LadoSessionIDParam{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoExecutionResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/executions/{sessionId}/integration-approve", id: "approveLadoIntegration", tag: "lado",
			summary:    "Approve the integration of the heads of an execution's open PRs together with one human-presence proof, or preview it with dryRun; LADO then posts each lado/integration status and never merges, except a task whose approved heads have pre-merge production database SQL: LADO applies the SQL first, then posts the status and merges through AO's merge path (ADR 0013)",
			pathParams: []any{controllers.LadoSessionIDParam{}, controllers.LadoPresenceHeaderParam{}},
			reqBody:    controllers.ApproveLadoIntegrationRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoIntegrationApproveResponse{}, http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/executions/{sessionId}/integration-status", id: "repostLadoIntegrationStatus", tag: "lado",
			summary:    "Post the lado/integration status of an open PR's approved current head again, its attempts started over; needs no presence proof",
			pathParams: []any{controllers.LadoSessionIDParam{}, controllers.LadoIntegrationStatusQuery{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoIntegrationApprovalResponse{}, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/executions/{sessionId}/checks/run", id: "runLadoChecks", tag: "lado",
			summary:    "Run the project's check commands again on the current head of an execution's PR",
			pathParams: []any{controllers.LadoSessionIDParam{}},
			resps:      ladoResps(http.StatusAccepted, controllers.LadoRunChecksResponse{}, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/executions/{sessionId}/checks/{checkRunId}/log", id: "getLadoCheckLog", tag: "lado",
			summary:      "Get the end of a check command run's output, at most 1 MiB, as plain text",
			pathParams:   []any{controllers.LadoCheckRunLogParams{}},
			resps:        ladoResps(http.StatusOK, "", http.StatusNotFound, http.StatusServiceUnavailable),
			contentTypes: map[int]string{http.StatusOK: "text/plain"},
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/protection", id: "getLadoProjectProtection", tag: "lado",
			summary:    "Read the protection of the base branch of each of a project's repositories",
			pathParams: []any{controllers.LadoProjectIDParam{}, controllers.LadoProjectProtectionQuery{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoProjectProtectionResponse{}, http.StatusBadRequest, http.StatusNotFound),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/verify-skill", id: "getLadoProjectVerifySkill", tag: "lado",
			summary:    "Read whether the base branch of each of a project's repositories holds the verify skill; repositories without an origin on a supported host are left out",
			pathParams: []any{controllers.LadoProjectIDParam{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoProjectVerifySkillResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/dispatch-settings", id: "getLadoDispatchSettings", tag: "lado",
			summary: "Get the dispatch settings: the cap on running executions, their maximum run time and the memory hold",
			resps:   ladoResps(http.StatusOK, controllers.LadoDispatchSettingsResponse{}),
		},
		{
			method: http.MethodPut, path: "/api/v1/lado/dispatch-settings", id: "updateLadoDispatchSettings", tag: "lado",
			summary: "Replace the dispatch settings; needs no human-presence proof",
			reqBody: controllers.UpdateLadoDispatchSettingsRequest{},
			resps:   ladoResps(http.StatusOK, controllers.LadoDispatchSettingsResponse{}, http.StatusBadRequest),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/claude-chrome", id: "getLadoClaudeChrome", tag: "lado",
			summary: "Get which Claude Code Chat sessions start with Claude in Chrome",
			resps:   ladoResps(http.StatusOK, controllers.LadoClaudeChromeSettingsResponse{}),
		},
		{
			method: http.MethodPut, path: "/api/v1/lado/claude-chrome", id: "updateLadoClaudeChrome", tag: "lado",
			summary:    "Replace the Claude in Chrome setting; turning anything on needs a human-presence proof, and it applies from each session's next controller start",
			pathParams: []any{controllers.LadoPresenceHeaderParam{}},
			reqBody:    controllers.UpdateLadoClaudeChromeRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoClaudeChromeSettingsResponse{}, http.StatusBadRequest, http.StatusForbidden),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/claude-chrome/native-hosts", id: "getLadoClaudeChromeNativeHosts", tag: "lado",
			summary: "Read the browsers' Claude native host manifests: whether each leads to a file the browser can start, the LADO session home it points into, and whether a Claude Desktop host exists; the daemon never writes them",
			resps:   ladoResps(http.StatusOK, controllers.LadoClaudeChromeNativeHostsResponse{}),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/sessions/{sessionId}/claude-chrome", id: "getLadoSessionClaudeChrome", tag: "lado",
			summary:    "Get whether a session has Claude in Chrome: the value its running controller started with, or what its next start gets",
			pathParams: []any{controllers.SessionIDParam{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoSessionClaudeChromeResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/knowledge", id: "getLadoProjectKnowledge", tag: "lado",
			summary:    "Get a project's knowledge folder: its notes with their freshness against the base branch, whether the folder belongs to another repository, and the other knowledge folders it can import from",
			pathParams: projectID,
			resps:      ladoResps(http.StatusOK, controllers.LadoKnowledgeResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/projects/{projectId}/knowledge/imports", id: "importLadoProjectKnowledge", tag: "lado",
			summary:    "Copy notes into a project's knowledge from Claude Code's memory of a project path or from another knowledge folder; the source is only read and a slug the project has is skipped",
			pathParams: projectID,
			reqBody:    controllers.ImportLadoKnowledgeRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoKnowledgeImportResponse{}, http.StatusBadRequest, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/projects/{projectId}/knowledge/claim", id: "claimLadoProjectKnowledge", tag: "lado",
			summary:    "Make the project the owner of its knowledge folder when the folder came from another repository, and get the folder again",
			pathParams: projectID,
			resps:      ladoResps(http.StatusOK, controllers.LadoKnowledgeResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodPut, path: "/api/v1/lado/knowledge/notes/{slug}", id: "writeLadoKnowledgeNote", tag: "lado",
			summary:    "Write a knowledge note for a running session of a LADO mode project into that session's project; an update sends the revision it read as baseRevision",
			pathParams: []any{controllers.LadoKnowledgeSlugParam{}},
			reqBody:    controllers.WriteLadoKnowledgeNoteRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoKnowledgeNoteResponse{}, http.StatusBadRequest, http.StatusNotFound, http.StatusConflict),
		},
	}, slices.Concat(ladoSetupOperations(), ladoLogWatchOperations(), ladoAccountLimitOperations(), ladoDBChangeOperations(), ladoStageAgentOperations(), ladoChatRetentionOperations(), ladoKnowledgeGardenOperations(), ladoUpstreamSyncOperations(), ladoWorkspaceAssetOperations(), ladoAutomationOperations(), ladoAskOperations(), ladoRuleProposalOperations(), ladoBundleOperations(), ladoReviewMetricsOperations(), ladoCompletionOperations(), ladoSelfWatchOperations(), ladoRoutineOperations(), ladoSkillOperations(), ladoSkillProposalOperations(), ladoConnectorOperations(), ladoSendPermitOperations(), ladoFeaturesOperations())...)
}

// ladoSetupOperations are the local setup routes (step 7 plan §13). Routes
// that can need the desktop app's confirmation take X-LADO-Presence.
func ladoSetupOperations() []operation {
	itemID := []any{controllers.LadoSetupItemIDParam{}}
	itemIDPresence := []any{controllers.LadoSetupItemIDParam{}, controllers.LadoPresenceHeaderParam{}}
	adoptionID := []any{controllers.LadoSetupAdoptionIDParam{}}
	presence := []any{controllers.LadoPresenceHeaderParam{}}
	return []operation{
		{
			method: http.MethodGet, path: "/api/v1/lado/setup/inventory", id: "getLadoSetupInventory", tag: "lado",
			summary: "List the local Claude Code and Codex setup, the managed items, drift and adoptions, from the last scan",
			resps:   ladoResps(http.StatusOK, controllers.LadoSetupInventoryResponse{}),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/setup/scan", id: "scanLadoSetup", tag: "lado",
			summary: "Scan the local setup again and list it",
			resps:   ladoResps(http.StatusOK, controllers.LadoSetupInventoryResponse{}),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/setup/items", id: "listLadoSetupItems", tag: "lado",
			summary:    "List the managed setup items of both tools as they resolve at Global, for a project or for a task",
			pathParams: []any{controllers.LadoSetupScopeQuery{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoSetupItemListResponse{}, http.StatusBadRequest, http.StatusNotFound),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/setup/items", id: "createLadoSetupItem", tag: "lado",
			summary:    "Make a managed setup item, or show it with dryRun; an item that can run code or widen access needs a human-presence proof, and an OS LADO has not verified refuses",
			pathParams: presence,
			reqBody:    controllers.CreateLadoSetupItemRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoSetupChangeResponse{}, http.StatusBadRequest, http.StatusForbidden, http.StatusConflict, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/setup/items/{itemId}", id: "getLadoSetupItem", tag: "lado",
			summary:    "Get a managed setup item with the content of every version",
			pathParams: itemID,
			resps:      ladoResps(http.StatusOK, controllers.LadoSetupItemDetailResponse{}, http.StatusNotFound, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodPatch, path: "/api/v1/lado/setup/items/{itemId}", id: "updateLadoSetupItem", tag: "lado",
			summary:    "Edit a text item, or show the edit with dryRun; content that can run code or widen access needs a human-presence proof",
			pathParams: itemIDPresence,
			reqBody:    controllers.UpdateLadoSetupItemRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoSetupChangeResponse{}, http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodDelete, path: "/api/v1/lado/setup/items/{itemId}", id: "deleteLadoSetupItem", tag: "lado",
			summary:    "Delete a managed setup item, or show what it reaches with dryRun; its versions stay readable, and an item that can run code or widen access needs a human-presence proof",
			pathParams: []any{controllers.LadoSetupItemIDParam{}, controllers.LadoSetupDryRunQuery{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoSetupChangeResponse{}, http.StatusBadRequest, http.StatusNotFound, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/setup/items/{itemId}/drift", id: "resolveLadoSetupDrift", tag: "lado",
			summary:    "Keep a managed copy's drift as a new version or revert the copy; keeping code or wider access needs a human-presence proof",
			pathParams: itemIDPresence,
			reqBody:    controllers.ResolveLadoSetupDriftRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoSetupChangeResponse{}, http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodPut, path: "/api/v1/lado/setup/bindings", id: "setLadoSetupBinding", tag: "lado",
			summary:    "Turn a managed setup item on or off at Global, for a project or for a task; any binding of an item that can run code or widen access needs a human-presence proof",
			pathParams: presence,
			reqBody:    controllers.SetLadoSetupBindingRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoSetupChangeResponse{}, http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/setup/conflicts", id: "listLadoSetupConflicts", tag: "lado",
			summary:    "List the setup conflicts and their acceptances at Global, for a project or for a task",
			pathParams: []any{controllers.LadoSetupScopeQuery{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoSetupConflictListResponse{}, http.StatusBadRequest, http.StatusNotFound),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/setup/conflicts/acceptances", id: "acceptLadoSetupConflict", tag: "lado",
			summary: "Accept a setup conflict warning for an item's current content in a scope, or show it with dryRun",
			reqBody: controllers.AcceptLadoSetupConflictRequest{},
			resps:   ladoResps(http.StatusOK, controllers.LadoSetupChangeResponse{}, http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodDelete, path: "/api/v1/lado/setup/conflicts/acceptances/{acceptanceId}", id: "revokeLadoSetupConflictAcceptance", tag: "lado",
			summary:    "Revoke a setup conflict acceptance, or show it with dryRun",
			pathParams: []any{controllers.LadoSetupAcceptanceIDParam{}, controllers.LadoSetupDryRunQuery{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoSetupChangeResponse{}, http.StatusBadRequest, http.StatusNotFound, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/setup/adoptions", id: "adoptLadoSetup", tag: "lado",
			summary:    "Preview an adoption of local setup with dryRun, or adopt the previewed plan with a human-presence proof",
			pathParams: presence,
			reqBody:    controllers.AdoptLadoSetupRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoSetupAdoptResponse{}, http.StatusBadRequest, http.StatusForbidden, http.StatusConflict, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/setup/adoptions/{adoptionId}", id: "getLadoSetupAdoption", tag: "lado",
			summary:    "Get an adoption with its items, its backup and its restore's report",
			pathParams: adoptionID,
			resps:      ladoResps(http.StatusOK, controllers.LadoSetupAdoptionDetailResponse{}, http.StatusNotFound, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/setup/adoptions/{adoptionId}/restore", id: "restoreLadoSetupAdoption", tag: "lado",
			summary:    "Put back what an adoption removed; needs a human-presence proof from the AO desktop app",
			pathParams: []any{controllers.LadoSetupAdoptionIDParam{}, controllers.LadoPresenceHeaderParam{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoSetupRestoreResponse{}, http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/setup/repo-split", id: "previewLadoSetupRepoSplit", tag: "lado",
			summary:    "Classify a project's repository harness at the tip of its remote default branch: what stays in the repository, what moves to LADO and what needs a decision, with the project's splits (issue #119)",
			pathParams: []any{controllers.LadoProjectIDParam{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoSetupRepoSplitPreviewResponse{}, http.StatusBadRequest, http.StatusNotFound, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/projects/{projectId}/setup/repo-splits", id: "approveLadoSetupRepoSplit", tag: "lado",
			summary:    "Preview a repository harness split with dryRun, or approve the previewed plan with a human-presence proof: the split waits for its cleanup task's pull request to merge before LADO delivers what moved",
			pathParams: []any{controllers.LadoProjectIDParam{}, controllers.LadoPresenceHeaderParam{}},
			reqBody:    controllers.SplitLadoSetupRepoRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoSetupRepoSplitApproveResponse{}, http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/setup/repo-splits/{splitId}", id: "getLadoSetupRepoSplit", tag: "lado",
			summary:    "Get a repository harness split with its tasks, its entries and their moved content",
			pathParams: []any{controllers.LadoSetupRepoSplitIDParam{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoSetupRepoSplitResponse{}, http.StatusNotFound, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/setup/repo-splits/{splitId}/revert", id: "revertLadoSetupRepoSplit", tag: "lado",
			summary:    "Preview putting an active split back in the repository with dryRun, or start it with a human-presence proof: a revert task's pull request writes the entries back, and its merge removes what moved",
			pathParams: []any{controllers.LadoSetupRepoSplitIDParam{}, controllers.LadoPresenceHeaderParam{}},
			reqBody:    controllers.RevertLadoSetupRepoSplitRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoSetupRepoSplitRevertResponse{}, http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/setup/repo-splits/{splitId}/discard", id: "discardLadoSetupRepoSplit", tag: "lado",
			summary:    "Abandon a split still waiting for a cleanup task it never got; nothing was created, so it needs no confirmation",
			pathParams: []any{controllers.LadoSetupRepoSplitIDParam{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoSetupRepoSplitDiscardResponse{}, http.StatusNotFound, http.StatusConflict, http.StatusServiceUnavailable),
		},
	}
}

// ladoLogWatchOperations are the production log watch routes (issue #87).
// No response carries TLS material or its paths.
func ladoLogWatchOperations() []operation {
	projectID := []any{controllers.LadoProjectIDParam{}}
	sourceID := []any{controllers.LadoLogSourceIDParam{}}
	return []operation{
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/log-watch", id: "getLadoLogWatch", tag: "lado",
			summary:    "Get a project's production log watch settings, its Docker hosts and their targets, which TLS copies LADO keeps and how the daemon follows each source; the defaults when the project never saved any",
			pathParams: projectID,
			resps:      ladoResps(http.StatusOK, controllers.LadoLogWatchResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodPut, path: "/api/v1/lado/projects/{projectId}/log-watch", id: "updateLadoLogWatch", tag: "lado",
			summary:    "Replace a project's production log watch settings; endpoints are tcp://host:port only, a source or target left out is deleted with its read cursors, and LADO only reads from the Engine API",
			pathParams: projectID,
			reqBody:    controllers.UpdateLadoLogWatchRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoLogWatchResponse{}, http.StatusBadRequest, http.StatusNotFound),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/projects/{projectId}/log-watch/sources/{sourceId}/tls", id: "importLadoLogWatchTLS", tag: "lado",
			summary:    "Copy a log source's CA and, optionally, client certificate and key under ~/.ao after checking them; encrypted keys are refused and nothing returns their content or paths",
			pathParams: sourceID,
			reqBody:    controllers.ImportLadoLogTLSRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoLogWatchResponse{}, http.StatusBadRequest, http.StatusNotFound),
		},
		{
			method: http.MethodDelete, path: "/api/v1/lado/projects/{projectId}/log-watch/sources/{sourceId}/tls", id: "deleteLadoLogWatchTLS", tag: "lado",
			summary:    "Delete LADO's copies of a log source's TLS material",
			pathParams: sourceID,
			resps:      ladoResps(http.StatusOK, controllers.LadoLogWatchResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/projects/{projectId}/log-watch/check", id: "checkLadoLogWatch", tag: "lado",
			summary:    "Check a saved log source: its Engine and API versions and the running containers each target matches; a failed connection is ok false",
			pathParams: projectID,
			reqBody:    controllers.CheckLadoLogSourceRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoLogWatchCheckResponse{}, http.StatusBadRequest, http.StatusNotFound),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/projects/{projectId}/log-watch/import-ci", id: "importLadoLogWatchCI", tag: "lado",
			summary:    "Read the project's .gitlab-ci.yml files for Docker host and compose project candidates; saves nothing",
			pathParams: projectID,
			resps:      ladoResps(http.StatusOK, controllers.LadoLogCIImportResponse{}, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/log-watch/incidents", id: "listLadoLogWatchIncidents", tag: "lado",
			summary:    "List a project's log incident fingerprints with their counts per instance: every one of an open task and the newest 200 others",
			pathParams: projectID,
			resps:      ladoResps(http.StatusOK, controllers.LadoLogIncidentListResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/projects/{projectId}/log-watch/fingerprints/{fingerprintId}/ignore", id: "setLadoLogFingerprintIgnored", tag: "lado",
			summary:    "Ignore a log incident fingerprint, so it makes no issue, or stop ignoring it",
			pathParams: []any{controllers.LadoLogFingerprintIDParam{}},
			reqBody:    controllers.SetLadoLogFingerprintIgnoredRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoLogFingerprintResponse{}, http.StatusBadRequest, http.StatusNotFound),
		},
	}
}

// ladoAccountLimitOperations are the account usage limit routes (issue #92).
// No response carries the account's identity.
func ladoAccountLimitOperations() []operation {
	return []operation{
		{
			method: http.MethodGet, path: "/api/v1/lado/account-limits", id: "listLadoAccountLimits", tag: "lado",
			summary: "List the account usage limits LADO recorded, held or released; new workers on an account wait while its limit is active",
			resps:   ladoResps(http.StatusOK, controllers.LadoAccountLimitListResponse{}),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/account-limits/{accountKey}/release", id: "releaseLadoAccountLimit", tag: "lado",
			summary:    "Release an active account usage limit by hand, such as after logging in to another account; LADO records the reason in the audit log, tells the LADO projects' orchestrators, checks the account_limited waits again and resumes the workers the limit stopped",
			pathParams: []any{controllers.LadoAccountKeyParam{}},
			reqBody:    controllers.ReleaseLadoAccountLimitRequest{},
			resps:      ladoResps(http.StatusOK, controllers.ReleaseLadoAccountLimitResponse{}, http.StatusBadRequest, http.StatusNotFound, http.StatusConflict),
		},
	}
}

// ladoDBChangeOperations are the production database change routes (issue
// #97). No response carries a secret's value.
func ladoDBChangeOperations() []operation {
	projectID := []any{controllers.LadoProjectIDParam{}}
	sessionID := []any{controllers.LadoSessionIDParam{}}
	return []operation{
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/db-changes/settings", id: "getLadoDBChangeSettings", tag: "lado",
			summary:    "Get a project's production database change settings, one entry per repository (each child repository of a workspace), with the names of the secrets LADO stores and never their values",
			pathParams: projectID,
			resps:      ladoResps(http.StatusOK, controllers.LadoDBChangeSettingsResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodPut, path: "/api/v1/lado/projects/{projectId}/db-changes/settings", id: "updateLadoDBChangeSettings", tag: "lado",
			summary:    "Replace one repository's production database change settings with a human-presence proof; turning them on or changing the paths records the default branch's matching SQL files as applied, and secret values go to a file under ~/.ao only",
			pathParams: []any{controllers.LadoProjectIDParam{}, controllers.LadoPresenceHeaderParam{}},
			reqBody:    controllers.UpdateLadoDBChangeSettingsRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoDBChangeSettingsResponse{}, http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/db-changes", id: "listLadoProjectDBChanges", tag: "lado",
			summary:    "List a project's PRs whose production database SQL still needs something, for the board's badges: waiting, applying, failed, blocked before applying, merged outside LADO unapplied, or after-deploy SQL left",
			pathParams: projectID,
			resps:      ladoResps(http.StatusOK, controllers.LadoDBChangeSummaryListResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/executions/{sessionId}/db-changes", id: "getLadoExecutionDBChanges", tag: "lado",
			summary:    "Get an execution's production database changes per PR: each SQL file with its phase and how far it got, the applied files the head changes, and the runs",
			pathParams: sessionID,
			resps:      ladoResps(http.StatusOK, controllers.LadoDBChangeExecutionResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/executions/{sessionId}/db-changes/file", id: "getLadoDBChangeFile", tag: "lado",
			summary:    "Get a SQL file's content at a blob the execution's database changes list, at most 256 KiB",
			pathParams: []any{controllers.LadoDBChangeFileParams{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoDBChangeFileContentResponse{}, http.StatusBadRequest, http.StatusNotFound),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/executions/{sessionId}/db-changes/apply", id: "applyLadoDBChanges", tag: "lado",
			summary:    "Apply a PR head's SQL files of one phase with a human-presence proof: after-deploy SQL after the deploy, pre-merge SQL of a PR merged outside LADO, or a retry of a run that stopped; files applied already are skipped",
			pathParams: []any{controllers.LadoSessionIDParam{}, controllers.LadoPresenceHeaderParam{}},
			reqBody:    controllers.ApplyLadoDBChangesRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoDBChangeRunResponse{}, http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusConflict),
		},
	}
}

// ladoStageAgentOperations are the routes of the model and effort each
// stage's workers run with (issue #103). A PUT replaces its scope as a whole.
func ladoStageAgentOperations() []operation {
	return []operation{
		{
			method: http.MethodGet, path: "/api/v1/lado/stage-agents", id: "getLadoStageAgents", tag: "lado",
			summary: "Get the global model and effort of each LADO stage's workers (plan, critic, execution, integration, resolve); a stage without one follows the default",
			resps:   ladoResps(http.StatusOK, controllers.LadoStageAgentsResponse{}),
		},
		{
			method: http.MethodPut, path: "/api/v1/lado/stage-agents", id: "updateLadoStageAgents", tag: "lado",
			summary: "Replace the global stage models, each checked against its harness's machine-scope model catalog; a stage left out follows the default. Changing an execution, integration or resolve value sends every project's approved waiting task back for approval",
			reqBody: controllers.UpdateLadoStageAgentsRequest{},
			resps:   ladoResps(http.StatusOK, controllers.LadoStageAgentsResponse{}, http.StatusBadRequest, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/stage-agents", id: "getLadoProjectStageAgents", tag: "lado",
			summary:    "Get each LADO stage of a project: its harness, the project's and the global value, which applies, and what its workers run with and where it comes from",
			pathParams: []any{controllers.LadoProjectIDParam{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoProjectStageAgentsResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodPut, path: "/api/v1/lado/projects/{projectId}/stage-agents", id: "updateLadoProjectStageAgents", tag: "lado",
			summary:    "Replace a project's stage models, each on the harness the project's stage runs and checked against the project's model catalog; a stage left out follows the global value or the default. Changing an execution, integration or resolve value sends the project's approved waiting tasks back for approval",
			pathParams: []any{controllers.LadoProjectIDParam{}},
			reqBody:    controllers.UpdateLadoStageAgentsRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoProjectStageAgentsResponse{}, http.StatusBadRequest, http.StatusNotFound, http.StatusServiceUnavailable),
		},
	}
}

// ladoChatRetentionOperations are the chat retention routes (issue #110).
// Every route answers with the whole state.
func ladoChatRetentionOperations() []operation {
	state := controllers.LadoChatRetentionResponse{}
	return []operation{
		{
			method: http.MethodGet, path: "/api/v1/lado/chat-retention", id: "getLadoChatRetention", tag: "lado",
			summary: "Get how long raw provider events and activity output are kept, the database's size, the running job, the last count and the last results",
			resps:   ladoResps(http.StatusOK, state),
		},
		{
			method: http.MethodPut, path: "/api/v1/lado/chat-retention", id: "updateLadoChatRetention", tag: "lado",
			summary: "Change the automatic clean or the periods; turning it on, or shortening a period while it is on, needs confirm",
			reqBody: controllers.UpdateLadoChatRetentionRequest{},
			resps:   ladoResps(http.StatusOK, state, http.StatusBadRequest),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/chat-retention/count", id: "countLadoChatRetention", tag: "lado",
			summary: "Start counting what a clean would free; it writes nothing and ends after 10 minutes at the latest. 409 while a clean or count the developer started runs",
			resps:   ladoResps(http.StatusAccepted, state, http.StatusConflict, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/chat-retention/clean", id: "cleanLadoChatRetention", tag: "lado",
			summary: "Start a clean of what is older than the periods, with confirm: it deletes old raw provider events and empties old activity output for good. 409 while a clean or count the developer started runs",
			reqBody: controllers.ConfirmLadoChatRetentionRequest{},
			resps:   ladoResps(http.StatusAccepted, state, http.StatusBadRequest, http.StatusConflict, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/chat-retention/stop", id: "stopLadoChatRetention", tag: "lado",
			summary: "Stop the running clean or count; what it did stays. Nothing happens while none runs",
			resps:   ladoResps(http.StatusOK, state),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/chat-retention/compact", id: "requestLadoChatRetentionCompact", tag: "lado",
			summary: "Ask, with confirm, for the database file to be made smaller once when the daemon next starts; 409 when it holds too much data or the disk has too little free space",
			reqBody: controllers.ConfirmLadoChatRetentionRequest{},
			resps:   ladoResps(http.StatusOK, state, http.StatusBadRequest, http.StatusConflict),
		},
		{
			method: http.MethodDelete, path: "/api/v1/lado/chat-retention/compact", id: "cancelLadoChatRetentionCompact", tag: "lado",
			summary: "Take back the request to make the database file smaller; nothing happens without one",
			resps:   ladoResps(http.StatusOK, state),
		},
	}
}

// ladoUpstreamSyncOperations are a project's upstream sync routes (issue
// #136). Every route answers with the whole setting.
func ladoUpstreamSyncOperations() []operation {
	projectID := []any{controllers.LadoProjectIDParam{}}
	state := controllers.LadoUpstreamSyncResponse{}
	return []operation{
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/upstream-sync", id: "getLadoUpstreamSync", tag: "lado",
			summary:    "Get a project's upstream sync setting, the sync task a check created last and the last check's result; the defaults, off, when the project never saved one",
			pathParams: projectID,
			resps:      ladoResps(http.StatusOK, state, http.StatusNotFound),
		},
		{
			method: http.MethodPut, path: "/api/v1/lado/projects/{projectId}/upstream-sync", id: "updateLadoUpstreamSync", tag: "lado",
			summary:    "Replace a project's upstream sync setting; LADO pins the remote's URL, refuses a remote with the base remote's URL and a workspace project, and keeps the sync task and the last check",
			pathParams: projectID,
			reqBody:    controllers.UpdateLadoUpstreamSyncRequest{},
			resps:      ladoResps(http.StatusOK, state, http.StatusBadRequest, http.StatusNotFound),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/projects/{projectId}/upstream-sync/check", id: "checkLadoUpstreamSync", tag: "lado",
			summary:    "Check the upstream now, whatever the interval: count its new commits and the overlapping files, then open a sync issue and task or tell the orchestrator as a periodic check does",
			pathParams: projectID,
			resps:      ladoResps(http.StatusOK, state, http.StatusBadRequest, http.StatusNotFound),
		},
	}
}

// ladoWorkspaceAssetOperations are the routes of the workspace asset folder
// list (issues #22, #137).
func ladoWorkspaceAssetOperations() []operation {
	return []operation{
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/workspace-assets", id: "getLadoWorkspaceAssets", tag: "lado",
			summary:    "List the non-repository folders a new session of a workspace project gets, by the rule session start uses: the registered folders of a workspace that has them, otherwise the top-level non-repository folders the root repository ignores, without folders named in symlinks and common build output names. A project that is not a workspace answers applies false and no folders",
			pathParams: []any{controllers.LadoProjectIDParam{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoWorkspaceAssetsResponse{}, http.StatusNotFound),
		},
	}
}

// ladoReviewMetricsSchemaNames are the schema names of the review and
// verification metrics (issue #126).
var ladoReviewMetricsSchemaNames = map[string]string{
	"ControllersLadoReviewMetricsQuery":                 "LadoReviewMetricsQuery",
	"ControllersLadoReviewMetricsResponse":              "LadoReviewMetricsResponse",
	"ControllersLadoReviewMetricsMergedResponse":        "LadoReviewMetricsMergedResponse",
	"ControllersLadoReviewMetricsBaseResponse":          "LadoReviewMetricsBaseResponse",
	"ControllersLadoReviewMetricsMergedItemResponse":    "LadoReviewMetricsMergedItemResponse",
	"ControllersLadoReviewMetricsBeforeIntegrationBody": "LadoReviewMetricsBeforeIntegrationBody",
	"ControllersLadoReviewMetricsReviewResponse":        "LadoReviewMetricsReviewResponse",
	"ControllersLadoReviewMetricsCommentsResponse":      "LadoReviewMetricsCommentsResponse",
	"ControllersLadoReviewMetricsVerifyKindResponse":    "LadoReviewMetricsVerifyKindResponse",
	"ControllersLadoReviewMetricsParallelResponse":      "LadoReviewMetricsParallelResponse",
	"ControllersLadoReviewMetricsPhaseBucketResponse":   "LadoReviewMetricsPhaseBucketResponse",
	"ControllersLadoReviewMetricsSpanResponse":          "LadoReviewMetricsSpanResponse",
	"ControllersLadoReviewMetricsSerialResponse":        "LadoReviewMetricsSerialResponse",
	"ControllersLadoReviewMetricsPerPartResponse":       "LadoReviewMetricsPerPartResponse",
	"ControllersLadoReviewMetricsOverlapResponse":       "LadoReviewMetricsOverlapResponse",
	"ControllersLadoReviewMetricsConcurrencyResponse":   "LadoReviewMetricsConcurrencyResponse",
}

// ladoReviewMetricsOperations are the review and verification metrics
// route (issue #126).
func ladoReviewMetricsOperations() []operation {
	return []operation{
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/review-metrics", id: "getLadoReviewMetrics", tag: "lado",
			summary:    "Compute a project's review and verification metrics over the last days: merged PRs reverted or followed by a fix, executions the developer turned back before an integration approval, AO reviews asking for changes that led to a push, how each verification item's blocks ended, and the parallel efficiency of parts runs",
			pathParams: []any{controllers.LadoReviewMetricsQuery{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoReviewMetricsResponse{}, http.StatusBadRequest, http.StatusNotFound),
		},
	}
}

// ladoCompletionSchemaNames are the schema names of the completion checks
// (issue #122).
var ladoCompletionSchemaNames = map[string]string{
	"ControllersLadoCompletionCheckIDParam":          "LadoCompletionCheckIDParam",
	"ControllersLadoCompletionSettingsResponse":      "LadoCompletionSettingsResponse",
	"ControllersUpdateLadoCompletionSettingsRequest": "UpdateLadoCompletionSettingsRequest",
	"ControllersLadoCompletionConditionResponse":     "LadoCompletionConditionResponse",
	"ControllersLadoCompletionMissingResponse":       "LadoCompletionMissingResponse",
	"ControllersLadoCompletionHeadResponse":          "LadoCompletionHeadResponse",
	"ControllersLadoCompletionCheckResponse":         "LadoCompletionCheckResponse",
	"ControllersLadoCompletionCheckListResponse":     "LadoCompletionCheckListResponse",
	"ControllersSubmitLadoCompletionVerdictRequest":  "SubmitLadoCompletionVerdictRequest",
	"ControllersAcceptLadoCompletionCheckRequest":    "AcceptLadoCompletionCheckRequest",
	"ControllersRateLadoCompletionCheckRequest":      "RateLadoCompletionCheckRequest",
	"ControllersLadoCompletionStatsQuery":            "LadoCompletionStatsQuery",
	"ControllersLadoCompletionStateCountResponse":    "LadoCompletionStateCountResponse",
	"ControllersLadoCompletionStatsResponse":         "LadoCompletionStatsResponse",
}

// ladoCompletionOperations are the completion check routes (issue #122):
// the settings, the observation stats, a task's checks, a judge's verdict,
// and the developer's acceptance and rating.
func ladoCompletionOperations() []operation {
	checkID := []any{controllers.LadoCompletionCheckIDParam{}}
	check := controllers.LadoCompletionCheckResponse{}
	return []operation{
		{
			method: http.MethodGet, path: "/api/v1/lado/completion-settings", id: "getLadoCompletionSettings", tag: "lado",
			summary: "Get the completion check settings: the mode (off, observe or enforce; observe by default), whether parts are judged, the verdicts a session gets before LADO stops for a human, when the mode last changed and whether the observation period is over",
			resps:   ladoResps(http.StatusOK, controllers.LadoCompletionSettingsResponse{}),
		},
		{
			method: http.MethodPut, path: "/api/v1/lado/completion-settings", id: "updateLadoCompletionSettings", tag: "lado",
			summary:    "Replace the completion check settings with a human-presence proof from the AO desktop app (action completion.settings, subject mode=<mode>;parts=<true|false>;maxChecks=<n>); the same settings change nothing and need none. modeSince moves to now when the mode changes, so only runs that start afterwards are enforced. 400 LADO_COMPLETION_SETTINGS_INVALID, 403 LADO_PRESENCE_REQUIRED",
			pathParams: []any{controllers.LadoPresenceHeaderParam{}},
			reqBody:    controllers.UpdateLadoCompletionSettingsRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoCompletionSettingsResponse{}, http.StatusBadRequest, http.StatusForbidden),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/completion-stats", id: "getLadoCompletionStats", tag: "lado",
			summary:    "Get the observation stats of the completion checks started since then (the settings' modeSince by default): how many were judged and how, how the developer rated them, how long the judges took and what their sessions cost",
			pathParams: []any{controllers.LadoCompletionStatsQuery{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoCompletionStatsResponse{}, http.StatusBadRequest),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/tasks/{taskId}/completion-checks", id: "listLadoTaskCompletionChecks", tag: "lado",
			summary:    "List a task's completion checks in the order they started: the done report each judged, its mode, the heads and uncommitted paths LADO recorded, the conditions, the verdict, the judge and the developer's rating",
			pathParams: []any{controllers.LadoTaskIDParam{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoCompletionCheckListResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/completion-checks/{checkId}/verdict", id: "submitLadoCompletionVerdict", tag: "lado",
			summary:    "Submit a completion judge's verdict; only the check's own judge session may, while the check is judging (409 LADO_COMPLETION_SUBMIT_REFUSED). LADO reads it against the check's conditions (400 LADO_COMPLETION_VERDICT_INVALID), records it, stops the judge's session and, for an enforced run, sends the worker what is missing or escalates to a human",
			pathParams: checkID,
			reqBody:    controllers.SubmitLadoCompletionVerdictRequest{},
			resps:      ladoResps(http.StatusOK, check, http.StatusBadRequest, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/completion-checks/{checkId}/accept", id: "acceptLadoCompletionCheck", tag: "lado",
			summary:    "Accept the work of a session whose escalated or incomplete enforce completion check did not pass, with a human-presence proof from the AO desktop app (action completion.accept, subject the check id); the gate lets the session through from then on. 403 LADO_PRESENCE_REQUIRED, 409 LADO_COMPLETION_ACCEPT_REFUSED",
			pathParams: []any{controllers.LadoCompletionCheckIDParam{}, controllers.LadoPresenceHeaderParam{}},
			reqBody:    controllers.AcceptLadoCompletionCheckRequest{},
			resps:      ladoResps(http.StatusOK, check, http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/completion-checks/{checkId}/rating", id: "rateLadoCompletionCheck", tag: "lado",
			summary:    "Rate a judged completion verdict agree or disagree for the observation stats; a request from an agent session is refused (403 LADO_COMPLETION_RATING_REFUSED)",
			pathParams: checkID,
			reqBody:    controllers.RateLadoCompletionCheckRequest{},
			resps:      ladoResps(http.StatusOK, check, http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusConflict),
		},
	}
}

// ladoResps lists an operation's success response, the given error statuses,
// and the 500 and 501 every LADO route can answer.
func ladoResps(okStatus int, ok any, errorStatuses ...int) []respUnit {
	resps := make([]respUnit, 0, len(errorStatuses)+3)
	resps = append(resps, respUnit{okStatus, ok})
	for _, status := range append(errorStatuses, http.StatusInternalServerError, http.StatusNotImplemented) {
		resps = append(resps, respUnit{status, envelope.APIError{}})
	}
	return resps
}

// ladoConnectorOperations are the connector access and Slack draft routes
// (issue #253). Changing the access and approving a draft take
// X-LADO-Presence; nothing else does.
func ladoConnectorOperations() []operation {
	connector := []any{controllers.LadoConnectorIDParam{}}
	connectorPresence := []any{controllers.LadoConnectorIDParam{}, controllers.LadoPresenceHeaderParam{}}
	draft := []any{controllers.LadoSlackDraftIDParam{}}
	draftPresence := []any{controllers.LadoSlackDraftIDParam{}, controllers.LadoPresenceHeaderParam{}}
	return []operation{
		{
			method: http.MethodGet, path: "/api/v1/lado/connectors/redirects", id: "getLadoConnectorRedirects", tag: "lado",
			summary: "Get the callback addresses a preregistered Slack app registers, by http and by https on localhost, on the daemon's port now",
			resps:   ladoResps(http.StatusOK, controllers.LadoConnectorRedirectsResponse{}),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/connectors/{connectorId}/access", id: "getLadoConnectorAccess", tag: "lado",
			summary:    "Get who may use a connector: the receiving sessions, for a Slack connector the allowed channels of each project and the signed-in identity, the tools the server announced that the relay blocks with their argument names and reason, and the access's sha256",
			pathParams: connector,
			resps:      ladoResps(http.StatusOK, controllers.LadoConnectorAccessResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodPut, path: "/api/v1/lado/connectors/{connectorId}/access", id: "updateLadoConnectorAccess", tag: "lado",
			summary:    "Replace who may use a connector against the sha256 it was read at (409 LADO_CONNECTOR_ACCESS_CHANGED when it changed). Any change, narrowing included, needs a human-presence proof for connector.access on connector=<id>;sha256=<new access>; 403 LADO_PRESENCE_REQUIRED or LADO_PRESENCE_REPLAYED without a fresh one. Channels are Slack channel IDs starting with C or G (400 INVALID_CONNECTOR_CHANNELS)",
			pathParams: connectorPresence,
			reqBody:    controllers.UpdateLadoConnectorAccessRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoConnectorAccessResponse{}, http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/connectors/slack/drafts", id: "listLadoSlackDrafts", tag: "lado",
			summary:    "List the Slack messages a session drafted, oldest first, with their whole text and state. Drafts live in memory for 30 minutes and are gone after a daemon restart",
			pathParams: []any{controllers.ListLadoSlackDraftsQuery{}},
			resps:      ladoResps(http.StatusOK, controllers.ListLadoSlackDraftsResponse{}, http.StatusBadRequest),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/connectors/slack/drafts/{draftId}", id: "getLadoSlackDraft", tag: "lado",
			summary:    "Get one Slack draft; 404 SLACK_DRAFT_NOT_FOUND",
			pathParams: draft,
			resps:      ladoResps(http.StatusOK, controllers.LadoSlackDraftEnvelope{}, http.StatusNotFound),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/connectors/slack/drafts/{draftId}/approve", id: "approveLadoSlackDraft", tag: "lado",
			summary:    "Send a pending Slack draft once, as it was drafted. Needs a human-presence proof for slack.send on <draftId>:<sha256>; 403 LADO_PRESENCE_REQUIRED or LADO_PRESENCE_REPLAYED without a fresh one, 409 SLACK_DRAFT_CHANGED when sha256 differs, SLACK_DRAFT_NOT_PENDING after a decision and SLACK_DRAFT_REFUSED when the connector, channel, identity or receiving sessions no longer allow it. The answer is the draft sending; the result follows in its state",
			pathParams: draftPresence,
			reqBody:    controllers.ApproveLadoSlackDraftRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoSlackDraftEnvelope{}, http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/connectors/slack/drafts/{draftId}/decline", id: "declineLadoSlackDraft", tag: "lado",
			summary:    "Decline a pending Slack draft; nothing is sent. 409 SLACK_DRAFT_NOT_PENDING after a decision",
			pathParams: draft,
			resps:      ladoResps(http.StatusOK, controllers.LadoSlackDraftEnvelope{}, http.StatusNotFound, http.StatusConflict),
		},
	}
}
