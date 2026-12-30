#!/usr/bin/env node
// Regenerates src/main/tray-catalog.generated.ts from the renderer locale JSON.
//
// The tray (Electron main) needs ~8 strings. Importing the renderer catalogs
// put all 8 locale files (1.3 MB, 58% of main.js) on the main process's startup
// path. tray-catalog.test.ts fails when this file drifts from the JSON; run
// `node scripts/sync-tray-catalog.mjs` from frontend/ to fix it.
import { readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const frontend = join(dirname(fileURLToPath(import.meta.url)), "..");
const LOCALES = ["en", "zh-CN", "ja", "ko", "es", "fr", "de", "pt-BR", "ru", "tr"];
const KEYS = [
	"tray.awakeActive",
	"tray.awakeUnknown",
	"tray.attentionTooltip_one",
	"tray.attentionTooltip_other",
	"tray.open",
	"tray.quit",
	"awake.title",
	"settings.title",
	// Not tray text: the main process names the first-run browser profile.
	"browser.profile.defaultName",
	// LADO fork: the plan approval, permission ceiling and LADO mode off
	// confirmations (src/main/lado-presence.ts).
	"lado.presence.approveTitle",
	"lado.presence.approveDetail",
	"lado.presence.approve",
	"lado.presence.cancel",
	"lado.presence.approveRules",
	"lado.presence.approveRulesBlocking",
	// LADO fork: approving a plan while accepting the issue's changes (#134).
	// One key with number placeholders, not plural keys: main's translate()
	// does not pick plural forms.
	"lado.presence.ignoreIssueChanges",
	"lado.presence.approveIgnoring",
	"lado.presence.issueChanges.title",
	"lado.presence.issueChanges.body",
	"lado.presence.issueChanges.comments",
	"lado.presence.ruleChangeTitle",
	"lado.presence.ceilingChangeDetail",
	"lado.presence.change",
	"lado.presence.mode.acceptEdits",
	"lado.presence.mode.auto",
	"lado.presence.mode.bypassPermissions",
	"lado.presence.modeOffTitle",
	"lado.presence.modeOffDetail",
	"lado.presence.turnOff",
	// LADO fork: adopting, restoring and changing local setup, and the setup
	// item kinds the change confirmation names.
	"lado.presence.setupAdoptTitle",
	"lado.presence.setupAdoptDetail",
	"lado.presence.setupAdoptBlocking",
	"lado.presence.setupAdopt",
	"lado.presence.setupRestoreTitle",
	"lado.presence.setupRestoreDetail",
	"lado.presence.setupRestore",
	"lado.presence.setupChangeTitle",
	"lado.presence.setupChangeDetail",
	"lado.presence.setupChangeCreate",
	"lado.presence.setupChangeEdit",
	"lado.presence.setupChangeOnGlobal",
	"lado.presence.setupChangeOnProject",
	"lado.presence.setupChangeOnTask",
	"lado.presence.setupChangeKeepDrift",
	"lado.presence.setupChangeDelete",
	"lado.presence.setupChangeOffGlobal",
	"lado.presence.setupChangeOffProject",
	"lado.presence.setupChangeOffTask",
	"lado.presence.setupChangeInheritProjectOn",
	"lado.presence.setupChangeInheritProjectOff",
	"lado.presence.setupChangeInheritTaskOn",
	"lado.presence.setupChangeInheritTaskOff",
	"lado.presence.setupChangeContent",
	"lado.presence.setupChangeBlocking",
	"lado.setup.kind.instructions",
	"lado.setup.kind.setting",
	"lado.setup.kind.skill",
	"lado.setup.kind.agent",
	"lado.setup.kind.command",
	"lado.setup.kind.outputStyle",
	"lado.setup.kind.hookScript",
	"lado.setup.kind.mcpServer",
	// LADO fork: approving a run's integration, changing a project's check
	// commands and changing the protected paths (step 8).
	"lado.presence.integration.title",
	"lado.presence.integration.task",
	"lado.presence.integration.head",
	"lado.presence.integration.passed",
	"lado.presence.integration.outsidePlan",
	"lado.presence.integration.commitsUnclear",
	"lado.presence.integration.prTitle",
	"lado.presence.integration.baseMoved",
	"lado.presence.integration.reflogOff",
	"lado.presence.integration.alreadyOnBase",
	"lado.presence.integration.baseDeleted",
	"lado.presence.integration.baseAdvanced",
	"lado.presence.integration.baseNotDefault",
	"lado.presence.integration.unprotected",
	"lado.presence.integration.protectionUnknown",
	"lado.presence.integration.unprotectedGitlab",
	"lado.presence.integration.anySource",
	"lado.protection.part.pullRequest",
	"lado.protection.part.integrationCheck",
	"lado.protection.part.integrationCheckSource",
	"lado.protection.part.nonFastForward",
	"lado.protection.part.deletion",
	// LADO fork: a GitLab base branch's protection (#21).
	"lado.protection.part.protectedBranch",
	"lado.protection.part.pushAccess",
	"lado.protection.part.forcePush",
	"lado.protection.part.pipelineMustSucceed",
	"lado.protection.part.skippedPipeline",
	"lado.protection.part.integrationStatus",
	"lado.presence.integration.reviewInconclusive",
	// LADO fork: parts merged without their reviewer's approval (#106).
	"lado.presence.integration.partReviewUnapproved",
	"lado.partReview.state.handedOff",
	"lado.partReview.state.failed",
	"lado.presence.integration.noTests",
	"lado.presence.integration.otherCode",
	"lado.presence.integration.nextStatus",
	"lado.presence.integration.nextUnprotected",
	"lado.presence.integration.approve",
	// LADO fork: approving a workspace task's pull requests together (#64).
	"lado.presence.integration.titleMany",
	"lado.presence.integration.prLine",
	"lado.presence.integration.approvedAlready",
	"lado.presence.integration.nextStatusMany",
	"lado.presence.integration.nextUnprotectedMany",
	"lado.presence.checks.title",
	"lado.presence.checks.detail",
	"lado.presence.checks.added",
	"lado.presence.checks.changed",
	"lado.presence.checks.removed",
	"lado.presence.checks.order",
	"lado.presence.paths.title",
	"lado.presence.paths.detail",
	"lado.presence.paths.added",
	"lado.presence.paths.removed",
	// LADO fork: turning Claude in Chrome on (issue #40).
	"lado.presence.claudeChromeTitle",
	"lado.presence.claudeChromeChatSessions",
	"lado.presence.claudeChromeLadoWorkers",
	"lado.presence.claudeChromeDetail",
	"lado.presence.claudeChromeTurnOn",
	// LADO fork: changing a repository's production database change settings,
	// applying a pull request's SQL by hand, and the SQL lines of the
	// integration approval (#97).
	"lado.presence.dbChanges.title",
	"lado.presence.dbChanges.turnOn",
	"lado.presence.dbChanges.turnOff",
	"lado.presence.dbChanges.paths",
	"lado.presence.dbChanges.command",
	"lado.presence.dbChanges.timeout",
	"lado.presence.dbChanges.secretNamesAdded",
	"lado.presence.dbChanges.secretNamesRemoved",
	"lado.presence.dbChanges.secretsSet",
	"lado.presence.dbChanges.secretsRemoved",
	"lado.presence.dbChanges.baseline",
	"lado.presence.dbChanges.detail",
	"lado.presence.dbApply.titleApproval",
	"lado.presence.dbApply.titleMerged",
	"lado.presence.dbApply.titleAfterDeploy",
	"lado.presence.dbApply.pr",
	"lado.presence.dbApply.repo",
	"lado.presence.dbApply.fileRuns",
	"lado.presence.dbApply.fileApplied",
	"lado.presence.dbApply.fileFailed",
	"lado.presence.dbApply.fileInterrupted",
	"lado.presence.dbApply.nextApproval",
	"lado.presence.dbApply.nextMergeOnly",
	"lado.presence.dbApply.nextMerged",
	"lado.presence.dbApply.nextAfterDeploy",
	"lado.presence.dbApply.interruptedWarning",
	"lado.presence.dbApply.apply",
	"lado.presence.integration.dbFilePreMerge",
	"lado.presence.integration.dbFileAfterDeploy",
	"lado.presence.integration.dbMore",
	"lado.presence.integration.dbAppliedModified",
	"lado.presence.integration.dbUnplanned",
	"lado.presence.integration.nextDbChanges",
	"lado.presence.integration.nextDbChangesMany",
	"lado.presence.integration.nextAfterDeploy",
	// LADO fork: the run evidence the worker reported, in the integration
	// confirmation (#123).
	"lado.presence.integration.runEvidencePresent",
	"lado.presence.integration.runEvidenceNone",
	"lado.presence.integration.runEvidenceNoneReason",
	"lado.presence.integration.runEvidenceNotApplicable",
	"lado.presence.integration.runEvidenceNotApplicableReason",
	// LADO fork: changing a LADO mode project's automation's extra
	// allowances (#135).
	"lado.presence.automationAllowances.title",
	"lado.presence.automationAllowances.detail",
	"lado.presence.automationAllowances.added",
	"lado.presence.automationAllowances.removed",
	"lado.presence.automationAllowances.kindCommand",
	"lado.presence.automationAllowances.kindHttpGet",
	"lado.presence.automationAllowances.kindTool",
	"lado.presence.automationAllowances.warning",
	// LADO fork: raising an automation's access to worker (#164).
	"lado.presence.automationAccess.title",
	"lado.presence.automationAccess.detail",
	"lado.presence.automationAccess.warning",
	"lado.presence.automationAccess.confirm",
	// LADO fork: approving an approval bundle from the chat card (#141).
	"lado.presence.bundle.title",
	"lado.presence.bundle.released",
	"lado.presence.bundle.superseded",
	// LADO fork: the bundle confirmation's summary (#177).
	"lado.presence.bundle.stage",
	"lado.presence.bundle.stagePacked",
	"lado.presence.bundle.issuePrefix",
	"lado.presence.bundle.waitsOutside",
	"lado.presence.bundle.waitsLeftOut",
	"lado.presence.bundle.waitsItem",
	"lado.presence.bundle.issuesChanged",
	"lado.presence.bundle.risks",
	"lado.presence.bundle.more",
	"lado.presence.bundle.rulesMain",
	"lado.presence.bundle.rulesOther",
	"lado.presence.bundle.rulesBlocking",
	"lado.presence.bundle.footer",
	"lado.presence.bundle.approve",
	// LADO fork: splitting a project's repository harness and putting it
	// back (#119).
	"lado.presence.repoSplitTitle",
	"lado.presence.repoSplitDetail",
	"lado.presence.repoSplitInstruction",
	"lado.presence.repoSplitConnector",
	"lado.presence.repoSplitMoreConnectors",
	"lado.presence.repoSplitTargetWorker",
	"lado.presence.repoSplitTargetOrchestrator",
	"lado.presence.repoSplitTargetBoth",
	"lado.presence.repoSplitWarnings",
	"lado.presence.repoSplitNote",
	"lado.presence.repoSplitApprove",
	"lado.presence.repoSplitRevertTitle",
	"lado.presence.repoSplitRevertDetail",
	"lado.presence.repoSplitRevertChanged",
	"lado.presence.repoSplitRevertMoreChanged",
	"lado.presence.repoSplitRevertNote",
	"lado.presence.repoSplitRevert",
	// LADO fork: accepting a session's work without a passed completion check
	// and changing the completion settings (#122).
	"lado.presence.completionSettings.title",
	"lado.presence.completionSettings.detail",
	"lado.presence.completionSettings.mode",
	"lado.presence.completionSettings.modeOff",
	"lado.presence.completionSettings.modeObserve",
	"lado.presence.completionSettings.modeEnforce",
	"lado.presence.completionSettings.partsOn",
	"lado.presence.completionSettings.partsOff",
	"lado.presence.completionSettings.maxChecks",
	"lado.presence.completionSettings.observeNote",
	"lado.presence.completionSettings.enforceNote",
	"lado.presence.completionSettings.releaseNote",
	"lado.presence.completionSettings.offNote",
	"lado.presence.completionSettings.confirm",
	"lado.presence.completionAccept.title",
	"lado.presence.completionAccept.task",
	"lado.presence.completionAccept.part",
	"lado.presence.completionAccept.incomplete",
	"lado.presence.completionAccept.sameReason",
	"lado.presence.completionAccept.maxChecks",
	"lado.presence.completionAccept.judgeFailed",
	"lado.presence.completionAccept.missing",
	"lado.presence.completionAccept.moreMissing",
	"lado.presence.completionAccept.warning",
	"lado.presence.completionAccept.confirm",
	// LADO fork: letting a project's run workers run more routine commands
	// without asking (#196).
	"lado.presence.routineSettings.title",
	"lado.presence.routineSettings.turnOn",
	"lado.presence.routineSettings.added",
	"lado.presence.routineSettings.removed",
	"lado.presence.routineSettings.kept",
	"lado.presence.routineSettings.detail",
	"lado.presence.routineSettings.warning",
	// LADO fork: changing which sessions get a connector and a Slack
	// connector's allowed channels, and approving a Slack draft (#253).
	"lado.presence.connectorAccess.title",
	"lado.presence.connectorAccess.receiversAll",
	"lado.presence.connectorAccess.receiversOrchestrator",
	"lado.presence.connectorAccess.channelAdded",
	"lado.presence.connectorAccess.channelRemoved",
	"lado.presence.connectorAccess.channelRenamed",
	"lado.presence.connectorAccess.moreChanges",
	"lado.presence.connectorAccess.connector",
	"lado.presence.connectorAccess.identity",
	"lado.presence.connectorAccess.noIdentity",
	"lado.presence.connectorAccess.warning",
	"lado.presence.connectorAccess.warningSlack",
	"lado.presence.slackDraft.title",
	"lado.presence.slackDraft.workspace",
	"lado.presence.slackDraft.user",
	"lado.presence.slackDraft.channel",
	"lado.presence.slackDraft.thread",
	"lado.presence.slackDraft.newMessage",
	"lado.presence.slackDraft.connector",
	"lado.presence.slackDraft.truncated",
	"lado.presence.slackDraft.warning",
	"lado.presence.slackDraft.confirm",
	// LADO fork: allowing a send or refund the gate stopped (#282).
	"lado.presence.sendPermit.titleMessage",
	"lado.presence.sendPermit.titleRefund",
	"lado.presence.sendPermit.titleMany",
	"lado.presence.sendPermit.place",
	"lado.presence.sendPermit.to",
	"lado.presence.sendPermit.toUnknown",
	"lado.presence.sendPermit.more",
	"lado.presence.sendPermit.truncated",
	"lado.presence.sendPermit.warning",
	"lado.presence.sendPermit.confirm",
	// LADO fork: changing a rule's operation mode, observe or enforce, and a
	// rule that blocked a pull request past its limit in an integration's
	// confirmation (#124).
	"lado.presence.operationChangeDetail",
	"lado.presence.operationObserved",
	"lado.presence.operationReapprove",
	"lado.presence.operation.observe",
	"lado.presence.operation.enforce",
	"lado.presence.integration.ruleBlockLimit",
	// LADO fork: the planned skills a part's worker did not read, or LADO
	// could not confirm it read, in the integration approval dialog (#236).
	"lado.presence.integration.skillsNotRead",
	"lado.presence.integration.skillsUnconfirmed",
	"lado.presence.integration.skillsNotReadAndUnconfirmed",
	"lado.presence.integration.skillsMore",
	"lado.presence.integration.skillsLoadFailed",
	"lado.presence.browserRoles.title",
	"lado.presence.browserRoles.turnOn",
	"lado.presence.browserRoles.turnOff",
	"lado.presence.browserRoles.detail",
	"lado.presence.browserRoles.single",
	"lado.presence.browserRoles.part",
	"lado.presence.browserRoles.integration",
];

const catalogs = {};
for (const locale of LOCALES) {
	const messages = JSON.parse(readFileSync(join(frontend, "src/renderer/i18n", `${locale}.json`), "utf8"));
	catalogs[locale] = {};
	for (const key of KEYS) {
		if (typeof messages[key] !== "string") throw new Error(`${locale}.json is missing "${key}"`);
		catalogs[locale][key] = messages[key];
	}
	// Locales with more plural categories than English (ru: few, many) carry the extra forms too.
	for (const key of KEYS.filter((k) => k.endsWith("_other"))) {
		const base = key.slice(0, -"_other".length);
		for (const form of ["zero", "two", "few", "many"]) {
			if (typeof messages[`${base}_${form}`] === "string") catalogs[locale][`${base}_${form}`] = messages[`${base}_${form}`];
		}
	}
}

const body = `// Generated by scripts/sync-tray-catalog.mjs from src/renderer/i18n/*.json. Do not edit.
import type { AppLocale } from "../shared/ui-locale";

export const TRAY_MESSAGE_KEYS = ${JSON.stringify(KEYS, null, "\t").replace(/\n/g, "\n")} as const;

export type TrayMessageKey = (typeof TRAY_MESSAGE_KEYS)[number];

export const trayCatalogs: Record<AppLocale, Record<TrayMessageKey, string> & Partial<Record<string, string>>> = ${JSON.stringify(catalogs, null, "\t")};
`;
writeFileSync(join(frontend, "src/main/tray-catalog.generated.ts"), body);
console.log("wrote src/main/tray-catalog.generated.ts");
