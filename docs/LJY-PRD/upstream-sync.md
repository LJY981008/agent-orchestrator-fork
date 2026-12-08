# upstream 동기화 (#130) — 공유 파일 목록과 기능 점검표

이 문서는 upstream(`OrchestratorInc/agent-orchestrator`)을 포크에 처음 크게 합치는 작업(#130)의 작업 기록이자, 다음 동기화의 공유 파일 목록이다.

- "공유 파일 목록"과 "기능 점검표"의 병합 전 결과는 baseline 파트가 **병합 전에** origin/main 그대로인 워크트리에서 채웠다.
- 공유 파일 목록 표의 "처리" 열은 merge 파트(3단계)가, 점검표의 "병합 뒤 결과" 열은 통합(22단계)이 채운다.
- 격리 데몬·앱 절차와 그 도구는 "격리 절차 기록" 절에 있다. 통합(20·21단계)이 같은 절차를 병합 빌드로 다시 돈다.

## 기준 커밋

| 무엇 | 커밋 | 날짜 |
|---|---|---|
| 공통 조상 | `55b02b848dd3f05f4d010fc5d603d5e9e6217669` | 2026-10-19 |
| 병합할 upstream(고정) | `117d16aa1735d9e3a14277b0a74602579182b91d` | 2026-12-08 |
| 시작 때 origin/main(점검표 기준) | `0d79ac53600b1c8384fae6255b425befec21084a` | 2026-12-02 (#118) |

upstream 은 공통 조상 뒤 9,149개 파일을 바꿨다(rename 탐지 `-c diff.renameLimit=20000 -M` 기준: 추가 5,565, 삭제 951, 수정 2,623, 이름 바뀜 5). 포크는 첫 부모 커밋 59개로 upstream 파일 188개를 고치고 1,048개를 더했다(지운 파일 0).

## 공유 파일 목록

### 만든 방법

```bash
B=55b02b848d; U=117d16aa1735d9e3a14277b0a74602579182b91d
# 포크가 고친 upstream 파일 / 포크가 더한 파일
git diff --name-only --diff-filter=M $B origin/main
git diff --name-only --diff-filter=A $B origin/main
# LADO 전용 파일은 뺀다: 경로 조각이 lado 로 시작(대소문자 무시), docs/LJY-PRD/, LADO*.md, migrations_lado/
grep -viE '(^|/)lado[^/]*(/|$)' | grep -v '^docs/LJY-PRD/' | grep -vE '(^|/)LADO[^/]*\.md$' | grep -v 'migrations_lado/'
# 포크 커밋: 파일마다
git log --first-parent --format='%h %s' $B..origin/main -- <파일>
# upstream 쪽 상태(+줄/-줄은 git diff --shortstat $B $U -- <파일>)
git -c diff.renameLimit=20000 diff --name-status -M $B $U
```

열의 뜻:

- **포크 커밋(PR)**: 그 파일을 바꾼 첫 부모 커밋의 PR 번호(번호 없는 커밋은 짧은 sha).
- **종류**
  - `TDD §1.2 훅`: docs/LJY-PRD/TDD.md §1.2 표에 적힌 훅 줄이 있는 파일.
  - `포크 기능(§1.2 밖)`: LADO 기능 커밋이 고쳤지만 §1.2 표에 없는 파일. 병합 때 훅과 같게 다시 넣고, 통합이 §1.2 에 행을 더한다.
  - `포크 버그 수정`: fix 커밋. upstream 이 같은 문제를 고쳤으면 R4 로 버리고 점검표에 '대체'로 적는다.
  - `CI`, `배포 기본값`(#2·#7), `문서`, `(테스트)`는 테스트 파일.
  - 한 파일을 여러 커밋이 바꾸면 종류를 모두 적었다.
- **upstream 쪽**: `수정(+줄/-줄)`, `삭제`, `그대로`(upstream 이 안 바꿈, 포크 쪽이 그대로 남는다), 더한 파일은 `없음(포크만)`.
- **맡을 파트**: 계획 본문의 파트 표와 각 파트의 affected_paths 기준. `merge(R2 재생성)` 는 생성 파일이라 upstream 쪽을 받고 다시 만든다.
- **처리(3단계)**: merge 파트가 파일마다 포크 쪽·upstream 쪽·훅 재적용·삭제 수용·맡을 파트를 적는다.

요약:

| | 파일 수 |
|---|---|
| 포크가 고친 upstream 파일 | 188 (upstream 수정 173, 삭제 5, 그대로 10) |
| 포크가 더한 lado 접두어 없는 파일 | 176 (그중 `docs/work-history` 82개는 한 행으로 묶음, upstream 에 같은 경로 없음) |

### 미리 볼 것

- **upstream 이 지운 파일 5개에 포크 수정이 있다(R3).**
  - `session_manager/agent_switching.go`, `agent_switching_chat.go`: LADO 게이트·`safeNativeTranscriptPath`(`ladoProjectsLinkHolds`)·LADO 프롬프트 harness 훅. 새 전환 경로로 옮긴다(session 파트, 8단계).
  - `frontend/.../GlobalNewTaskDialog.tsx`·`.test.tsx`: `onIssueTasksCreated`·`initialPrompt` 훅. 새 진입점으로 옮긴다(feboard 파트, 17단계).
  - `cloud/Dockerfile`: #102 의 Debian 고정 버전 수정. 삭제를 받는다.
- **upstream 이 안 바꾼 포크 수정 10개**는 병합 때 포크 쪽이 그대로 남는다(`claudecode/install.go`, `scm/gitlab/cache.go`·`provider.go`, `service/session/status_readiness_test.go`, `desktop-version-floor.json`, `frontend/scripts/mac-differential-v2.test.mjs`, `frontend/src/main/daemon-owner.ts`·`feature-builds.ts`·`mac-differential-v2-protocol.ts`·`ui-settings.ts`). 주변 upstream 코드가 바뀌었으면 컴파일로 드러난다.
- **파트 경로 밖의 포크 추가 파일**: `backend/internal/gitlfs/**`, `backend/internal/projectmemo/**` 는 upstream 에 없어 충돌하지 않는다. 어느 영역 파트의 affected_paths 에도 없어 통합으로 적었다. 컴파일을 깨면 merge 파트가 최소 수정한다.
- **마이그레이션 0216**: `storage/sqlite/migrations/0216_conversation_turn_lookup_indexes.sql` 과 그 테스트는 storage 파트(6단계)가 지운다(upstream 의 216 금지 번호).
- **CI**: `.github/scripts/sqlite-race-shard.sh`·`.github/sqlite-race-weights.tsv`(#100)는 upstream storage-race 로 대체하며 지운다(merge 파트, 5단계).

### 포크가 고친 upstream 파일 (188)

| 파일 | 포크 커밋(PR) | 종류 | upstream 쪽 | 맡을 파트 | 처리(3단계) |
|---|---|---|---|---|---|
| `.github/.gitleaks.toml` | #13 | CI | 수정(+24/-2) | merge | 자동 병합(포크 줄 + upstream 쪽); 포크의 LADO 합성 토큰 허용 줄(`ghp_[Ll]ado…`)이 자동 병합으로 남음 |
| `.github/workflows/cli-e2e.yml` | #115 | CI | 수정(+19/-11) | merge | R6: upstream 쪽 + 5단계 포크 차이(CI 워크플로 표); #114 macOS exclude 를 upstream 의 `inputs.native` 행렬 아래에 다시 넣음 |
| `.github/workflows/frontend.yml` | #115 | CI | 수정(+317/-50) | merge | R6: upstream 쪽 + 5단계 포크 차이(CI 워크플로 표); #114 저장소 조건을 upstream 의 mac-update-helper·mac-dmg-layout 두 작업의 `if` 에 더함 |
| `.github/workflows/go.yml` | #31, #100 | CI | 수정(+130/-160) | merge | R6: upstream 쪽 + 5단계 포크 차이(CI 워크플로 표); Windows ladoverify 단계를 windows-workspace 에 다시 넣음; #99/#100 sqlite-race 6샤드는 upstream storage-race 로 대체 |
| `AGENTS.md` | #3 | 문서(포크 줄) | 수정(+33/-13) | merge(R7) | R7: upstream 쪽 + 포크 줄; 포크의 로그인 시 시작 쓰기 예외 줄 유지 |
| `CLAUDE.md` | #3 | 문서(포크 줄) | 수정(+13/-2) | merge(R7) | R7: upstream 쪽 + 포크 줄; 포크의 로그인 시 시작 쓰기 예외 줄 유지 |
| `DESIGN.md` | #6, #8, #11, #13, #14, #31, #37, #38, #45, #72, #88 | 문서 | 수정(+81/-20) | merge(R7) | R7: upstream 쪽 + 포크 줄; 결정 기록 행은 양쪽 모두(포크 행 뒤 upstream 행) |
| `README.md` | #9 | 문서 | 수정(+132/-125) | merge(R7) | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/adapters/agent/claudecode/auth_test.go` | #47 | 포크 기능(§1.2 밖) (테스트) | 수정(+60/-5) | adapters | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/adapters/agent/claudecode/claudecode.go` | #47 | 포크 기능(§1.2 밖) | 수정(+197/-16) | adapters | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/adapters/agent/claudecode/hooks.go` | #14 | TDD §1.2 훅 | 수정(+13/-4) | adapters | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/adapters/agent/claudecode/install.go` | #47 | 포크 기능(§1.2 밖) | 그대로 | adapters | 포크 쪽 + 컴파일 수정(4단계); 포크의 `InvalidateBinaryResolution` 을 지움(upstream 이 같은 이름·같은 뜻의 메서드를 더함, 컴파일 중복) |
| `backend/internal/adapters/agent/codex/codex.go` | #14, #47 | TDD §1.2 훅 | 수정(+121/-12) | adapters | R4: upstream 쪽 + 포크 훅 재적용; launch·restore 모두 upstream `appendFastTierFlag`/`appendEndpointFlags` 뒤에 `appendLadoOverrides` |
| `backend/internal/adapters/agent/codex/codex_test.go` | #47 | 포크 기능(§1.2 밖) (테스트) | 수정(+142/-0) | adapters | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/adapters/agent/codex/hooks.go` | #14 | TDD §1.2 훅 | 수정(+4/-3) | adapters | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/adapters/agentaccount/claude.go` | #14 | TDD §1.2 훅 | 수정(+242/-12) | adapters | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/adapters/chatdriver/acp/driver_test.go` | #55 | 포크 기능(§1.2 밖) (테스트) | 수정(+2722/-77) | adapters | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/adapters/chatdriver/acp/history.go` | #55 | TDD §1.2 훅 | 수정(+104/-15) | adapters | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/adapters/chatdriver/claudeacp/driver.go` | #37 | TDD §1.2 훅 | 수정(+275/-13) | adapters | R4: upstream 쪽 + 포크 훅 재적용; upstream `claudeSessionMeta` 끝에서 `withLadoPlanWorkerTools(cfg, meta)`; lado_plan_worker.go 가 기존 `claudeCode.options` 에 도구 목록을 합치게 바꿈 |
| `backend/internal/adapters/chatdriver/claudeacp/driver_test.go` | #45 | 포크 기능(§1.2 밖) (테스트) | 수정(+431/-3) | adapters | R4: upstream 쪽 + 포크 훅 재적용 |
| `backend/internal/adapters/chatdriver/codexappserver/conversation.go` | #47 | 포크 기능(§1.2 밖) | 수정(+472/-59) | adapters | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/adapters/chatdriver/codexappserver/driver.go` | #14, #47 | TDD §1.2 훅 | 수정(+261/-15) | adapters | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/adapters/scm/gitlab/cache.go` | #78 | 포크 기능(§1.2 밖) | 그대로 | adapters | 포크 쪽 그대로(upstream 안 바꿈) |
| `backend/internal/adapters/scm/gitlab/observer_provider.go` | #52, #78, #80, #84 | 포크 버그 수정·포크 기능(§1.2 밖) | 수정(+55/-8) | adapters | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/adapters/scm/gitlab/provider.go` | #80 | 포크 기능(§1.2 밖) | 그대로 | adapters | 포크 쪽 그대로(upstream 안 바꿈) |
| `backend/internal/adapters/scm/multi/provider.go` | #52 | 포크 기능(§1.2 밖) | 수정(+209/-0) | adapters | R4: upstream 쪽 + 포크 훅 재적용 |
| `backend/internal/adapters/tracker/gitlab/tracker.go` | #80 | 포크 기능(§1.2 밖) | 수정(+26/-1) | adapters | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/adapters/workspace/gitworktree/workspace.go` | #66, #81 | TDD §1.2 훅·포크 버그 수정 | 수정(+477/-181) | adapters | R4: upstream 쪽 + 포크 훅 재적용; StartRef → `ladoRequireGitLFS` → `addWorktree(RequireNewBranch)`; #60 `ladoReuseWorkspaceBranch`·#22 `ladoCopyWorkspaceAssets` 유지(upstream #8701 이 자산 복사를 지웠지만 포크 기능이라 남김) |
| `backend/internal/cli/client.go` | #58 | TDD §1.2 훅 | 수정(+415/-44) | api | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/cli/doctor.go` | #52 | 포크 기능(§1.2 밖) | 수정(+247/-11) | api | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/cli/hooks.go` | #37, #52 | TDD §1.2 훅 | 수정(+476/-54) | api | R4: upstream 쪽 + 포크 훅 재적용; 계획 워커·push 가드 블록을 upstream `emitArtifactNudge`·`emitComputerUsePermissionNotice` 앞에 |
| `backend/internal/cli/review.go` | #52 | 포크 기능(§1.2 밖) | 수정(+201/-23) | api | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/cli/root.go` | #37, #52 | TDD §1.2 훅 | 수정(+197/-16) | api | R4: upstream 쪽 + 포크 훅 재적용; `DoctorGitLabHostRESTBase` 와 upstream 새 필드; 명령 목록은 upstream 것 + `newLadoCommand`(upstream 이 cue 명령을 지움) |
| `backend/internal/cli/start.go` | #2 | 배포 기본값 | 수정(+161/-19) | api | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/daemon/daemon.go` | #5, #6, #8, #11, #13, #14, #31, #37, #45, #47, #56, #58, #77, #80, #88, #94, #98, #108, #112, #117 | TDD §1.2 훅·포크 버그 수정 | 수정(+1297/-272) | api | R4: upstream 쪽 + 포크 훅 재적용; `wireLado` 는 switcher/accounts 앞, `wireLadoWork` 는 projectSvc·WarmCanonicalRepos 뒤; LADO API deps 더하고 Cues 뺌; LADO 대기를 upstream 의 새 채팅 정지 앞에; `deviceClaudeFolder()` |
| `backend/internal/daemon/lifecycle_wiring.go` | #5, #8, #13, #14, #52, #67 | 포크 버그 수정·TDD §1.2 훅 | 수정(+326/-43) | api | R4: upstream 쪽 + 포크 훅 재적용; 인터페이스에 upstream `PersistChatEffort` + LADO setter |
| `backend/internal/daemon/scm_wiring.go` | #6, #57, #80 | TDD §1.2 훅 | 수정(+67/-2) | api | R4: upstream 쪽 + 포크 훅 재적용; upstream `scmObserverConfig`·reviewRefresher.Bind + 포크 `SetReviewThreadReader` |
| `backend/internal/daemon/tracker_wiring.go` | #6, #80 | TDD §1.2 훅 | 수정(+1/-1) | api | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/domain/conversation.go` | #68 | 포크 버그 수정 | 수정(+181/-11) | api | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/domain/pr.go` | #78 | 포크 기능(§1.2 밖) | 수정(+123/-4) | api | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/domain/projectconfig.go` | #81 | 포크 기능(§1.2 밖) | 수정(+73/-17) | api | R4: upstream 쪽 + 포크 훅 재적용; `WorkspaceAssets` + upstream `BrowserTemporary`·`Attribution` |
| `backend/internal/domain/repository_identity.go` | #52 | 포크 기능(§1.2 밖) | 수정(+35/-5) | api | R4: upstream 쪽 + 포크 훅 재적용; 포크의 SSH 포트 sameHost 유지, `errors.Errorf` 로 |
| `backend/internal/domain/session.go` | #68, #111 | 포크 버그 수정 | 수정(+311/-13) | api | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/httpd/api.go` | #5, #6, #8, #11, #13, #14, #31, #45, #47, #55, #56, #58, #88, #94, #98, #108, #112 | TDD §1.2 훅 | 수정(+338/-29) | api | R4: upstream 쪽 + 포크 훅 재적용; upstream deps + LADO deps, lado·projectMemos 컨트롤러 등록, clear 경로 시간 제한 유지 |
| `backend/internal/httpd/apispec/openapi.yaml` | #5, #6, #8, #11, #13, #14, #31, #37, #38, #43, #45, #47, #52, #55, #56, #57, #58, #62, #63, #70, #76, #77, #78, #81, #86, #88, #93, #94, #98, #108, #111, #112, #117 | 포크 기능(§1.2 밖)·포크 버그 수정 | 수정(+28572/-11470) | merge(R2 재생성) | R2: upstream 쪽 받고 `npm run sqlc`·`npm run api` 로 다시 만듦 |
| `backend/internal/httpd/apispec/specgen/build.go` | #5, #31, #45, #52, #55 | TDD §1.2 훅 | 수정(+2663/-289) | api | R4: upstream 쪽 + 포크 훅 재적용 |
| `backend/internal/httpd/controllers/conversations.go` | #45, #55, #112 | TDD §1.2 훅 | 수정(+528/-47) | api | R4: upstream 쪽 + 포크 훅 재적용; clear 경로·`clearContext`·`clearMemoPayload` + upstream prewarm·permission-modes 경로 |
| `backend/internal/httpd/controllers/dto.go` | #45, #55 | TDD §1.2 훅 | 수정(+2897/-308) | api | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/httpd/controllers/prs.go` | #31, #78 | TDD §1.2 훅 | 수정(+353/-3) | api | R4: upstream 쪽 + 포크 훅 재적용 |
| `backend/internal/httpd/controllers/reviews.go` | #52 | 포크 기능(§1.2 밖) | 수정(+11/-2) | api | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/httpd/lan_listener.go` | #5 | TDD §1.2 훅 | 수정(+96/-12) | api | R4: upstream 쪽 + 포크 훅 재적용; upstream 경로 + `/api/v1/lado` |
| `backend/internal/lifecycle/manager.go` | #74 | 포크 버그 수정 | 수정(+423/-292) | adapters | R4: upstream 쪽 + 포크 훅 재적용; upstream 조건 + `\|\| isChatReleaseEvent(event)` |
| `backend/internal/lifecycle/manager_test.go` | #74, #90 | 포크 버그 수정 (테스트) | 수정(+711/-619) | adapters | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/lifecycle/reactions.go` | #67, #86, #90 | 포크 버그 수정 | 수정(+279/-37) | adapters | R4: upstream 쪽 + 포크 훅 재적용; #89 묶음 전송·`reviewThreadResolveInstructions` 유지, 문구는 upstream "Orchestrator"; 묶음이 upstream 의 보낼 때 다시 확인(threadID)에 안 맞음 |
| `backend/internal/lifecycle/toolflight_test.go` | #74 | 포크 버그 수정 (테스트) | 수정(+174/-7) | adapters | R4: upstream 쪽 + 포크 훅 재적용 |
| `backend/internal/observe/scm/observer.go` | #57, #84 | 포크 버그 수정·포크 기능(§1.2 밖) | 수정(+577/-194) | adapters | R4: upstream 쪽 + 포크 훅 재적용; `discoverSubjects` 다시 씀: #53 retained 세션 + upstream bot 세션 분기; 증분 탐색은 upstream 쪽(포크 #83 `gitlabCIPending` 을 upstream 의 비-GitHub 상시 max-age backstop 이 대체) |
| `backend/internal/observe/scm/observer_test.go` | #84 | 포크 버그 수정 (테스트) | 수정(+1020/-58) | adapters | R4: upstream 쪽 + 포크 훅 재적용 |
| `backend/internal/ports/chat.go` | #14, #55, #58 | TDD §1.2 훅 | 수정(+177/-24) | session | R4: upstream 쪽 + 포크 훅 재적용 |
| `backend/internal/ports/outbound.go` | #66, #81 | TDD §1.2 훅·포크 버그 수정 | 수정(+152/-35) | session | R4: upstream 쪽 + 포크 훅 재적용 |
| `backend/internal/ports/scm_observations.go` | #78 | 포크 기능(§1.2 밖) | 수정(+104/-1) | session | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/ports/session.go` | #66 | 포크 버그 수정 | 수정(+128/-6) | session | R4: upstream 쪽 + 포크 훅 재적용 |
| `backend/internal/review/launcher.go` | #31, #47 | TDD §1.2 훅 | 수정(+646/-76) | api | R4: upstream 쪽 + 포크 훅 재적용; upstream 문구 + `ladoSystemText`; `endpointEnv` + `prepareIdleInvocation` |
| `backend/internal/review/prompt.go` | #52 | 포크 기능(§1.2 밖) | 수정(+78/-14) | api | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/service/chat/controller.go` | #55, #74 | 포크 버그 수정·TDD §1.2 훅 | 수정(+1376/-291) | session | R4: upstream 쪽 + 포크 훅 재적용; 메모 필드·`dispatchFenced` 유지, `withProjectMemo` 는 upstream 발췌 전달 뒤; `keepQueuedThroughHandoff` 받음 |
| `backend/internal/service/chat/controller_test.go` | #74 | 포크 버그 수정 (테스트) | 수정(+631/-27) | session | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/service/chat/export_test.go` | #55 | 포크 기능(§1.2 밖) (테스트) | 수정(+34/-1) | session | R4: upstream 쪽 + 포크 훅 재적용 |
| `backend/internal/service/chat/hibernate.go` | #55 | TDD §1.2 훅 | 수정(+288/-23) | session | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/service/chat/history.go` | #55, #68 | 포크 버그 수정·TDD §1.2 훅 | 수정(+148/-68) | session | R4: upstream 쪽 + 포크 훅 재적용; 세 곳에서 `replacement.memo = source.memo`; 포크 #68 `ActivatedChatBranch` 유지(upstream AgentSessionID 수정과 같은 뜻) |
| `backend/internal/service/chat/service.go` | #5, #13, #37, #55, #58 | TDD §1.2 훅 | 수정(+1077/-145) | session | R4: upstream 쪽 + 포크 훅 재적용; workGate·메모 필드 + upstream 필드; `ladoReadOnly`; #58 relay 이름은 upstream `SenderName` 으로(`firstNonEmpty`) |
| `backend/internal/service/chat/steer.go` | #5, #55 | TDD §1.2 훅 | 수정(+276/-87) | session | 자동 병합 + 컴파일 수정(4단계); `sendLocked(..., nil, nil)` |
| `backend/internal/service/importer/importer.go` | #81 | 포크 기능(§1.2 밖) | 수정(+19/-19) | adapters | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/service/pr/action_service.go` | #31, #78 | TDD §1.2 훅 | 수정(+684/-40) | adapters | R4: upstream 쪽 + 포크 훅 재적용; MergeQueue 확인 → `ladoMerge.authorizeFresh` → `noChecksSettled` → `mergeBlockersWith(fresh, review, noChecks)` |
| `backend/internal/service/pr/errors.go` | #78 | 포크 기능(§1.2 밖) | 수정(+33/-5) | adapters | R4: upstream 쪽 + 포크 훅 재적용 |
| `backend/internal/service/project/clone.go` | #6 | TDD §1.2 훅 | 수정(+252/-28) | adapters | R4: upstream 쪽 + 포크 훅 재적용; upstream 재시도 루프 + `in.GitConfig` 의 `--config` 쌍 |
| `backend/internal/service/project/dto.go` | #6 | TDD §1.2 훅 | 수정(+56/-0) | adapters | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/service/project/store.go` | #6 | TDD §1.2 훅 | 수정(+1/-0) | adapters | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/service/review/review.go` | #52 | 포크 기능(§1.2 밖) | 수정(+255/-93) | session | R4: upstream 쪽 + 포크 훅 재적용; upstream reviewRefresher + 포크 `postGitLabReview` |
| `backend/internal/service/session/claim_pr.go` | #52 | 포크 기능(§1.2 밖) | 수정(+257/-23) | adapters | R4: upstream 쪽 + 포크 훅 재적용; `normalizePRRefWith(ref, claimOrigin, s.originRepo)` |
| `backend/internal/service/session/pr_files.go` | #52 | 포크 기능(§1.2 밖) | 수정(+32/-13) | adapters | R4: upstream 쪽 + 포크 훅 재적용; upstream 패키지 함수 `remoteURLMatchesPR` + 포크 SSH 포트 메서드 |
| `backend/internal/service/session/service.go` | #81, #111 | 포크 버그 수정·TDD §1.2 훅 | 수정(+1174/-186) | adapters | R4: upstream 쪽 + 포크 훅 재적용; `readinessReason`·`RetryAt` + upstream `deriveStatus`·statusObserver |
| `backend/internal/service/session/status_readiness_test.go` | #111 | 포크 버그 수정 (테스트) | 그대로 | adapters | 포크 쪽 그대로(upstream 안 바꿈) |
| `backend/internal/session_manager/agent_switching.go` | #13, #14 | TDD §1.2 훅 | 삭제 | session | 삭제 수용(R3); LADO 게이트·`safeNativeTranscriptPath`·프롬프트 harness 훅은 session 파트가 새 전환 경로로 옮김 |
| `backend/internal/session_manager/agent_switching_chat.go` | #14, #47 | TDD §1.2 훅 | 삭제 | session | 삭제 수용(R3); LADO 훅은 session 파트가 새 전환 경로로 옮김 |
| `backend/internal/session_manager/chat_spawn.go` | #14, #47, #68 | 포크 버그 수정·TDD §1.2 훅 | 수정(+282/-58) | session | R4: upstream 쪽 + 포크 훅 재적용; upstream fork 필드 + `additionalDirectories`·`mcpServers`; restore 는 `ladoChatDirectories`, `chatMCPServers` 에 workspace 인자 |
| `backend/internal/session_manager/chat_spawn_async.go` | #81 | 포크 기능(§1.2 밖) | 수정(+165/-84) | session | R4: upstream 쪽 + 포크 훅 재적용; `ladoProvisionError(cause)` 뒤 upstream SetupStepError·ProjectNotARepo |
| `backend/internal/session_manager/interface_transition.go` | #13, #68 | 포크 버그 수정·TDD §1.2 훅 | 수정(+440/-85) | session | R4: upstream 쪽 + 포크 훅 재적용; `nativeHistoryExists` 를 upstream 서명(bool, error)에 맞춤 |
| `backend/internal/session_manager/manager.go` | #5, #8, #13, #14, #45, #47, #54, #55, #66, #81, #111 | 포크 버그 수정·TDD §1.2 훅 | 수정(+3281/-931) | session | R4: upstream 쪽 + 포크 훅 재적용; Spawn 은 upstream 서명에 `authorizeLadoSpawn`(isBotSpawn 앞); 작업 공간 설정에 자산·재사용 브랜치; Restore·Resume 게이트; 시작 재연결은 upstream `retryChats` + #109 reconnects 둘 다; 프롬프트 harness·설정 홈·메모 훅 유지 |
| `backend/internal/session_manager/manager_test.go` | #55, #66, #86 | 포크 버그 수정·포크 기능(§1.2 밖) (테스트) | 수정(+2151/-173) | session | R4: upstream 쪽 + 포크 훅 재적용 |
| `backend/internal/session_manager/prompt.go` | #54, #55, #86 | 포크 버그 수정·TDD §1.2 훅 | 수정(+355/-110) | session | R4: upstream 쪽 + 포크 훅 재적용; `ProjectMemoPath`·`LadoOrchestrator` + upstream `TimeZone`·`AdditionalSections`; 링크 덩어리는 upstream 쪽 |
| `backend/internal/session_manager/prompt_test.go` | #54, #55 | 포크 기능(§1.2 밖) (테스트) | 수정(+185/-36) | session | R4: upstream 쪽 + 포크 훅 재적용 |
| `backend/internal/session_manager/status_readiness.go` | #111 | 포크 버그 수정 | 수정(+3/-0) | session | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/skillassets/skillassets.go` | #14 | TDD §1.2 훅 | 수정(+46/-10) | session | R4: upstream 쪽 + 포크 훅 재적용; `Files()` + upstream Install 주석 |
| `backend/internal/skillassets/skillassets_test.go` | #86, #94 | 포크 기능(§1.2 밖)·포크 버그 수정 (테스트) | 수정(+199/-15) | session | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/skillassets/using-ao/SKILL.md` | #86, #94 | 포크 기능(§1.2 밖)·포크 버그 수정 | 수정(+48/-20) | session | R7: upstream 쪽 + 포크 줄 |
| `backend/internal/skillassets/using-ao/references.md` | #86, #94 | 포크 기능(§1.2 밖)·포크 버그 수정 | 수정(+14/-8) | session | R7: upstream 쪽 + 포크 줄 |
| `backend/internal/storage/sqlite/db.go` | #4 | TDD §1.2 훅 | 수정(+613/-205) | storage | R4: upstream 쪽 + 포크 훅 재적용; `dropLadoCDCTriggers` 를 upstream `prepareTimestampSchemaMigration` 앞에 |
| `backend/internal/storage/sqlite/gen/conversations.sql.go` | #68 | 포크 버그 수정 | 수정(+2087/-163) | merge(R2 재생성) | R2: upstream 쪽 받고 `npm run sqlc`·`npm run api` 로 다시 만듦 |
| `backend/internal/storage/sqlite/gen/models.go` | #4, #5, #6, #8, #11, #13, #14, #31, #37, #38, #43, #47, #57, #58, #70, #77, #88, #93, #94, #98, #108, #112 | 포크 기능(§1.2 밖)·포크 버그 수정 | 수정(+460/-95) | merge(R2 재생성) | 자동 병합 + 컴파일 수정(4단계) |
| `backend/internal/storage/sqlite/gen/sessions.sql.go` | #68 | 포크 버그 수정 | 수정(+962/-86) | merge(R2 재생성) | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/storage/sqlite/migrate_burned_versions_test.go` | #111 | 포크 버그 수정 (테스트) | 수정(+149/-1) | storage | R4: upstream 쪽 + 포크 훅 재적용 |
| `backend/internal/storage/sqlite/queries/conversations.sql` | #68 | 포크 버그 수정 | 수정(+849/-54) | storage | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/storage/sqlite/queries/sessions.sql` | #68 | 포크 버그 수정 | 수정(+223/-30) | storage | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/storage/sqlite/store/conversation_store.go` | #68 | 포크 버그 수정 | 수정(+2117/-385) | storage | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/internal/storage/sqlite/store/session_interface_transition_store.go` | #68 | 포크 버그 수정 | 수정(+184/-59) | storage | 자동 병합 + 컴파일 수정(4단계); fmt.Errorf → errors.Errorf |
| `backend/internal/telemetrymeta/cli.go` | #37 | TDD §1.2 훅 | 수정(+195/-103) | api | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/pkg/agentcreds/resolve.go` | #14 | TDD §1.2 훅 | 수정(+13/-8) | adapters | 자동 병합(포크 줄 + upstream 쪽) |
| `backend/sqlc.yaml` | #4 | TDD §1.2 훅 | 수정(+74/-75) | storage | 자동 병합(포크 줄 + upstream 쪽) |
| `cloud/Dockerfile` | #102 | 포크 버그 수정 | 삭제 | merge(R3 삭제 수용) | 삭제 수용(R3); upstream 이 cloud/ 를 공개 저장소에서 뺌(#102 Debian 고정은 같이 사라짐) |
| `desktop-version-floor.json` | #2 | 배포 기본값 | 그대로 | merge | 포크 쪽 그대로(upstream 안 바꿈) |
| `docs/architecture.md` | #74 | 문서 | 수정(+251/-23) | merge(R7 문서) | R7: upstream 쪽 + 포크 줄 |
| `frontend/e2e/support/fake-bridge.ts` | #3, #8, #11, #13, #14, #31, #45, #98 | TDD §1.2 훅 | 수정(+426/-21) | 통합 | 자동 병합(포크 줄 + upstream 쪽) |
| `frontend/forge.config.ts` | #2 | 배포 기본값 | 수정(+138/-12) | 통합 | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: 통합 |
| `frontend/scripts/mac-differential-v2.test.mjs` | #2 | 배포 기본값 (테스트) | 그대로 | merge | 포크 쪽 그대로(upstream 안 바꿈) |
| `frontend/scripts/sync-tray-catalog.mjs` | #8, #11, #13, #14, #31, #45, #57, #63, #70, #78, #98 | TDD §1.2 훅·포크 버그 수정 | 수정(+13/-2) | 통합 | R5: upstream 쪽(포크 변경 남지 않음); 훅 확인·재적용: 통합 |
| `frontend/src/api/schema.ts` | #5, #6, #8, #11, #13, #14, #31, #37, #38, #43, #45, #47, #52, #55, #56, #57, #58, #62, #63, #70, #76, #77, #78, #81, #86, #88, #93, #94, #98, #108, #111, #112, #117 | 포크 기능(§1.2 밖)·포크 버그 수정 | 수정(+25926/-7610) | merge(R2 재생성) | R2: upstream 쪽 받고 `npm run sqlc`·`npm run api` 로 다시 만듦 |
| `frontend/src/docs/content/configuration/projects.mdx` | #81 | 문서 | 수정(+27/-16) | merge(R7 문서) | 자동 병합(포크 줄 + upstream 쪽) |
| `frontend/src/docs/content/dashboard.mdx` | #45 | 문서 | 수정(+10/-12) | merge(R7 문서) | R7: upstream 쪽 + 포크 절("Claude commands in Chat") |
| `frontend/src/main.ts` | #2, #3, #7, #8 | TDD §1.2 훅·배포 기본값 | 수정(+2792/-492) | fe | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: fe |
| `frontend/src/main/daemon-owner.ts` | #2 | 배포 기본값 | 그대로 | fe | 포크 쪽 그대로(upstream 안 바꿈) |
| `frontend/src/main/desktop-version-floor.ts` | #2 | 배포 기본값 | 수정(+40/-20) | fe | 자동 병합(포크 줄 + upstream 쪽) |
| `frontend/src/main/feature-builds.ts` | #2 | 배포 기본값 | 그대로 | fe | 포크 쪽 그대로(upstream 안 바꿈) |
| `frontend/src/main/mac-differential-v2-protocol.ts` | #2 | 배포 기본값 | 그대로 | fe | 포크 쪽 그대로(upstream 안 바꿈) |
| `frontend/src/main/notification-signals.test.ts` | #47 | 포크 기능(§1.2 밖) (테스트) | 수정(+74/-1) | fe | R5: upstream 쪽(포크 변경 남지 않음); 훅 확인·재적용: fe |
| `frontend/src/main/tray-catalog.generated.ts` | #7, #8, #11, #13, #14, #31, #45, #57, #63, #70, #78, #98 | 포크 기능(§1.2 밖)·포크 버그 수정·배포 기본값 | 수정(+86/-26) | 통합(R2 재생성) | R2: upstream 쪽 받고 `npm run sqlc`·`npm run api` 로 다시 만듦 |
| `frontend/src/main/ui-settings.test.ts` | #7 | 배포 기본값 (테스트) | 수정(+5/-0) | fe | 자동 병합(포크 줄 + upstream 쪽) |
| `frontend/src/main/ui-settings.ts` | #7 | 배포 기본값 | 그대로 | fe | 포크 쪽 그대로(upstream 안 바꿈) |
| `frontend/src/preload.ts` | #3, #8, #11, #13, #14, #31, #45, #98 | TDD §1.2 훅 | 수정(+516/-35) | fe | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: fe |
| `frontend/src/renderer/components/CommandPalette.tsx` | #6 | TDD §1.2 훅 | 수정(+1262/-285) | feboard | R5: upstream 쪽(포크 변경 남지 않음); 훅 확인·재적용: feboard |
| `frontend/src/renderer/components/CreateProjectFlow.test.tsx` | #81 | 포크 기능(§1.2 밖) (테스트) | 수정(+728/-137) | feboard | 자동 병합(포크 줄 + upstream 쪽) |
| `frontend/src/renderer/components/CreateProjectFlow.tsx` | #6, #81 | TDD §1.2 훅 | 수정(+556/-676) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard |
| `frontend/src/renderer/components/GlobalNewTaskDialog.test.tsx` | #14 | 포크 기능(§1.2 밖) (테스트) | 삭제 | feboard | 삭제 수용(R3); feboard 가 새 진입점 테스트로 옮김 |
| `frontend/src/renderer/components/GlobalNewTaskDialog.tsx` | #6, #14 | TDD §1.2 훅 | 삭제 | feboard | 삭제 수용(R3); `onIssueTasksCreated`·`initialPrompt` 훅은 feboard 가 새 진입점으로 옮김 |
| `frontend/src/renderer/components/GlobalSettingsForm.test.tsx` | #2, #11, #13, #14, #112, #118 | TDD §1.2 훅·배포 기본값 (테스트) | 수정(+264/-142) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard |
| `frontend/src/renderer/components/HomePage.tsx` | #2 | 배포 기본값 | 수정(+67/-58) | feboard | R5: upstream 쪽(포크 변경 남지 않음); 훅 확인·재적용: feboard |
| `frontend/src/renderer/components/MarkdownEditor.tsx` | #14 | TDD §1.2 훅 | 수정(+2/-2) | feboard | 자동 병합(포크 줄 + upstream 쪽) |
| `frontend/src/renderer/components/NewTaskDialog.tsx` | #6, #14 | TDD §1.2 훅 | 수정(+24/-119) | feboard | 자동 병합(포크 줄 + upstream 쪽) |
| `frontend/src/renderer/components/ProjectScriptsSettings.tsx` | #81 | 포크 기능(§1.2 밖) | 수정(+156/-30) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard |
| `frontend/src/renderer/components/SessionInspector.tsx` | #13 | TDD §1.2 훅 | 수정(+2035/-1099) | feboard | R5: upstream 쪽(포크 변경 남지 않음); 훅 확인·재적용: feboard |
| `frontend/src/renderer/components/SessionsBoard.tsx` | #6, #8, #72 | TDD §1.2 훅 | 수정(+273/-227) | feboard | 자동 병합(포크 줄 + upstream 쪽) |
| `frontend/src/renderer/components/SessionsBoardAdapters.tsx` | #13 | TDD §1.2 훅 | 수정(+625/-90) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard |
| `frontend/src/renderer/components/SettingsDialog.test.tsx` | #13, #14, #55, #112 | TDD §1.2 훅 (테스트) | 수정(+419/-94) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard |
| `frontend/src/renderer/components/SettingsDialog.tsx` | #11, #13, #55 | TDD §1.2 훅 | 수정(+420/-114) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard |
| `frontend/src/renderer/components/TaskComposer.test.tsx` | #6 | 포크 기능(§1.2 밖) (테스트) | 수정(+3044/-74) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard |
| `frontend/src/renderer/components/TaskComposer.tsx` | #6, #14 | TDD §1.2 훅 | 수정(+1400/-422) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard |
| `frontend/src/renderer/components/chat/ChatCompaction.test.tsx` | #45 | 포크 기능(§1.2 밖) (테스트) | 수정(+250/-13) | feboard | 자동 병합(포크 줄 + upstream 쪽) |
| `frontend/src/renderer/components/chat/ChatComposer.test.tsx` | #45, #55 | 포크 기능(§1.2 밖) (테스트) | 수정(+1588/-63) | feboard | R5: upstream 쪽(포크 변경 남지 않음); 훅 확인·재적용: feboard |
| `frontend/src/renderer/components/chat/ChatComposer.tsx` | #45, #55 | TDD §1.2 훅 | 수정(+1772/-360) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard |
| `frontend/src/renderer/components/chat/ChatTimelineItems.tsx` | #45, #58, #112 | TDD §1.2 훅 | 수정(+3526/-922) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard |
| `frontend/src/renderer/components/chat/ChatWorkspace.test.tsx` | #55, #74, #111 | 포크 버그 수정·포크 기능(§1.2 밖) (테스트) | 수정(+3960/-317) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard |
| `frontend/src/renderer/components/chat/ChatWorkspace.tsx` | #45, #55, #74, #111, #112 | TDD §1.2 훅·포크 버그 수정 | 수정(+5755/-1054) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard |
| `frontend/src/renderer/components/chat/ComposerEditor.tsx` | #45 | TDD §1.2 훅 | 수정(+1016/-54) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard |
| `frontend/src/renderer/components/chat/ComposerSuggestMenu.tsx` | #45 | TDD §1.2 훅 | 수정(+134/-132) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard |
| `frontend/src/renderer/components/chat/SessionChatSurface.test.tsx` | #45, #55, #111 | 포크 버그 수정·포크 기능(§1.2 밖) (테스트) | 수정(+1910/-809) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard |
| `frontend/src/renderer/components/chat/SessionChatSurface.tsx` | #45, #55, #111 | 포크 버그 수정·TDD §1.2 훅 | 수정(+869/-425) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard |
| `frontend/src/renderer/components/chat/composerSuggest.test.ts` | #45 | 포크 기능(§1.2 밖) (테스트) | 수정(+110/-1) | feboard | 자동 병합(포크 줄 + upstream 쪽) |
| `frontend/src/renderer/components/chat/composerSuggest.ts` | #45 | TDD §1.2 훅 | 수정(+152/-8) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard |
| `frontend/src/renderer/components/settings/GeneralSettingsSection.tsx` | #3, #45, #80, #118 | TDD §1.2 훅 | 수정(+556/-93) | fe | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: fe |
| `frontend/src/renderer/components/settings/ReportProblemContent.tsx` | #2 | 배포 기본값 | 수정(+41/-224) | fe | R5: upstream 쪽(포크 변경 남지 않음); 훅 확인·재적용: fe |
| `frontend/src/renderer/components/settings/settingsCatalog.tsx` | #11, #13, #14, #112 | TDD §1.2 훅 | 수정(+102/-22) | fe | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: fe |
| `frontend/src/renderer/hooks/useConversation.test.tsx` | #45, #55, #74 | 포크 버그 수정·포크 기능(§1.2 밖) (테스트) | 수정(+1891/-39) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard |
| `frontend/src/renderer/hooks/useConversation.ts` | #45, #55, #74 | 포크 버그 수정·TDD §1.2 훅 | 수정(+1626/-156) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard |
| `frontend/src/renderer/hooks/useConversationConnecting.test.tsx` | #74 | 포크 버그 수정 (테스트) | 수정(+15/-3) | feboard | 자동 병합(포크 줄 + upstream 쪽) |
| `frontend/src/renderer/hooks/useWorkspaceQuery.test.tsx` | #111 | 포크 버그 수정 (테스트) | 수정(+507/-41) | feboard | 자동 병합(포크 줄 + upstream 쪽) |
| `frontend/src/renderer/hooks/useWorkspaceQuery.ts` | #111 | 포크 버그 수정 | 수정(+833/-91) | feboard | 자동 병합(포크 줄 + upstream 쪽) |
| `frontend/src/renderer/i18n/de.json` | #3, #6, #8, #11, #13, #14, #31, #37, #38, #43, #45, #47, #55, #56, #57, #58, #62, #63, #66, #70, #72, #76, #77, #78, #80, #81, #82, #86, #88, #93, #94, #98, #108, #111, #112, #117, #118 | 포크 기능(§1.2 밖)·포크 버그 수정 | 수정(+4494/-648) | fe | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: fe |
| `frontend/src/renderer/i18n/en.json` | #3, #6, #8, #11, #13, #14, #31, #37, #38, #43, #45, #47, #55, #56, #57, #58, #62, #63, #66, #70, #72, #76, #77, #78, #80, #81, #82, #86, #88, #93, #94, #98, #108, #111, #112, #117, #118 | 포크 기능(§1.2 밖)·포크 버그 수정 | 수정(+4486/-641) | fe | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: fe |
| `frontend/src/renderer/i18n/es.json` | #3, #6, #8, #11, #13, #14, #31, #37, #38, #43, #45, #47, #55, #56, #57, #58, #62, #63, #66, #70, #72, #76, #77, #78, #80, #81, #82, #86, #88, #93, #94, #98, #108, #111, #112, #117, #118 | 포크 기능(§1.2 밖)·포크 버그 수정 | 수정(+4678/-652) | fe | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: fe |
| `frontend/src/renderer/i18n/fr.json` | #3, #6, #8, #11, #13, #14, #31, #37, #38, #43, #45, #47, #55, #56, #57, #58, #62, #63, #66, #70, #72, #76, #77, #78, #80, #81, #82, #86, #88, #93, #94, #98, #108, #111, #112, #117, #118 | 포크 기능(§1.2 밖)·포크 버그 수정 | 수정(+4678/-652) | fe | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: fe |
| `frontend/src/renderer/i18n/ja.json` | #3, #6, #8, #11, #13, #14, #31, #37, #38, #43, #45, #47, #55, #56, #57, #58, #62, #63, #66, #70, #72, #76, #77, #78, #80, #81, #82, #86, #88, #93, #94, #98, #108, #111, #112, #117, #118 | 포크 기능(§1.2 밖)·포크 버그 수정 | 수정(+4481/-635) | fe | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: fe |
| `frontend/src/renderer/i18n/ko.json` | #3, #6, #7, #8, #11, #13, #14, #31, #37, #38, #43, #45, #47, #55, #56, #57, #58, #62, #63, #66, #70, #72, #76, #77, #78, #80, #81, #82, #86, #88, #93, #94, #98, #108, #111, #112, #117, #118 | TDD §1.2 훅·포크 버그 수정·배포 기본값 | 수정(+4481/-635) | fe | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: fe |
| `frontend/src/renderer/i18n/pt-BR.json` | #3, #6, #8, #11, #13, #14, #31, #37, #38, #43, #45, #47, #55, #56, #57, #58, #62, #63, #66, #70, #72, #76, #77, #78, #80, #81, #82, #86, #88, #93, #94, #98, #108, #111, #112, #117, #118 | 포크 기능(§1.2 밖)·포크 버그 수정 | 수정(+4681/-655) | fe | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: fe |
| `frontend/src/renderer/i18n/zh-CN.json` | #3, #6, #8, #11, #13, #14, #31, #37, #38, #43, #45, #47, #55, #56, #57, #58, #62, #63, #66, #70, #72, #76, #77, #78, #80, #81, #82, #86, #88, #93, #94, #98, #108, #111, #112, #117, #118 | 포크 기능(§1.2 밖)·포크 버그 수정 | 수정(+4484/-638) | fe | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: fe |
| `frontend/src/renderer/lib/bridge.ts` | #3, #8, #11, #13, #14, #31, #45, #98 | TDD §1.2 훅 | 수정(+227/-16) | fe | 자동 병합(포크 줄 + upstream 쪽) |
| `frontend/src/renderer/lib/event-transport.test.ts` | #6, #8, #11, #13, #47, #74 | 포크 버그 수정·포크 기능(§1.2 밖) (테스트) | 수정(+547/-105) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard |
| `frontend/src/renderer/lib/event-transport.ts` | #6, #8, #11, #13, #47 | TDD §1.2 훅 | 수정(+379/-177) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard |
| `frontend/src/renderer/lib/report-problem.test.ts` | #2 | 배포 기본값 (테스트) | 수정(+115/-174) | feboard | R5: upstream 쪽(포크 변경 남지 않음); 훅 확인·재적용: feboard |
| `frontend/src/renderer/lib/report-problem.ts` | #2 | 배포 기본값 | 수정(+99/-141) | feboard | R5: upstream 쪽(포크 변경 남지 않음); 훅 확인·재적용: feboard |
| `frontend/src/renderer/lib/telemetry.init.test.ts` | #2 | 배포 기본값 (테스트) | 수정(+929/-2) | feboard | 자동 병합(포크 줄 + upstream 쪽) |
| `frontend/src/renderer/stores/ui-store.test.ts` | #112 | 포크 기능(§1.2 밖) (테스트) | 수정(+786/-4) | fe | 자동 병합(포크 줄 + upstream 쪽) |
| `frontend/src/renderer/stores/ui-store.ts` | #11, #13, #14, #55, #112 | TDD §1.2 훅 | 수정(+1012/-69) | fe | R5: upstream 쪽(포크 변경 남지 않음); 훅 확인·재적용: fe |
| `frontend/src/renderer/test/setup.ts` | #3, #8, #11, #13, #14, #31, #45, #98 | TDD §1.2 훅 | 수정(+260/-33) | feboard | 자동 병합(포크 줄 + upstream 쪽) |
| `frontend/src/renderer/types/conversation.ts` | #45, #112 | TDD §1.2 훅 | 수정(+366/-36) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard |
| `frontend/src/renderer/types/workspace.ts` | #111 | 포크 버그 수정 | 수정(+321/-47) | feboard | 자동 병합(포크 줄 + upstream 쪽) |
| `frontend/src/shared/posthog-config.ts` | #2 | 배포 기본값 | 수정(+1/-1) | fe | R5: upstream 쪽(포크 변경 남지 않음); 훅 확인·재적용: fe |
| `frontend/src/shared/sentry-config.ts` | #2 | 배포 기본값 | 수정(+62/-13) | fe | R5: upstream 쪽(포크 변경 남지 않음); 훅 확인·재적용: fe |
| `packages/product-ui/src/SessionsBoardView.test.tsx` | #6, #8, #72 | 포크 기능(§1.2 밖) (테스트) | 수정(+350/-92) | feboard | 자동 병합(포크 줄 + upstream 쪽) |
| `packages/product-ui/src/SessionsBoardView.tsx` | #6, #8, #72 | TDD §1.2 훅 | 수정(+322/-239) | feboard | 자동 병합(포크 줄 + upstream 쪽) |
| `translations/README.ko.md` | #9 | 문서 | 수정(+111/-119) | merge(R7 문서) | 자동 병합(포크 줄 + upstream 쪽) |

### 포크가 더한 lado 접두어 없는 파일 (176)

| 파일 | 포크 커밋(PR) | 종류 | upstream 쪽 | 맡을 파트 | 처리(3단계) |
|---|---|---|---|---|---|
| `.github/scripts/sqlite-race-shard.sh` | #100 | CI | 없음(포크만) | merge | 삭제(5단계): upstream storage-race 로 대체 |
| `.github/sqlite-race-weights.tsv` | #100 | CI | 없음(포크만) | merge | 삭제(5단계): upstream storage-race 로 대체 |
| `backend/internal/adapters/agent/binaryutil/cached.go` | #47 | 포크 기능(§1.2 밖) | 없음(포크만) | adapters | 포크 파일 그대로 |
| `backend/internal/adapters/agent/claudecode/binary_cache_test.go` | #47 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | adapters | 포크 파일 그대로 |
| `backend/internal/adapters/chatdriver/acp/resume_fresh_preamble_test.go` | #68 | 포크 버그 수정 (테스트) | 없음(포크만) | adapters | 포크 파일 그대로 |
| `backend/internal/adapters/scm/gitlab/ci_observe_test.go` | #78, #84 | 포크 버그 수정·포크 기능(§1.2 밖) (테스트) | 없음(포크만) | adapters | 포크 파일 그대로 |
| `backend/internal/adapters/scm/gitlab/observer_provider_ssh_test.go` | #52 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | adapters | 포크 파일 그대로 |
| `backend/internal/adapters/scm/gitlab/provider_hosts_test.go` | #80 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | adapters | 포크 파일 그대로 |
| `backend/internal/adapters/scm/gitlab/review_post.go` | #52 | 포크 기능(§1.2 밖) | 없음(포크만) | adapters | 포크 파일 그대로 |
| `backend/internal/adapters/scm/gitlab/review_post_test.go` | #52 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | adapters | 포크 파일 그대로 |
| `backend/internal/adapters/scm/multi/review_post_test.go` | #52 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | adapters | 포크 파일 그대로 |
| `backend/internal/adapters/tracker/gitlab/tracker_hosts_test.go` | #80 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | adapters | 포크 파일 그대로 |
| `backend/internal/adapters/workspace/gitworktree/workspace_reuse_branch_test.go` | #66 | 포크 버그 수정 (테스트) | 없음(포크만) | adapters | 포크 파일 그대로 |
| `backend/internal/cli/doctor_lado_test.go` | #52 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | api | 포크 파일 그대로 |
| `backend/internal/cli/review_gitlab_test.go` | #52 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | api | 포크 파일 그대로 |
| `backend/internal/domain/pr_test.go` | #78 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | api | 포크 파일 그대로 |
| `backend/internal/domain/repository_identity_ssh_test.go` | #52 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | api | 포크 파일 그대로 |
| `backend/internal/domain/session_owner_test.go` | #68 | 포크 버그 수정 (테스트) | 없음(포크만) | api | 포크 파일 그대로 |
| `backend/internal/gitlfs/gitlfs.go` | #81 | 포크 기능(§1.2 밖) | 없음(포크만) | 통합(파트 경로 밖, upstream 에 없음) | 포크 파일 그대로 |
| `backend/internal/gitlfs/gitlfs_test.go` | #81 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | 통합(파트 경로 밖, upstream 에 없음) | 포크 파일 그대로 |
| `backend/internal/httpd/controllers/conversation_clear_test.go` | #45, #55 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | api | 포크 파일 그대로 |
| `backend/internal/httpd/controllers/conversations_retention_test.go` | #112 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | api | 포크 파일 그대로 |
| `backend/internal/httpd/controllers/project_memo.go` | #55 | 포크 기능(§1.2 밖) | 없음(포크만) | api | 포크 파일 그대로 |
| `backend/internal/httpd/controllers/project_memo_test.go` | #55 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | api | 포크 파일 그대로 |
| `backend/internal/httpd/controllers/prs_lado_test.go` | #31, #78 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | api | 포크 파일 그대로 |
| `backend/internal/httpd/project_memo_service.go` | #55 | 포크 기능(§1.2 밖) | 없음(포크만) | api | 포크 파일 그대로 |
| `backend/internal/httpd/project_memo_test.go` | #55 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | api | 포크 파일 그대로 |
| `backend/internal/lifecycle/review_comment_batch_test.go` | #90 | 포크 버그 수정 (테스트) | 없음(포크만) | adapters | 포크 파일 그대로 |
| `backend/internal/lifecycle/review_reply_filter.go` | #67 | 포크 버그 수정 | 없음(포크만) | adapters | 포크 파일 그대로 |
| `backend/internal/lifecycle/review_reply_filter_test.go` | #67, #90 | 포크 버그 수정 (테스트) | 없음(포크만) | adapters | 포크 파일 그대로 |
| `backend/internal/lifecycle/review_resolve_message_test.go` | #86, #90 | 포크 버그 수정 (테스트) | 없음(포크만) | adapters | 포크 파일 그대로 |
| `backend/internal/observe/scm/observer_gitlab_ssh_test.go` | #52 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | adapters | 포크 파일 그대로 |
| `backend/internal/observe/scm/observer_retained_test.go` | #57 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | adapters | 포크 파일 그대로 |
| `backend/internal/ports/scm_review_post.go` | #52 | 포크 기능(§1.2 밖) | 없음(포크만) | session | 포크 파일 그대로 |
| `backend/internal/projectmemo/clear_outcome.go` | #55 | 포크 기능(§1.2 밖) | 없음(포크만) | 통합(파트 경로 밖, upstream 에 없음) | 포크 파일 그대로 |
| `backend/internal/projectmemo/projectmemo.go` | #55 | 포크 기능(§1.2 밖) | 없음(포크만) | 통합(파트 경로 밖, upstream 에 없음) | 포크 파일 그대로 |
| `backend/internal/projectmemo/projectmemo_test.go` | #55 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | 통합(파트 경로 밖, upstream 에 없음) | 포크 파일 그대로 |
| `backend/internal/review/prompt_gitlab_test.go` | #52 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | api | 포크 파일 그대로 |
| `backend/internal/review/trigger_gitlab_test.go` | #52 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | api | 포크 파일 그대로 |
| `backend/internal/service/agent/launch_preflight.go` | #47 | 포크 기능(§1.2 밖) | 없음(포크만) | session | 포크 파일 그대로 |
| `backend/internal/service/agent/launch_preflight_test.go` | #47 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | session | 포크 파일 그대로 |
| `backend/internal/service/agentaccounts/fingerprint.go` | #94 | 포크 기능(§1.2 밖) | 없음(포크만) | session | 포크 파일 그대로 |
| `backend/internal/service/agentaccounts/fingerprint_test.go` | #94 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | session | 포크 파일 그대로 |
| `backend/internal/service/chat/clear.go` | #45, #55, #68 | 포크 버그 수정·TDD §1.2 훅 | 없음(포크만) | session | 포크 파일 + 컴파일 수정(4단계); upstream `newController` 새 서명에 맞춤 |
| `backend/internal/service/chat/clear_memo.go` | #55 | TDD §1.2 훅 | 없음(포크만) | session | 포크 파일 + 컴파일 수정(4단계); `sendLocked(..., nil, nil)` |
| `backend/internal/service/chat/clear_memo_test.go` | #55 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | session | 포크 파일 그대로 |
| `backend/internal/service/chat/clear_repeat_test.go` | #68 | 포크 버그 수정 (테스트) | 없음(포크만) | session | 포크 파일 그대로 |
| `backend/internal/service/chat/clear_test.go` | #45 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | session | 포크 파일 그대로 |
| `backend/internal/service/chat/fresh_if_missing_cleared_branch_test.go` | #68 | 포크 버그 수정 (테스트) | 없음(포크만) | session | 포크 파일 그대로 |
| `backend/internal/service/chat/project_memo.go` | #55 | TDD §1.2 훅 | 없음(포크만) | session | 포크 파일 그대로 |
| `backend/internal/service/review/gitlab_post.go` | #52 | 포크 기능(§1.2 밖) | 없음(포크만) | session | 포크 파일 그대로 |
| `backend/internal/service/review/gitlab_post_test.go` | #52 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | session | 포크 파일 그대로 |
| `backend/internal/service/session/claim_ssh_port_test.go` | #52 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | adapters | 포크 파일 그대로 |
| `backend/internal/service/session/pr_files_ssh_port_test.go` | #52 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | adapters | 포크 파일 그대로 |
| `backend/internal/session_manager/chat_cleared_branch.go` | #68 | 포크 버그 수정 | 없음(포크만) | session | 포크 파일 그대로 |
| `backend/internal/session_manager/chat_resume_cleared_branch_test.go` | #68 | 포크 버그 수정 (테스트) | 없음(포크만) | session | 포크 파일 그대로 |
| `backend/internal/session_manager/startup_reconnect_retry.go` | #111 | 포크 버그 수정 | 없음(포크만) | session | 포크 파일 그대로 |
| `backend/internal/session_manager/startup_reconnect_retry_test.go` | #111 | 포크 버그 수정 (테스트) | 없음(포크만) | session | 포크 파일 그대로 |
| `backend/internal/skillassets/using-ao/commands/pr.md` | #86 | 포크 버그 수정 | 없음(포크만) | session | 포크 파일 그대로 |
| `backend/internal/storage/sqlite/migrate_conversation_turn_indexes_test.go` | #111 | 포크 버그 수정 (테스트) | 없음(포크만) | storage | 포크 파일 그대로 |
| `backend/internal/storage/sqlite/migrations/0216_conversation_turn_lookup_indexes.sql` | #111 | 포크 버그 수정 | 없음(포크만) | storage | 포크 파일 그대로 |
| `backend/internal/storage/sqlite/store/branch_owner_sync_test.go` | #68 | 포크 버그 수정 (테스트) | 없음(포크만) | storage | 포크 파일 그대로 |
| `backend/internal/storage/sqlite/store/cleared_branch_provider_test.go` | #68 | 포크 버그 수정 (테스트) | 없음(포크만) | storage | 포크 파일 그대로 |
| `backend/internal/storage/sqlite/store/conversation_query_plan_norace_test.go` | #111 | 포크 버그 수정 (테스트) | 없음(포크만) | storage | 포크 파일 그대로 |
| `backend/internal/storage/sqlite/store/conversation_query_plan_race_test.go` | #111 | 포크 버그 수정 (테스트) | 없음(포크만) | storage | 포크 파일 그대로 |
| `backend/internal/storage/sqlite/store/conversation_query_plan_test.go` | #111 | 포크 버그 수정 (테스트) | 없음(포크만) | storage | 포크 파일 그대로 |
| `frontend/src/renderer/components/WorkspaceAssetsSettings.test.tsx` | #81 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | feboard | 포크 파일 그대로 |
| `frontend/src/renderer/components/WorkspaceAssetsSettings.tsx` | #81 | 포크 기능(§1.2 밖) | 없음(포크만) | feboard | 포크 파일 그대로 |
| `frontend/src/renderer/components/chat/ChatTimelineItemsPruned.test.tsx` | #112 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | feboard | 포크 파일 그대로 |
| `frontend/src/renderer/components/chat/ChatWorkspaceClearFold.test.tsx` | #112 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | feboard | 포크 파일 그대로 |
| `frontend/src/renderer/components/chat/OriginMessage.lado.test.tsx` | #58 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | feboard | 포크 파일 그대로 |
| `frontend/src/renderer/components/chat/browserMention.test.ts` | #45 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | feboard | 포크 파일 그대로 |
| `frontend/src/renderer/components/chat/browserMention.ts` | #45 | TDD §1.2 훅 | 없음(포크만) | feboard | 포크 파일 그대로 |
| `frontend/src/renderer/components/chat/chatCommands.test.ts` | #45 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | feboard | 포크 파일 그대로 |
| `frontend/src/renderer/components/chat/chatCommands.ts` | #45 | TDD §1.2 훅 | 없음(포크만) | feboard | 포크 파일 그대로 |
| `frontend/src/renderer/components/settings/DaemonRestartRow.test.tsx` | #80 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | fe | 포크 파일 그대로 |
| `frontend/src/renderer/components/settings/DaemonRestartRow.tsx` | #80 | 포크 기능(§1.2 밖) | 없음(포크만) | fe | 포크 파일 그대로 |
| `frontend/src/renderer/components/settings/LocalSetupSection.test.tsx` | #14, #82 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | fe | 포크 파일 그대로 |
| `frontend/src/renderer/components/settings/LocalSetupSection.tsx` | #14, #82 | 포크 기능(§1.2 밖) | 없음(포크만) | fe | 포크 파일 그대로 |
| `frontend/src/renderer/components/settings/ProjectMemoSection.test.tsx` | #55 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | fe | 포크 파일 그대로 |
| `frontend/src/renderer/components/settings/ProjectMemoSection.tsx` | #55 | 포크 기능(§1.2 밖) | 없음(포크만) | fe | 포크 파일 그대로 |
| `frontend/src/renderer/components/settings/RulesSection.test.tsx` | #11, #31, #37 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | fe | 포크 파일 그대로 |
| `frontend/src/renderer/components/settings/RulesSection.tsx` | #11, #31, #37 | 포크 기능(§1.2 밖) | 없음(포크만) | fe | 포크 파일 그대로 |
| `frontend/src/renderer/components/settings/RunsSection.test.tsx` | #13, #37, #38, #47, #108 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | fe | 포크 파일 그대로 |
| `frontend/src/renderer/components/settings/RunsSection.tsx` | #13, #37, #38, #47, #108 | 포크 기능(§1.2 밖) | 없음(포크만) | fe | 포크 파일 그대로 |
| `frontend/src/renderer/hooks/useLado.ts` | #6, #8, #11, #13, #31, #38, #47, #56, #58, #70, #88, #94, #98, #108, #117 | 포크 기능(§1.2 밖) | 없음(포크만) | feboard | 포크 파일 그대로 |
| `frontend/src/renderer/hooks/useLadoChatRetention.test.tsx` | #112 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | feboard | 포크 파일 그대로 |
| `frontend/src/renderer/hooks/useLadoChatRetention.ts` | #112 | 포크 기능(§1.2 밖) | 없음(포크만) | feboard | 포크 파일 그대로 |
| `frontend/src/renderer/hooks/useLadoClaudeChrome.test.tsx` | #45 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | feboard | 포크 파일 그대로 |
| `frontend/src/renderer/hooks/useLadoClaudeChrome.ts` | #45 | TDD §1.2 훅 | 없음(포크만) | feboard | 포크 파일 그대로 |
| `frontend/src/renderer/hooks/useLadoSetup.ts` | #14 | 포크 기능(§1.2 밖) | 없음(포크만) | feboard | 포크 파일 그대로 |
| `frontend/src/renderer/hooks/useProjectMemo.ts` | #55 | 포크 기능(§1.2 밖) | 없음(포크만) | feboard | 포크 파일 그대로 |
| `frontend/src/renderer/lib/chat-clear-fold.test.ts` | #112 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | feboard | 포크 파일 그대로 |
| `frontend/src/renderer/lib/chat-clear-fold.ts` | #112 | TDD §1.2 훅 | 없음(포크만) | feboard | 포크 파일 그대로 |
| `docs/work-history/2026-1*-lado-*.md` (82개, 묶음) | #11, #13, #14, #31, #37, #38, #47, #56, #81, #117 | 문서(체인·작업 기록) | 없음(포크만, upstream 같은 경로 0개) | merge(R1 에 준해 포크 쪽) | 포크 파일 그대로(upstream 에 같은 경로 없음) |

### 병합 처리 요약 (merge 파트, 3·4단계)

명령: `git fetch upstream` 뒤 `git -c merge.renameLimit=20000 -c diff.renameLimit=20000 merge --no-ff --no-commit 117d16aa1735d9e3a14277b0a74602579182b91d`. 충돌 파일은 113개(내용 충돌과 수정/삭제 충돌, `git merge-tree --write-tree --name-only origin/main <upstream>` 으로 다시 셀 수 있다)이고 모두 위 표의 처리 열 규칙으로 풀었다. 처리 열의 말뜻:

- `자동 병합(포크 줄 + upstream 쪽)`: git 이 충돌 없이 합쳤고 결과를 고치지 않았다.
- `R4: upstream 쪽 + 포크 훅 재적용`: 충돌 덩어리마다 upstream 코드를 받고 포크 훅을 그 위에 다시 넣었다. 뒤에 붙은 메모가 훅의 새 자리다.
- `R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지`: 프런트 파일. 충돌 덩어리(40개 파일, 167곳)는 upstream 쪽만 받았다. 그 자리에 있던 포크 변경은 맡을 파트(fe·feboard·통합)가 다시 넣는다. `R5: upstream 쪽(포크 변경 남지 않음)` 은 결과가 upstream 파일과 같아 포크 변경이 하나도 남지 않은 파일이다. 맡을 파트가 먼저 볼 곳이다. 특히 `posthog-config.ts`·`sentry-config.ts` 의 #2 배포 기본값과 `sync-tray-catalog.mjs` 의 LADO 키가 여기에 든다.
- `R2`: 생성 파일. upstream 쪽을 받은 뒤 병합 결과에서 다시 만들었다(`npm run sqlc`, `npm run api:spec`, `openapi-typescript@7.4.4`). `frontend/src/main/tray-catalog.generated.ts` 는 upstream 쪽만 받았다. 통합 19단계가 `sync-tray-catalog.mjs` 를 맞춘 뒤 다시 만든다.
- `컴파일 수정(4단계)`: `go build ./...` 를 통과시키려고 고친 파일이다.

4단계 결과: `cd backend && go build ./...` 는 통과한다. 테스트 파일은 아직 컴파일되지 않는다. upstream 서명 변경(`newChatManager`, `settingsFromConfigOptions`, `ErrSwitchInProgress` 등)과 병합된 테스트 import 때문이며, 각 영역 파트가 고친다.

컴파일 때문에 merge 파트가 내린 결정:

- **#83 GitLab CI pending max-age 갱신**: upstream 이 GitHub 이 아닌 공급자에 max-age backstop 을 늘 거는 방식으로 바꿨다. 그래서 `observe/scm/observer.go` 의 증분 탐색은 upstream 쪽을 받았다. 포크의 `gitlabCIPending` 분기는 없어졌다. adapters 가 #83 점검표 행으로 확인한다.
- **`claudecode.InvalidateBinaryResolution`**: upstream 이 같은 이름·같은 뜻의 메서드를 더했다. 그래서 포크 쪽(`install.go`)을 지웠다.
- **#22 작업 공간 자산 복사**: upstream #8701 이 자산 복사를 지웠다. 포크 기능이라 `ladoCopyWorkspaceAssets` 와 `WorkspaceProjectConfig.Assets` 는 남겼다. 수집 루프에는 TODO 가 있다(아래 표).
- **#109 시작 재연결 재시도**: upstream 의 시작 채팅 재시도(#9188, #9524)와 겹친다. 컴파일을 위해 둘 다 남겼다(TODO session).
- **세션 사용량 요약**: upstream #8097 이 세션별 사용량 요약(usagesvc)을 지웠다. 그래서 LADO 작업 사용량(#42)이 쓰는 `domain.SessionUsageSummary`·`UsageMetricTotals` 를 `domain/lado_usage_summary.go` 로 다시 두었다. 읽는 쪽은 오류를 돌려주는 임시 구현이다(TODO api).
- **#58 relay 보낸 이 이름**: upstream 의 `SenderName` 으로 옮겼다(`firstNonEmpty(SenderName, SenderDisplayName)`).
- **#68 `ActivatedChatBranch`**: upstream 의 AgentSessionID 수정과 뜻이 같다. 포크 쪽을 남겼다.
- **cue**: upstream 이 cues 패키지와 `ao cue` 를 지웠다. 그래서 daemon·cli 의 Cues 연결도 뺐다.
- **`safeNativeTranscriptPath`**: upstream 이 `agent_switching.go` 와 함께 지웠다. LADO 가 쓰므로 `lado_setup_home.go` 에 사본을 두었다(TODO session).
- **린트 예외**: `backend/.golangci.yml` 에 경로 조각이 `lado` 로 시작하는 패키지·파일을 depguard `stack-errors`·forbidigo `fmt.Errorf` 에서 빼는 규칙을 더했다(`path: (^|/)lado[\w.-]*(/|$)`, 문구 `use internal/errors`). 확인: `golangci-lint run --tests=false --enable-only depguard,forbidigo ./...` 의 남은 38건은 모두 lado 접두어 없는 포크 파일과 훅 줄이다. 아래 "internal/errors 로 바꿀 곳" 표에 있다.

### 미완 훅 (`TODO(upstream-sync)`)

통합 전에 0 이 되어야 한다(`grep -rn 'TODO(upstream-sync)' backend frontend packages`).

| 자리 | 파트 | 남은 일 |
|---|---|---|
| `backend/internal/session_manager/lado_setup_home.go` `safeNativeTranscriptPath` | session | upstream 이 지운 함수의 사본이다. 새 전환 경로(`provider_switch_tui.go`, `chat_cold_switch.go`, `chat_handoff.go`, `legacy_switch_handoff.go`)에 `ladoSafeNativeTranscriptPath` 를 걸거나, 이 사본을 지운다 |
| `backend/internal/session_manager/manager.go` 시작 재연결(`scheduleStartupReconnect`) | session | #109 재시도와 upstream `retryStartupChatChecks`(#9188, #9524)가 겹친다. 하나만 남긴다 |
| `backend/internal/session_manager/manager.go` 작업 공간 자산 수집 루프 | adapters | upstream 의 저장소 등록이 의존성·빌드·점 폴더를 건너뛰게 됐다. 남는 비저장소 폴더가 무엇인지 보고 #22 자산 규칙을 맞춘다 |
| `backend/internal/lifecycle/reactions.go` #89 묶음 전송 | adapters | upstream 은 보내기 직전에 코멘트 스레드를 다시 확인한다(`pendingNudge.threadID`). #89 묶음은 아직 그 확인에 thread ID 를 넘기지 않는다 |
| `backend/internal/daemon/lado_watch_wiring.go` `ladoSessionUsageUnavailable` | api | upstream #8097 뒤 세션 사용량 합계를 store 의 사용량 집계에서 다시 읽게 한다(LADO 작업 사용량 #42) |
| `backend/internal/storage/sqlite/migrate_burned_versions_test.go` | storage | 포크 0216 마이그레이션을 6단계가 시각 번호 마이그레이션으로 바꾼 뒤 이 표시를 지운다 |

옮길 훅(파일이 사라져 TODO 표시를 달 자리가 없는 것):

| 사라진 파일 | 파트 | 남은 일 |
|---|---|---|
| `session_manager/agent_switching.go`, `agent_switching_chat.go` | session | `authorizeLadoExecutionChange`, `withLadoPromptHarness`, `applyLadoSetupHome`, `ladoChatDirectories` 를 새 전환 경로에 건다(계획 8단계) |
| `frontend/src/renderer/components/GlobalNewTaskDialog.tsx`(+test) | feboard | `onIssueTasksCreated`, `initialPrompt` 를 새 작업 진입점에 건다 |

### internal/errors 로 바꿀 곳 (lado 접두어 없는 포크 파일·훅 줄)

| 파일 | 건수 | 파트 |
|---|---|---|
| `httpd/project_memo_service.go`, `httpd/controllers/project_memo.go` | 3 | api |
| `lifecycle/reactions.go` | 1 | adapters |
| `service/review/gitlab_post.go` | 4 | session |
| `service/agent/launch_preflight.go` | 8 | session |
| `service/agentaccounts/fingerprint.go` | 2 | session |
| `service/chat/clear.go`, `clear_memo.go`, `project_memo.go` | 15 | session |
| `session_manager/chat_cleared_branch.go`, `startup_reconnect_retry.go`, `status_readiness.go`, `interface_transition.go`, `manager.go` | 5 | session |

## CI 워크플로 표

upstream 은 PR CI 를 `ci.yml` 하나로 모았다. `ci.yml` 의 `changes` 작업이 `scripts/ci-lanes.mjs` 로 레인을 고르고, `go.yml`·`cli-e2e.yml`·`frontend.yml`·`mobile.yml` 을 `workflow_call` 로 부른다. 마지막 `ci-ok` 가 레인 결과를 모은다. 포크 PR 도 같은 저장소 브랜치라 이 흐름을 그대로 탄다. LADO 의 required_checks 이름도 그래서 바뀐다(예: 옛 `Go / sqlite-race (n)` 대신 `CI / ci-ok`, `CI / go / storage-race`). 포크 저장소 조건은 #114 와 같이 `github.repository == 'LJY981008/agent-orchestrator-fork'` 로 건다. upstream 에서는 조건이 거짓이라 그대로 돈다.

| 워크플로 | 포크에서 남김/건너뜀 | 이유 |
|---|---|---|
| `ci.yml`(새) | 남김 | PR CI 의 입구다. `changes`·`config`·`ci-ok` 는 ubuntu 에서 `github.token` 만 쓴다. `ci-ok` 가 LADO 수락 기준의 CI 결과다 |
| `go.yml` | 남김 + 포크 차이 | Windows `windows-workspace` 에 LADO 검사 명령 단계(`TestRunCommandPassesQuotedArguments`)를 다시 넣었다. #99·#100 의 sqlite-race 6샤드(`.github/scripts/sqlite-race-shard.sh`, `.github/sqlite-race-weights.tsv`)는 upstream `storage-race` 로 대체하고 지웠다. Windows 작업은 upstream 대로 `full` 레인일 때만 돈다 |
| `cli-e2e.yml` | 남김 + macOS 제외 | upstream 은 `full` 일 때 ubuntu·macOS·Windows 행렬을 쓴다. #114 의 macOS exclude 를 다시 넣었다 |
| `frontend.yml` | 남김 + macOS 작업 건너뜀 | `mac-update-helper`(macos-26-intel)와 새 `mac-dmg-layout`(macos-latest)의 `if` 에 저장소 조건을 더했다(#114). 나머지 ubuntu 작업은 남김 |
| `mobile.yml` | 남김 | ubuntu 에서 Expo 앱 타입 검사만 한다. `mobile` 레인일 때만 돈다 |
| `host-packages.yml`(새) | 남김 + macOS 행 제외 | `backend/**` 를 바꾸는 PR 마다 돈다. macOS 두 행(macos-latest, macos-15-intel)은 포크에서 빼고 Linux 행만 남겼다. exclude 로는 안 되어(include 가 exclude 뒤에 행을 되살린다) include 목록을 저장소 조건으로 고른다 |
| `linux-arm64-host.yml`(새) | 남김 | `ubuntu-22.04-arm` 은 공개 저장소에서 GitHub 호스트 러너로 쓸 수 있다. 오래 queued 로 남으면 저장소 조건을 단다 |
| `gitleaks.yml` | 남김 + 허용 목록 | `.github/.gitleaks.toml` 의 LADO 합성 토큰 줄(`ghp_[Ll]ado…`)은 자동 병합으로 남았다 |
| `public-boundary.yml`(새) | 남김 | `scripts/check-public-boundary.sh` 를 로컬에서 돌려 `public boundary: ok` 를 확인했다. upstream 이 `cloud/` 를 지워 포크에도 없다 |
| `version-floor-guard.yml` | 남김 | `desktop-version-floor.json` 을 바꿀 때만 돈다. 비밀값이 필요 없다 |
| `pr-review-leaderboard.yml` | 남김 | 병합 전에도 있었고 포크에서 막힌 적이 없다. `pull_request_target`(opened)에서 `github.token` 으로 코멘트를 단다. 검사 결과로 PR 을 막지 않는다 |
| `ci-retarget.yml`(새) | 남김 | PR base 를 바꿀 때만 돌고 `github.token` 만 쓴다 |
| `contributor-project.yml`(새) | 남김(조건 이미 있음) | `owners`·`sync` 는 upstream 이 이미 `github.repository == 'OrchestratorInc/agent-orchestrator'` 와 비밀값으로 막아 두었다. `test` 는 자기 스크립트를 바꾸는 PR 에서만 돈다 |
| `tau-conformance.yml`·`open-interpreter-conformance.yml`(새) | 남김 | 해당 어댑터 경로를 바꿀 때만 돈다. 공개 릴리스를 해시로 고정해 받는다 |
| `cloud-contract-compat.yml`(새) | 남김 | `contracts/cloud/openapi.yaml` 을 바꿀 때만 돈다 |
| `e2e-gate-tests.yml`, `optional-private-submodule.yml`, `pricing-catalog-validate.yml` | 남김 | 병합 전과 같다. 경로 필터로만 돈다 |
| `harness-release-feeds.yml` | 남김 | 일정 실행은 upstream 이 이미 `!github.event.repository.fork` 로 막는다 |
| `deploy-docs.yml`, `release-latest-guard.yml` | 건너뜀(조건 이미 있음) | upstream 이 `!github.event.repository.fork` 로 막는다. 포크는 GitHub 상 fork 다 |
| `build-artifacts.yml`, `harness-proof-build.yml`(새), `mac-update-e2e.yml` | 남김(수동 실행만) | `workflow_dispatch` 로만 돈다. PR 검사에 나타나지 않는다 |

## 기능 점검표

포크가 공통 조상 뒤 더한 기능마다 "병합 전에 되던 것이 병합 뒤에도 되는가"를 같은 방법으로 두 번 잰다. 병합 전 결과는 2026-12-08 에 origin/main `0d79ac5360` 그대로인 워크트리에서 baseline 파트가 쟀다.

**요약(병합 전)**: 행 67개 — 통과 54, 확인함 8, 해당 없음 5(격리 밖 카나리 행), 실패 0. 자동 테스트 명령 137개(Go 110, 프런트 26, product-ui 1)가 모두 통과했다. Go 명령마다 `ok` 를 확인했고 "no tests to run" 은 없었다. 프런트 명령의 테스트 수는 vitest 요약으로 확인했다.

**요약(병합 뒤)**: 통합(22단계)이 채운다 — 통과 ?, 대체 ?, 병합 뒤 카나리 확인 ?, 해당 없음 ?.

### 결과 값과 나빠짐

- 결과 값: `통과`, `실패(환경: <원인>)`, `실패`, `확인함(<캡처 파일>)`, `대체(<이전 동작 → 새 동작, 확인 값>)`, `병합 뒤 카나리 확인(C<n>)`, `해당 없음(<이유>)`.
- 나빠짐: 병합 전 `통과`·`확인함` 이던 행이 병합 뒤 `실패`·빈칸·`실패(환경)` 이 된 것. `실패(환경)` 은 원인이 병합 전과 같을 때만 나빠짐이 아니다. 나빠진 행이 하나라도 있으면 PR 을 열지 않는다.
- 캡처: `/var/tmp/ao-sync-lab/captures/before/<행 번호>*.png`, 병합 뒤는 같은 이름으로 `captures/after/` 에 둔다. 저장소에는 넣지 않는다.

### 확인 방법 규칙

- **Go 명령**: 행의 테스트 파일이 그 파일에만 있는 포크 파일이면 그 파일의 모든 `Test*` 를, upstream 공유 테스트 파일이면 포크가 더한 `Test*` 만 `-run '^(…)$'` 으로 적었다. 행이 `service/lado*` 패키지 전체를 가리키면 `-run` 없이 패키지를 돈다. 모두 `-count=1`, `-race` 없이 돈다. 표 안의 `\|` 는 Markdown 표 이스케이프이고, 복사용 원문은 아래 "행별 명령"에 있다.
- **프런트 명령**: `npm --prefix frontend test -- <파일>`(vitest, `vite.renderer.config.ts`), product-ui 는 `npm --prefix packages/product-ui test -- <파일>`.
- **병합으로 테스트가 지워지거나 옮겨지면** 그 파트가 커밋 본문에 `점검표: <기능> | 확인 방법 <옛 것> → <새 것>` 을 남기고, 통합이 확인 방법 열에 `병합 뒤: <새 명령>` 을 더한다.
- **측정 환경(병합 전)**: Go 1.27.1(`~/.ao/desktop/toolchain/go/bin`, `GOTOOLCHAIN=local`), Node 24.21.0(`~/.nvm/versions/node/v24.21.0/bin`), `npm ci --prefer-offline --ignore-scripts`(루트·frontend·packages/product-ui), `umask 022`, `env -i HOME PATH TZ=UTC LANG=C.UTF-8 GOPATH GOCACHE GOMODCACHE TMPDIR CI=true`(AO 세션 환경 변수가 테스트로 새지 않게). 병합 뒤에는 upstream go.mod 가 Go 1.27.4 를 요구하므로 그 툴체인으로 같은 명령을 돈다.

### 점검표

| 행 | 묶음 | 기능 | PR | 확인 방법 | 병합 전 결과(origin/main 0d79ac5360) | 병합 뒤 결과 | 담당 파트 |
|---|---|---|---|---|---|---|---|
| 1 | 기반 | 포크 기본값 | #2 | `npm --prefix frontend test -- src/main/lado-fork-defaults.test.ts` | 통과 |  | fe |
| 2 | 기반 | 로그인 시 시작 | #3 | `npm --prefix frontend test -- src/main/lado-autostart.test.ts` | 통과 |  | fe |
| 3 | 기반 | 한국어 기본 | #7 | `npm --prefix frontend test -- src/main/lado-ui-locale.test.ts src/main/ui-settings.test.ts` | 통과 |  | fe |
| 4 | 기반 | 한국어 기본 — 격리 앱 첫 화면 | #7 | 격리 앱(격리 절차 기록 › 격리 앱) 첫 화면을 연다 (캡처 `/var/tmp/ao-sync-lab/captures/before/04*.png`) | 확인함(04.png: 사이드바·홈 카드·버튼이 한국어) |  | 통합 |
| 5 | 기반 | LADO 저장소 트랙·감사 로그 | #4 | `cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^(TestOpenAppliesLadoTrackInItsOwnVersionTable\|TestMigrateAppliesLadoTrackAfterUpstreamOnUpgrade\|TestReopenLeavesLadoTrackUnchanged\|TestReopenKeepsTheAuditLogAppendOnly\|TestOpenRecreatesLadoChangeTriggersAfterUpstream\|TestMigrateDropsLadoChangeTriggersBeforeUpstreamRebuilds\|TestLadoMigrateCreatesRuleTables\|TestLadoMigrateCreatesQueueTables\|TestLadoQueueMigrationRoundTrip\|TestLadoMigrateCreatesSetupTables\|TestLadoMigrateCreatesVerifyTables\|TestLadoVerifyTablesPublishExecutionEvents\|TestLadoMigrate0008DownRemovesWhatItAdded\|TestLadoMigrate0008SettlesEarlierExecutions)$'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestAppendLadoAuditEventChainsEachEntryToThePreviousOne\|TestAppendLadoAuditEventDefaultsAnEmptyPayloadToAnObject\|TestAppendLadoAuditEventRejectsIncompleteEvents\|TestLadoAuditEventsRefuseUpdatesAndDeletes\|TestVerifyLadoAuditChainFindsTheEntryAfterAnEdit\|TestAppendLadoAuditEventKeepsOneChainUnderConcurrentWriters)$'` | 통과 |  | storage |
| 6 | 기반 | LADO 저장소 트랙 — 격리 데몬(lado_goose_db_version·감사 체인) | #4 | 격리 데몬(격리 절차 기록 › 격리 데몬)을 띄웠다 멈춘 뒤 사본에서 `lado_goose_db_version`·`goose_db_version` 을 읽고 "도구"의 감사 체인 임시 테스트로 `VerifyLadoAuditChain` 을 부른다 | 확인함(D1: 시작 전 lado_goose_db_version 23행·최대 22, goose_db_version 188행·마지막 216, 감사 로그 10,822행. 데몬 기동 뒤 두 버전 표 그대로, 감사 로그 10,824행, VerifyLadoAuditChain=0(끊김 없음)) |  | 통합 |
| 7 | 기반 | 워커 게이트 | #5 | `cd backend && go test ./internal/service/ladogate/ -count=1`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestLadoSendOriginReadsTheDeliveryFacts\|TestSpawnRefusedByTheWorkGateCreatesNothing\|TestSpawnAllowedByTheWorkGateProceeds\|TestSendRefusedByTheWorkGateDeliversNothing\|TestSendRefusedByTheWorkGateStagesNoAttachment\|TestSendTellsTheWorkGateWhoSent\|TestLadoRelayLabelPassesTheGateOnlyWithoutASenderSession\|TestLadoRelayLabelReachesAChatWorker\|TestLadoPromptSectionComesFromTheSource\|TestWorkerSystemPromptAsksForTheLadoSection\|TestOrchestratorSystemPromptKeepsTheLadoRole\|TestSwitchAgentAsksTheLadoGate\|TestStartInterfaceTransitionAsksTheLadoGate\|TestResolveDefaultBranchAsksTheWorkspace\|TestRestoreAsksTheLadoGate)$'`<br>`cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestLadoGateRefusesAnotherSessionsMessageBeforeDelivery\|TestLadoGateLeavesSteerRecoveryAlone\|TestLadoGateLetsAPersonsMessageThrough\|TestSetTurnSettingsUsesTheLadoCap\|TestSetConfigOptionAsksTheLadoGate\|TestLadoReadOnlySessionStartsReadOnly)$'` | 통과 |  | api·session |
| 8 | 기반 | 이슈 작업 | #6 | `cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestCreateMakesOneIssueAndLinksIt\|TestCreateNeedsALadoProject\|TestCreateChecksTheText\|TestCreateKeepsNothingWhenTheTrackerRefuses\|TestCreateFindsAnIssueWhoseAnswerWasLost\|TestCreateKeepsNothingWhenNoIssueWasCreated\|TestCreateLeavesAnUnconfirmedTaskForTheNextPass\|TestRestartResolvesTasksWithoutAnIssue\|TestStartStopsWithItsContext\|TestImportWritesNothingToTheTracker\|TestImportableIssuesLeaveOutIssuesWithALiveTask\|TestRefreshAllRecordsIssueChanges\|TestGetFallsBackToTheLastObservation\|TestCancelAndPreferences\|TestSelfManagedGitLabRefsKeepTheHost\|TestCreateWithoutAToken\|TestRepositoriesListAWorkspacesChildrenWithAnOrigin\|TestWorkspaceTaskGoesToTheChosenRepository\|TestWorkspaceImportsFromEveryRepository\|TestWorkspaceReportsARepositoryItCannotRead\|TestWorkspacePendingTaskResolvesInItsRepository\|TestWorkspaceWithoutARepositoryOrigin)$'`<br>`cd backend && go test ./internal/adapters/tracker/github/ -count=1 -run '^(TestLadoCreateIssuePostsTitleAndBody\|TestLadoCreateIssueAnswersWithoutAnIssueAreNotCreated\|TestLadoCreateIssueUnknownOutcomes\|TestLadoCreateIssueSendsNothingWithoutAToken\|TestLadoCreateIssueRefusesOtherRepositories\|TestLadoCheckAccess\|TestLadoCheckAccessRejectedToken\|TestLadoLogin\|TestLadoIssueCommentsFollowsPagesInOrder\|TestLadoIssueCommentsTrustsOwnersMembersAndCollaborators\|TestLadoIssueCommentsDeletedAccountIsAnUntrustedGhost\|TestLadoIssueCommentsReadsTheNewestPages\|TestLadoIssueCommentsStopsAfterTenPages\|TestLadoIssueCommentsFailedAnswers\|TestLadoIssueCommentsUnreadablePageFailsTheCall\|TestLadoIssueCommentsRefusesOtherIssues)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoImportIssuesDialog.test.tsx` | 통과 |  | api·adapters·feboard |
| 9 | 기반 | 계획 승인·presence | #8 | `cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestWatchPlansPinsEachVersionOfARequestMadeBeforePlanWorkers\|TestWatchPlansRecordsProblemsAndSkipsTamperedVersions\|TestApprovePlanBindsTheExactRevision\|TestApprovePlanStoresTheRuleSnapshot\|TestApprovePlanRefusesChangedRules\|TestApprovePlanMapsADeletedRuleToRulesChanged\|TestApprovePlanNeedsThePolicySHA\|TestTaskStateFollowsRuleChanges\|TestApprovePlanQueuesTheTask\|TestApprovalAgainFollowsTheTaskState\|TestApprovalRefusedWhileThePRIsVerifiedOrIntegrated\|TestListResolvesTheRulesOfApprovedTasksAtOnce\|TestReviewRequiredTaskCanBeApprovedAgain\|TestRequestsMadeBeforePlanWorkersAreStillDelivered\|TestViewShowsIssueChangesSinceThePlan\|TestPlansNeedAnOpenTaskInALadoProject\|TestPromptSourceAddsTheSectionOnlyInLadoMode\|TestRenderIssueFileFencesEveryText\|TestPlanViewCountsThePartsFiles\|TestPlanViewKeepsAFailedFileCount\|TestPlanViewWithoutPartsListsNoFiles)$'`<br>`cd backend && go test ./internal/service/ladopresence/ -count=1`<br>`npm --prefix frontend test -- src/main/lado-presence.test.ts` | 통과 |  | api·fe |
| 10 | 기반 | 계획 승인 — 격리 앱 계획 보기·승인 확인 창 | #8 | 격리 앱에서 계획 검토 레인의 #119 카드 본문을 눌러 계획 보기를 열고, `계획 승인` 을 눌러 확인 창이 뜨는 것까지 본다(승인하지 않는다) (캡처 `/var/tmp/ao-sync-lab/captures/before/10*.png`) | 확인함(10-1-plan-view.png: #119 리비전 1·기준 브랜치·위험도·단계; 10-2-approve-confirm.png: "이 계획을 승인할까요?" 확인 창의 취소·승인) |  | 통합 |
| 11 | 기반 | 규칙 코어 | #11 | `cd backend && go test ./internal/service/ladopolicy/ -count=1`<br>`npm --prefix frontend test -- src/renderer/components/settings/RulesSection.test.tsx src/renderer/components/lado/LadoProjectRulesSection.test.tsx` | 통과 |  | api·fe·feboard |
| 12 | 기반 | 큐·디스패처 | #13 | `cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestDispatchSpawnsAnApprovedTask\|TestDispatchStopsAtTheFirstFailingCheck\|TestIssueEditedAfterApprovalNeedsReview\|TestUnsupportedAgentBlocksWithoutSpawning\|TestDispatchRetriesThenFails\|TestDispatchKeepsTokensOut\|TestTickClaimsWithinTheGlobalCap\|TestTickHandsBackClaimsWhenStopping\|TestDispatchStopsAWorkerItsTaskNoLongerWants\|TestDispatchLeavesALostClaimToRecovery\|TestBaseCheckFindsTheBranchAOStartsFrom\|TestStartDispatchesAtOnceAndStops\|TestOneWorkerPerTask\|TestUnreadableIssueBacksOff\|TestDeletedIssueFailsTheEntry\|TestDisplayNameFitsAO\|TestIssueBackoffSurvivesAnEarlierWait\|TestAdmissionHoldsAtTheCaps\|TestMemoryTightHoldsWhenEnabled\|TestMemoryTightThresholds\|TestModeOffProjectsWait\|TestFullProjectsAreNotClaimed\|TestLeaseStartsAtTheClaim)$'` | 통과 |  | api |
| 13 | 기반 | 큐·디스패처 — 격리 앱 대기열 | #13 | 격리 앱 보드의 대기열 레인 #130 카드 본문을 눌러 작업 대화상자를 연다 (캡처 `/var/tmp/ao-sync-lab/captures/before/13*.png`) | 확인함(13.png: 대기열 카드 "실행 중 · 파트 0/8", 대화상자의 파트 국면 1~3) |  | 통합 |
| 14 | 기반 | 로컬 설정 채택 | #14 | `cd backend && go test ./internal/service/ladosetup/ -count=1`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestPrepareWorkspaceBuildsTheLadoHomeFirst\|TestChatResumeBuildsTheLadoHome\|TestSafeNativeTranscriptPathFollowsProjectsLink\|TestApplyLadoSetupHomeMarksPlanWorkers\|TestLadoReadOnlySessionsAreMarked\|TestChatMCPListsCarryAdoptedCodexServers\|TestLadoPromptSectionKnowsTheHarness)$'`<br>`cd backend && go test ./internal/adapters/agent/codex/ -count=1 -run '^(TestCodexAdapterAppendsLadoOverrides\|TestCodexAdapterAppendsTheLadoCompactLimit)$'`<br>`cd backend && go test ./pkg/agentcreds/ -count=1 -run '^(TestCredentialsFileFollowsSecureStorageDir)$'`<br>`npm --prefix frontend test -- src/renderer/components/settings/LocalSetupSection.test.tsx` | 통과 |  | api·session·adapters·fe |
| 15 | 기반 | 검증·통합 승인 | #31 (#15) | `cd backend && go test ./internal/service/ladoverify/ -count=1`<br>`cd backend && go test ./internal/service/pr/ -count=1 -run '^(TestMergeAsksTheGate\|TestMergeWaivesAMissingPipelineOnlyThroughTheGate\|TestMergeBlockers)$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^(TestWireLadoWorkStartsTheVerifier\|TestLadoReviewsAskAOAndReturnTheCreatedRuns)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoVerificationSection.test.tsx` | 통과 |  | api·adapters·feboard |
| 16 | 기반 | 검증·통합 승인 — 격리 앱 검증 보기·통합 승인 확인 창 | #31 | 격리 앱에서 `#/projects/agent-orchestrator-fork/sessions/agent-orchestrator-fork-301`(#116 통합 실행)을 열고 `인스펙터 패널 열기` 로 LADO 실행 패널과 검증 섹션을 본다 (캡처 `/var/tmp/ao-sync-lab/captures/before/16*.png`) | 확인함(16.png: LADO 실행 패널의 에이전트·규칙·기준 브랜치, 검증 "완료"·필수 검사 24/24·커밋 메시지 통과). 통합 승인 확인 창은 해당 없음(스냅숏에 검증을 통과하고 승인 전인 실행이 없다) |  | 통합 |
| 17 | 기반 | 검증·통합 승인 — 실제 상태 게시·병합 | #31 | 병합 뒤 카나리 C4(본문 "병합 뒤 카나리 확인") | 해당 없음(격리 밖: lado/integration 상태 게시·실제 병합. 병합 전에는 실사용으로 동작) |  | 통합 |
| 18 | 기반 | LADO 설정 카드 — 격리 앱 설정(일반의 LADO 행·규칙·로컬 설정·실행) | #11, #13, #14, #118 | 격리 앱 사이드바 `설정` → 일반(응답 언어·Claude in Chrome·백그라운드·데몬 다시 시작 행)·규칙·로컬 설정·실행을 차례로 연다 (캡처 `/var/tmp/ao-sync-lab/captures/before/18*.png`) | 확인함(18-1-general.png·18-2-rules.png·18-3-localsetup.png·18-4-runs.png) |  | 통합 |
| 19 | 문서 | 명세·README·릴리스 단계, 체인 하네스와 그 제거 | #1, #9, #10, #12, 14e06e750d | `git ls-files docs/LJY-PRD` 에 명세 문서가 남았는지만 본다(체인 하네스 #10 은 14e06e750d 로 제거됨) | 통과(21개 파일: PRD.md·TDD.md·HARNESS.md·adr·v1) |  | baseline |
| 20 | 계획·실행 | 계획 워커 | #37 (#27) | `cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestRequestPlanStartsAPlanWorkerWithoutTheOrchestrator\|TestPlanWorkerSkipsTheReviewOfASmallPlanAndPinsTheFinal\|TestPlanWorkerReviewsALargePlanWithACritic\|TestPlanWorkerCritiqueFailsTwiceThenTheDesignerSaysSo\|TestCriticRemindersAreForgottenOnceTheReviewEnds\|TestChangeRequestStartsANewPlanWorkerWithThePreviousRevision\|TestPlanWorkersWaitForASlotAndMemory\|TestPlanWorkerFailures\|TestPlanWorkerRemindsOnceThenGivesUp\|TestSubmitPlanAndCritiqueRefuseWhatTheRequestDoesNotTake\|TestSubmitPlanReportsAPlanFileItCannotWrite\|TestAnUnreadableDraftIsReviewed\|TestSubmitCritiqueValidatesTheFindings\|TestRequestPlanNamingACommentAsThePlan\|TestPlanWorkerSectionsUseTheRoleRules)$'`<br>`cd backend && go test ./internal/adapters/chatdriver/claudeacp/ -count=1 -run '^(TestClaudeSessionMetaGivesPlanWorkersTheirToolLists)$'`<br>`cd backend && go test ./internal/service/ladogate/ -count=1 -run '^(TestAuthorizeSpawnGrantsPlanWorkersOnlyToLADO\|TestPlanWorkersStayBelowBypassAndReadOnly)$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestLadoAPI_SubmitPlanAndCritique\|TestLadoAPI_TaskAndPlanShowThePlanWorker)$'` | 통과 |  | api·adapters |
| 21 | 계획·실행 | 계획 워커 — 실제 실행 | #37 | 병합 뒤 카나리 C2(본문 "병합 뒤 카나리 확인") | 해당 없음(격리 밖: 실제 계획 워커가 모델을 부른다. 병합 전에는 실사용으로 동작) |  | 통합 |
| 22 | 계획·실행 | 병렬 파트 | #38 (#32) | `cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestAPartsRunMergesItsPartsAndStartsTheIntegrationWorker\|TestAPartThatEndsWithoutDoneIsRetriedThenFailsTheTask\|TestCancellingATaskStopsItsPartWorkers\|TestPartsWaitForAWorkerSlot\|TestAMergeIsNotAppliedTwiceAfterARestart\|TestTwoTasksRunTheirPartsAtOnce\|TestTheTaskCapCountsTasksNotWorkers\|TestAPartWhoseWorkerDoesNotStartWaitsBeforeItTriesAgain\|TestAMergeWorkersBranchIsMergedOntoAMovedIntegrationBranch\|TestATaskApprovedAgainRunsItsPartsOnNewBranches\|TestAMergeWorkersMoveIsRecordedAfterARestart\|TestAnIntegrationWorkerThatDoesNotStartWaitsBeforeItTriesAgain)$'`<br>`cd backend && go test ./internal/domain/ -count=1 -run '^(TestParseLadoPlanReadsParts\|TestParseLadoPlanWithoutPartsStaysAsItWas\|TestParseLadoPlanRefusesBadParts\|TestLadoPathsOverlap\|TestLadoRunClientRequestIDsRoundTrip\|TestLadoPartBranches\|TestATaskRunningPartsIsRunning\|TestParseLadoPlanReadsAllowEmpty\|TestLadoPlanOutsideRepo\|TestLadoPlanWarnsOfASmallPlanSplit\|TestLadoPlanPartWarnings\|TestParseLadoPlanKeepsSizeOutOfProblems)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoParts.test.tsx` | 통과 |  | api·feboard |
| 23 | 계획·실행 | 단계별 타이밍 | #43 (#34) | `cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestRefreshMetricsStoresThePlanSessionsWithoutARevision\|TestTaskAndProjectTimings)$'`<br>`cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoTimingsTaskTable\|TestLadoTimingsProjectTable\|TestLadoTimingsJSON\|TestLadoTimingsUsageErrors\|TestLadoTimingsSurfacesDaemonError\|TestLadoHelpCoversEveryLadoCommand)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoTaskTimings.test.tsx` | 통과 |  | api·feboard |
| 24 | 계획·실행 | 워커 관리(컨텍스트 상한·사용량·재개) | #47 (#42) | `cd backend && go test ./internal/service/ladowatch/ -count=1`<br>`cd backend && go test ./internal/service/ladousage/ -count=1`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestChatResumeGetsClaudeChromeWithoutASetupHome\|TestClaudeChromeOverridesTheProjectEnvForLadoWorkers\|TestApplyLadoSetupHomeGivesClaudeChromeToTheStartingAgent\|TestChatSpawnGetsTheCompactWindowAndThePlanFolder\|TestChatResumeGetsTheCompactWindowWithoutASetupHome\|TestChatResumeOfAProjectWithoutLadoModeGetsNoCompactWindow\|TestApplyLadoSetupHomePutsTheCompactWindowOnEveryAgentStart\|TestLadoChatDirectoriesKeepsTheCallersSlice)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoWatchSettingsCard.test.tsx` | 통과 |  | api·session·feboard |
| 25 | 계획·실행 | 겹침 허용 운영 | #57 (#53) | `cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestTickRevokesAnApprovalOnceTheBaseOverlaps\|TestTickRetriesThePendingStatusOfARevokedApproval\|TestTickKeepsTheApprovalWhenTheBaseAdvances\|TestTickSendsTheBaseOverlapToTheOwner\|TestTickFetchesTheBaseEveryTwoMinutesAndAfterAMerge\|TestUrgentFirstOrdersTheMovedTarget\|TestMergeGateChecksTheBaseOfAnApprovedHead\|TestBaseMovedUnderTheHead\|TestBaseRecordHashUnchangedWithoutAMove)$'`<br>`cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestAResolveWorkerTakesTheConflictOfAnExitedRun\|TestAResolvePushSeenLateAfterDoneCounts\|TestTwoFailedResolvesLeaveThePRToAPerson\|TestAResolveWorkerAskingForADecisionNeedsAPerson\|TestAClearedResolveStopsItsWorkerAndANewConflictGetsANewOne\|TestAResolveWorkerIsNotToldTwiceOfABaseOverlap\|TestAResolveWorkerHearsOfNewConflictsAndStopsWithTheMerge\|TestAResolveStartStoppedBeforeItsLinkIsLinkedLater\|TestAResolveWorkerThatDidNotStartIsCleared)$'`<br>`cd backend && go test ./internal/lifecycle/ -count=1 -run '^(TestLadoRunWorkerGetsEachMergeConflictOnce\|TestLadoRunWorkerAtAnUntrustedWaitingInputGetsNoConflictNudge\|TestLadoRunWorkerExitedOrTerminatedGetsNoConflictNudge)$'` | 통과 |  | api·adapters |
| 26 | 계획·실행 | 새 리비전 중 카드 유지 | #62 (#61) | `cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestQueueListsTheOpenEntries\|TestExecutionShowsWhatTheWorkerRuns\|TestSetSettingsAuditsTheChangeAsTheAPI)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoLanes.test.tsx` | 통과 |  | api·feboard |
| 27 | 계획·실행 | 계획 검토 레인 | #72 (#30) | `npm --prefix frontend test -- src/renderer/components/lado/LadoLanes.test.tsx`<br>`npm --prefix packages/product-ui test -- src/SessionsBoardView.test.tsx` | 통과 |  | feboard |
| 28 | 계획·실행 | 계획 검토 레인 — 격리 앱 보드 레인 | #72 | 격리 앱 사이드바에서 agent-orchestrator-fork 를 눌러 보드를 연다 (캡처 `/var/tmp/ao-sync-lab/captures/before/28*.png`) | 확인함(28.png: 계획 6·계획 검토 15·대기열 1·개발 중 1 레인) |  | 통합 |
| 29 | 계획·실행 | 파트 크기 | #76 (#69) | `cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestCriticPromptStatesThePartSizingLimits\|TestCriticPromptListsASmallSplitPlan\|TestCriticPromptListsAPartOfManySteps\|TestCountPartFilesInOneRepository\|TestCountPartFilesInAWorkspaceRepository\|TestCountPartFilesCountsAFileOnce\|TestPartFilesCacheEmptiesWhenFull\|TestExecGitListsTheFilesOfACommit)$'` | 통과 |  | api |
| 30 | 계획·실행 | 프로젝트 스킬·에이전트 목록 | #82 (#29) | `cd backend && go test ./internal/service/ladosetup/ -count=1 -run '^(TestProjectReferencesListsSkillsAgentsAndInstructions\|TestProjectReferencesNamesOnOneLine\|TestProjectReferencesLeavesOutTheAgentRulesFile\|TestProjectReferencesDoesNotFollowLinks\|TestProjectReferencesSkipsLargeFiles\|TestProjectReferencesProjectsWithoutAList\|TestProjectReferencesSkipsControlCharacterPaths)$'`<br>`cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestReferencesSectionGivesEachRoleItsSentences\|TestReferencesSectionListsByTool\|TestReferencesSectionLimits\|TestReferencesSectionLeftOut)$'` | 통과 |  | api |
| 31 | 계획·실행 | 새 프로젝트 overlapWait 기본값 | #102 (#101) | `cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoProjectSettingsDefaultToModeOff\|TestSetLadoModeStoresTheLatestChoice\|TestLadoOverlapWaitDefaultsOffForNewProjects)$'` | 통과 |  | storage |
| 32 | 계획·실행 | 단계별 모델·effort | #108 (#103) | `cd backend && go test ./internal/service/ladostage/ -count=1`<br>`cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestASingleExecutionSpawnsWithItsStageAgent\|TestStageSettingsAfterApprovalWithTheRules)$'`<br>`cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestPlanAgentFollowsTheStageSettings\|TestPlanWorkersSpawnWithTheirStageAndAuditIt\|TestPlanWorkerStartedAuditsTheOrchestratorValue)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoStageAgentsCard.test.tsx` | 통과 |  | api·feboard |
| 33 | 채팅 | /clear·@browser(Claude in Chrome) | #45 (#40) | `cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestClearContextStartsFreshProviderBoundary\|TestClearContextWithoutHistoryChangesNothing\|TestClearContextRefusesRunningTurnAndQueuedWork\|TestClearContextStartFailureRestoresSource\|TestClearContextSucceedsWhenBoundaryRowFails\|TestClearContextBoundsMessageEditing\|TestClearContextWakesHibernatedSession\|TestClearContextThenEditKeepsTheBranchOwnerCurrent\|TestBranchOwnerStaysCurrentAcrossTwoEdits)$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestClearConversationRouteReportsTheNewBranch\|TestClearConversationRouteRefusesARunningTurn\|TestClearConversationRouteMapsSharedChatErrors\|TestClearConversationRouteIsNotImplementedWithoutTheCapability\|TestClearConversationRouteReportsTheMemoStep)$'`<br>`cd backend && go test ./internal/service/ladochrome/ -count=1`<br>`npm --prefix frontend test -- src/renderer/components/chat/browserMention.test.ts src/renderer/components/chat/chatCommands.test.ts` | 통과 |  | session·api·feboard |
| 34 | 채팅 | 오케스트레이터 보조 정의 | #54 (#51) | `cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestBuildSystemPrompt_ProjectMemoSectionOnlyForOrchestrator\|TestOrchestratorSystemPromptMatchesTheGolden\|TestWorkspaceOrchestratorPromptMatchesTheGolden)$'`<br>`cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestOrchestratorSectionInstructsWorkersThroughLadoRelay\|TestOrchestratorRelayExampleSurvivesTheShell\|TestOrchestratorSectionReleasesAccountLimitsThroughTheCLI)$'` | 통과 |  | session·api |
| 35 | 채팅 | 프로젝트 메모 | #55 (#50) | `cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestClearContextSavesOrchestratorMemoBeforeClearing\|TestClearContextMemoRequestIncludesCurrentMemoAndShrinksOnce\|TestClearContextClearsWhenMemoStepFails\|TestClearContextHoldsMessagesUntilTheNewBranch\|TestClearContextTwiceKeepsTheControllerOwnerCurrent\|TestClearContextFailedCloseReleasesTheMemoHold\|TestClearContextHoldsSteerOrSendUntilTheNewBranch\|TestClearContextLeavesWorkerReportsForTheFirstTurnAfter\|TestClearContextOnWorkerSkipsTheMemo\|TestClearContextOnEmptyOrchestratorSkipsTheMemo\|TestClearContextRefusesBusyOrchestratorWithoutMemoTurn\|TestClearContextFailedStartReturnsHeldMessagesToTheSource\|TestProjectMemoInjection)$'`<br>`cd backend && go test ./internal/projectmemo/ -count=1 -run '^(TestSaveGetRoundTrip\|TestSaveRejectsTooLongAndInvalid\|TestInvalidProjectIDRejected\|TestHistoryKeepsTenAndPrunes\|TestBaseRevisionConflict\|TestRedactsKnownSecrets\|TestStale\|TestFilePermissions\|TestConcurrentSavesSerialise\|TestClockStepBackKeepsOrder\|TestClearOutcomeHelpers)$'`<br>`cd backend && go test ./internal/httpd/ -count=1 -run '^(TestProjectMemoRoutesSaveReadAndRestore\|TestProjectMemoRoutesRejectBadWrites\|TestProjectMemoReportsAStaleMemo\|TestProjectMemoRoutesAreNotImplementedWithoutAService\|TestClearRouteOutlivesTheOrdinaryRequestTimeout)$'`<br>`npm --prefix frontend test -- src/renderer/components/settings/ProjectMemoSection.test.tsx` | 통과 |  | session·api·fe |
| 36 | 채팅 | /clear 재시작 | #68 (#46) | `cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestFreshIfMissingRestartAnswersOnClearedBranch)$'`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestResumeClearedBranchStartsFreshWhenProviderNeverPersisted\|TestResumeClearedBranchWithWorkKeepsRequiringHistory\|TestResumeClearedBranchRootSwapMovesReservedAgentSessionID\|TestResumeClearedBranchThenActivateKeepsOwnerInStep)$'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestReplaceUnpersistedChatProviderMovesUntouchedClearedBranch\|TestReplaceUnpersistedChatProviderRefusesTouchedClearedBranch\|TestReplaceUnpersistedChatProviderRefusesClearedBranchOfAnotherOwner\|TestReplaceUnpersistedChatProviderClearedBranchRootAgentSessionID\|TestBranchOwnerMatchesActivatedChatBranchAfterBranchActivation)$'` | 통과 |  | session·storage |
| 37 | 채팅 | 채팅 승인·질문 대기 blocked | #74 (#39) | `cd backend && go test ./internal/lifecycle/ -count=1 -run '^(TestToolPrecedence_ChatEventsReleaseBlocked\|TestToolPrecedence_ChatEventsBlockedSurvivesToolTraffic\|TestToolPrecedence_ChatEventsInputRequestBlocks)$'`<br>`cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestResolvingOneOfMultipleApprovalsKeepsBlocked\|TestProviderResolutionKeepsBlockedUntilFinalApproval\|TestInputRequestReportsBlockedUntilResolved\|TestAccountReauthReportsWaitingInput)$'`<br>`npm --prefix frontend test -- src/renderer/components/chat/ChatWorkspace.test.tsx src/renderer/hooks/useConversation.test.tsx` | 통과 |  | adapters·session·feboard |
| 38 | 채팅 | relay(오케스트레이터→워커 전달) | #58 (#49) | `cd backend && go test ./internal/service/ladorelay/ -count=1`<br>`cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestRelayWithDisplayNameStoresTheLabelWithoutASenderSession\|TestRelayFromASessionIgnoresTheDisplayName\|TestRelayWithoutDisplayNameKeepsTheAutomationLabel)$'`<br>`cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoRelaySendsTheRequestAsTheSession\|TestLadoRelayReadsTheInstructionFromStdin\|TestLadoRelayReadsTheEvidenceAndTheInstructionFromFiles\|TestLadoRelayShowsTheCandidatesOfARefusal\|TestLadoRelayPassesARefusalOn\|TestLadoRelayUsageErrors)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoTaskRelays.test.tsx` | 통과 |  | api·session·feboard |
| 39 | 채팅 | 응답 언어 | #118 (#116) | `cd backend && go test ./internal/service/ladolanguage/ -count=1 -run '^(TestResponseLanguageResolvesTheFiles\|TestResponseLanguageWithoutStateDir\|TestResponseLanguageReadsEveryCall\|TestResponseLanguageLogsBrokenFilesAtDebug)$'`<br>`cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestStandingGivesEverySessionTheResponseLanguage\|TestStandingLeavesTheResponseLanguageOut\|TestStandingFollowsAChangedResponseLanguage\|TestResponseLanguageSectionText\|TestOrchestratorSectionRelaysNoticesInTheResponseLanguage)$'`<br>`cd backend && go test ./internal/service/ladonotify/ -count=1 -run '^(TestNoticesFollowTheResponseLanguage\|TestNoticeLanguageIsReadWhenTheNoticeIsMade\|TestNoticesWithoutALanguageStayKorean)$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^(TestLadoSetupWiringAddsTheResponseLanguage\|TestLadoResponseLanguageWithoutRunFile\|TestLadoReviewerSectionKeepsTheLanguage)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoResponseLanguageRow.test.tsx` | 통과 |  | api·feboard |
| 40 | 채팅 | 채팅 보관 기간 | #112 (#110) | `cd backend && go test ./internal/service/ladoretention/ -count=1`<br>`cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestLadoRetentionKeepsWhatAChatShows\|TestLadoRetentionThenLiveReconnect\|TestLadoRetentionThenColdReconnect\|TestLadoRetentionLetsAChatWrite)$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestSnapshotReportsPrunedActivityText)$'`<br>`npm --prefix frontend test -- src/renderer/components/chat/ChatWorkspaceClearFold.test.tsx` | 통과 |  | api·session·feboard |
| 41 | 채팅 | 긴 대화 재연결 | #111 (#109) | `cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestConversationTurnQueriesAreAllClassified\|TestConversationTurnQueryPlans\|TestConversationTurnQueryPlansNeedTheIndexes\|TestLoadConversationSnapshotOfLongBranchedConversation)$'`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestStartupReconnectRetriesAfterTimeout\|TestStartupReconnectGivesUpAfterThreeRetries\|TestStartupReconnectOnlyRetriesUncertainChatFailures\|TestStartupReconnectLeavesChangedSessionsAlone\|TestStartupReconnectRereadsSessionHibernatedBehindTheGate\|TestStartupReconnectSkipsOwnedSessions\|TestStartupReconnectDropsExecutionsLadoStopped\|TestStartupReconnectTreatsReadErrorsAsFailedAttempts\|TestStartupReconnectHeldInputDoesNotBlockOtherSessions\|TestStartupReconnectRunsOneSessionAtATime\|TestStartupReconnectStopsWithTheDaemon\|TestStartupReconnectWaitsForInterfaceTransition)$'`<br>`cd backend && go test ./internal/service/session/ -count=1 -run '^(TestStatusReadinessDetailIsPublishedOnlyWithItsSnapshot)$'`<br>`npm --prefix frontend test -- src/renderer/hooks/useConversationConnecting.test.tsx` | 통과 |  | storage·session·adapters·feboard |
| 42 | 채팅 | 긴 대화 재연결 — 격리 데몬 기동 뒤 붙는 시간·readiness | #111 (#109) | 격리 데몬(격리 절차 기록 › 격리 데몬) 기동 시각부터 로그의 `daemon listening`, 스냅숏에서 turn 이 가장 많은 오케스트레이터 대화(2,789 turn)의 세션 `chat: ACP start stage` 줄까지 잰다. `GET /api/v1/sessions/<그 세션>` 의 `statusReadiness`, `GET /api/v1/sessions/<그 세션>/conversation` 을 세 번 재어 `curl -w %{time_total}` 를 적는다 | 확인함(D2: 데몬 단독 기동 → listening 2.3초, 그 대화 세션 재연결 시도 끝 4.7초(격리 탓: ACP process_open 실패 → exited), statusReadiness=ready. 앱 기동에서는 listening 6.5초·재연결 시도 끝 9.3초. 대화 스냅숏 API 1.68초(첫 호출)·0.074초·0.079초, 응답 916,727바이트) |  | 통합 |
| 43 | 리뷰 | 답글 재주입 거르기 | #67 (#48) | `cd backend && go test ./internal/lifecycle/ -count=1 -run '^(TestReviewReplyFilter_WorkerReplyNotInjected\|TestReviewReplyFilter_NewRunCommentInSameThreadInjected\|TestReviewReplyFilter_OtherAccountsAndBotsInjected\|TestReviewReplyFilter_NoRunsInjectsEverything\|TestReviewReplyFilter_EmptyReviewIDInjected\|TestReviewReplyFilter_AuthorNormalized\|TestReviewReplyFilter_ClaimedPROriginalAuthorInjected\|TestReviewReplyFilter_RunListErrorSkipsReviewCommentsOnly\|TestReviewReplyFilter_StoreWithoutListerInjectsEverything\|TestReviewReplyFilter_FinishedRunWithoutIDOnThisPRDisablesFilter\|TestReviewReplyFilter_RunningRunCommentInjectedOnceIDRecorded\|TestReviewReplyFilter_RunsReadOnlyWhenCommentsWouldBeInjected)$'` | 통과 |  | adapters |
| 44 | 리뷰 | 리뷰 코멘트 묶음 | #90 (#89) | `cd backend && go test ./internal/lifecycle/ -count=1 -run '^(TestReviewCommentBatch_OneMessageThenOnlyNewComments\|TestReviewCommentBatch_SpentBudgetCommentLeftOut\|TestReviewCommentBatch_PayloadFromBeforeBatchingStillDedups\|TestReviewCommentBatch_CountLimitNamesTheRestAndSendsThemLater\|TestReviewCommentBatch_ByteLimit\|TestReviewCommentBatch_OmittedListCapped\|TestReviewCommentBatch_NoOmittedKeepsMessage\|TestReviewCommentBatch_SharedEmptyKeyOnce\|TestReviewCommentBatch_SuppressedRecordsNothing\|TestReviewCommentBatch_AlongsideCIAndChangesRequested)$'` | 통과 |  | adapters |
| 45 | 리뷰 | 스레드 닫기 안내 | #86 (#85) | `cd backend && go test ./internal/lifecycle/ -count=1 -run '^(TestReviewCommentsMessage_NamesResolveCommandWithPRNumber\|TestReviewCommentsMessage_PlaceholderWithoutPRNumber\|TestReviewCommentsMessage_NoCommentsBranchNamesResolveCommand\|TestReviewCommentsSignature_IgnoresMessageWording)$'`<br>`cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestUnresolvedReviewThreadsCountsThreadsThatBlockMerging\|TestTickAsksARestingWorkerToResolveReviewThreads\|TestTickTellsAWorkerThatReportedDone\|TestResolveMessageWithoutANumber\|TestTickDoesNotAskToResolve\|TestResolveWaitStartsOverWhenTheWorkerWorks\|TestResolveMessageRetriesAndASettledPRForgets\|TestPruneReviewSeenForgetsExecutionsNotListed\|TestHeadCountsUnresolvedReviewThreads\|TestHeadWithoutACommentListerCountsNone)$'`<br>`cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestOwnerPromptsTellHowToResolveReviewThreads\|TestResolvePromptLeavesReviewThreadsAlone)$'` | 통과 |  | adapters·api |
| 46 | 리뷰 | 보고된 PR 연결 | #77 (#71) | `cd backend && go test ./internal/daemon/ -count=1 -run '^(TestLadoReportedPRClaimerClaimsWithoutTakeoverAndSortsErrors)$'`<br>`cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestReportedPRIsClaimedAndAudited\|TestReportedPRClaimsAreCappedPerPass\|TestReportedPRsWithoutClaimsAreLeftAlone\|TestReportedPRRefusedOrOfAnEndedSessionIsNotClaimed\|TestReportedPRRefusalIsStored\|TestReportedPRFailingForNowIsRetriedThenUnreachable\|TestReportedPRFailuresResetOnSuccess)$'` | 통과 |  | api |
| 47 | 리뷰 | 리뷰·PR 연결 — 실제 왕복 | #77, #86, #90, #67 | 병합 뒤 카나리 C3(본문 "병합 뒤 카나리 확인") | 해당 없음(격리 밖: 실제 GitHub PR·리뷰 왕복. 병합 전에는 실사용으로 동작) |  | 통합 |
| 48 | GitLab | SSH 포트 MR 추적·기준 브랜치 push 차단·AO 리뷰 게시 | #52 (#44) | `cd backend && go test ./internal/adapters/scm/gitlab/ -count=1 -run '^(TestParseRepositorySSHPortMapsToAllowlistedHost)$'`<br>`cd backend && go test ./internal/observe/scm/ -count=1 -run '^(TestPoll_GitLabSSHPortOriginRecordsSessionMR)$'`<br>`cd backend && go test ./internal/service/session/ -count=1 -run '^(TestClaimPRGitLabSSHPortOrigin\|TestClaimPRGitLabSSHPortWorkspaceChild)$'`<br>`cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoPushGuardDecidesCommands\|TestLadoPushGuardReasonNamesTheWorkBranch\|TestLadoBaseBranchesEnvRoundTrip\|TestHooksRefuseALadoWorkersBasePush\|TestHooksDenyALadoWorkersBasePushPrompt\|TestHooksReadTheRepositoryForABarePush\|TestLadoPushGuardFollowsCdIntoAPathWithTilde)$'`<br>`cd backend && go test ./internal/service/review/ -count=1 -run '^(TestSubmitPostsGitLabReviewWithCommentsAndReviewedSHA\|TestSubmitGitLabPostFailureStillCompletesRun\|TestSubmitGitHubRunDoesNotCallPoster\|TestSubmitGitLabWithoutPosterIsNotPosted\|TestGitLabReviewRefFallsBackToMergeRequestURL)$'` | 통과 |  | adapters·api·session |
| 49 | GitLab | push 옵션 MR | #73 (#20) | `cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestSpawnConfigTellsAGitLabWorkerHowToOpenTheMergeRequest\|TestChangeRequestParagraphFallsBackToTheTaskRepo\|TestWorkerPromptOfAGitHubTaskHasNoMergeRequestOptions\|TestWorkerPromptInSeveralGitLabReposLeavesTheMergeRequestTargetOut\|TestIntegrationPromptTellsHowToOpenTheMergeRequest)$'` | 통과 |  | api |
| 50 | GitLab | 통합 보호·상태 게시·파이프라인 없는 MR 병합 | #78 (#21) | `cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestProtectionItem\|TestProtectionCacheRefreshes\|TestProtectionReadsABranchOnceAtATime\|TestGitLabProtectionItem\|TestProtectionReadCarriesTheLastPost\|TestTickPostsTheWaitingStatusOfUnapprovedGitLabHeads\|TestAFailedGitLabPostLeavesTheBranchUnprotected\|TestTheWaitingStatusNeverBuriesAnApproval\|TestRevokingALegacyGitLabApprovalPostsNothing\|TestAGitLabStatusNeedsTheMergeRequest\|TestTickBuildsARecordForAGitLabMergeRequest)$'` | 통과 |  | api |
| 51 | GitLab | 토큰 핫리로드·데몬 다시 시작 | #80 (#19) | `cd backend && go test ./internal/adapters/scm/gitlab/ -count=1 -run '^(TestSetHostsReplacesAllowlistAndTokens\|TestSetHostsSSHPortRemote\|TestSetHostsCredentialsAvailable\|TestSetHostsRefetchesCachedIdentities\|TestSetHostsConcurrentReaders\|TestSetHostsDoesNotWaitForIdentityRequest)$'`<br>`cd backend && go test ./internal/adapters/tracker/gitlab/ -count=1 -run '^(TestNew_SkipTokenPreflight\|TestSkipTokenPreflight_GitLabComFailsAtCallTime\|TestSetHosts_AllowsThenRejectsHost\|TestSetHosts_TokenRules\|TestSetHosts_DoesNotReadTokens\|TestSetHosts_Concurrent)$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^(TestLadoConnectionReachesAOGitLabAdaptersWithoutRestart\|TestLadoGitLabHubNeverGivesAStoredHostTheDefaultToken\|TestLadoGitLabHubKeepsHostsWhenTheStoreCannotBeRead\|TestLadoRepoClientsUseAReplacedStoredToken\|TestNewMultiTrackerWithOnlyHostTokensDoesNotWarn)$'`<br>`npm --prefix frontend test -- src/renderer/components/settings/DaemonRestartRow.test.tsx` | 통과 |  | adapters·api·fe |
| 52 | GitLab | 실행 중 파이프라인 pending 교착 | #84 (#83) | `cd backend && go test ./internal/adapters/scm/gitlab/ -count=1 -run '^(TestFetchCI_NoPipeline\|TestFetchCI_SkippedPipelineIsAPipeline\|TestFetchCI_NoPipelineVersionCachedPerHead\|TestFetchCI_HeadMismatchIsNotCached\|TestFetchCI_ExternalPipelineDoesNotHideRealCI\|TestFetchCI_ExternalPipelineRollsUpToWorse\|TestFetchCI_OnlyExternalPipeline\|TestFetchCI_NonExternalLatestSkipsLookback\|TestCommitChecksGuard_ExternalLatestWatchesRealCI\|TestCommitChecksGuard_NonExternalSingleRead\|TestCommitChecksGuard_RunningPipelineJobsFinish\|TestCommitChecksGuard_JobDurationDoesNotFlap\|TestCommitChecksGuard_ExternalLatestWatchesRealCIJobs\|TestCommitChecksGuard_FinishedPipelineSkipsJobs\|TestCommitChecksGuard_JobsReadFailure\|TestMRVersionCacheBounded)$'` | 통과 |  | adapters |
| 53 | GitLab | GitLab 전부 — 실제 왕복 | #52, #73, #78, #80, #84 | 병합 뒤 카나리 C5(본문 "병합 뒤 카나리 확인") | 해당 없음(격리 밖: 실제 GitLab 왕복. 병합 전에는 실사용으로 동작) |  | 통합 |
| 54 | 워크스페이스 | 다중 저장소 | #70 (#64) | `cd backend && go test ./internal/domain/ -count=1 -run '^(TestParseLadoPlanReadsRepos\|TestLadoPlanRepos\|TestLadoPlanOutsideRepos\|TestLadoMatchWorkspaceRepo\|TestLadoExecutionStateWithSeveralPRs\|TestLadoExecutionStateWithOnePRIsUnchanged\|TestLadoExecutionTrackedPRs\|TestLadoMergeBlockers\|TestLadoIntegrationApprovalRenewable\|TestLadoPartRunRepoHelpers)$'`<br>`cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestMultiRepoPartsRunMergesEachRepository\|TestMultiRepoConflictInOneRepositoryIsResolvedThere\|TestMultiRepoEachConflictingRepositoryGetsItsOwnMergeAttempts\|TestMultiRepoUnchangedRepositoryGetsNoPR\|TestMultiRepoPlanOutsideItsReposFails\|TestASingleWorkerKeepsThePlansRepos\|TestMultiRepoMergeLeftUnrecordedIsRecoveredInItsRepository\|TestAResolveWorkerWorksInThePRsRepository\|TestAResolveMovesOnToTheNextConflictingPR)$'`<br>`cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestTrackPinsOnePRPerRepository\|TestTrackLeavesASecondOpenPRUntracked\|TestTrackFollowUpPRAfterAMerge\|TestBackMergedFirstFrontStillVerifiedAndSettled\|TestGitLabRelativeRootMRIsVerifiedInItsChildRepository\|TestApproveTaskApprovesEveryPRWithOneProof\|TestApproveTaskRefusesWhileAPRIsNotReady\|TestApproveTaskWithARepositoryWithoutAPR\|TestMergeGateKeepsThePlansOrder\|TestSiblingRevokedAndApprovedAgain\|TestCrossRepoVerifiesInThePRRepository\|TestCrossRepoPRNotInWorkspaceFails\|TestSameRepoKeepsTheIssueRepository\|TestCrossRepoBaseNotDefaultNeedsConfirming\|TestCrossRepoResolvesTheDefaultBranchOncePerInterval\|TestUnreadablePRURLWarnsOnce\|TestTargetKeyNamesThePRRepository)$'` | 통과 |  | api |
| 55 | 워크스페이스 | 자산·git-lfs·worktree_dirty | #81 (#22) | `cd backend && go test ./internal/adapters/workspace/gitworktree/ -count=1 -run '^(TestLadoWorkspaceAssetsDefaultExcludesSkipVenvAndNestedNodeModules\|TestLadoWorkspaceAssetsEmptyExcludeCopiesEverything\|TestLadoWorkspaceAssetsSlashPatternMatchesFromRoot\|TestLadoWorkspaceAssetsSkipsOutsideLinksByDefault\|TestLadoWorkspaceAssetsKeepPointsWhereTheSourcePoints\|TestLadoWorkspaceAssetsKeepNeverLinksManagedDataOrGit\|TestLadoWorkspaceAssetsSkippedListIsCapped\|TestLadoWorkspaceAssetsCopyFailureHasSummary\|TestLadoGitLFSMissingFailsBeforeWorktreeAdd\|TestLadoGitLFSNotUsedCreatesWithoutGitLFS\|TestLadoGitLFSMissingInWorkspaceChildRollsBack\|TestLadoWrapWorktreeAddErrorKeepsTextAndSentinels\|TestLadoHooksDirGuardSingleRepo\|TestLadoHooksDirGuardWorkspaceProject\|TestLadoHooksDirGuardLeavesTrackedHooksAlone\|TestLadoHooksDirGuardIgnoresPathsOutsideTheWorktree)$'`<br>`cd backend && go test ./internal/service/importer/ -count=1 -run '^(TestLadoValidateWorkspaceImportFlagsMissingGitLFS\|TestLadoValidateProjectImportFlagsMissingGitLFS\|TestLadoValidateImportWithoutCommitSkipsGitLFSCheck)$'`<br>`cd backend && go test ./internal/gitlfs/ -count=1 -run '^(TestUsesLFS\|TestUsesLFSReadsTheGivenRef\|TestUsesLFSUnknownRef\|TestInstalled)$'`<br>`cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestWorktreeCheckListsTheDirtyPaths\|TestCommandsItemCarriesTheDirtyPaths\|TestTickAsksTheWorkerToCleanADirtyWorktree\|TestTickDoesNotTellAnEndedWorkerToClean\|TestTickRetriesTheCleanMessageAndForgetsASettledPR\|TestPruneDirtyForgetsExecutionsNotListed)$'`<br>`npm --prefix frontend test -- src/renderer/components/WorkspaceAssetsSettings.test.tsx` | 통과 |  | adapters·api·feboard |
| 56 | 워크스페이스 | 파트 브랜치 재사용·빈 병합 차단 | #66 (#60) | `cd backend && go test ./internal/adapters/workspace/gitworktree/ -count=1 -run '^(TestWorkspaceReuseExistingBranchKeepsLadoBranchAndMergesBack\|TestWorkspaceReuseExistingBranchOffKeepsSuffixedBranch\|TestWorkspaceReuseExistingBranchRejectsUnsafeRequests\|TestWorkspaceReuseExistingBranchFailureRemovesWorktreesAndKeepsBranch)$'`<br>`cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestAPartDoneWithoutACommitFailsTheRun\|TestRunWorkersAskToReuseExistingBranch\|TestAWorkspacePartsRunMergesInTheIssuesRepository\|TestAWorkspacePartsPlanOutsideTheRepositoryFails)$'` | 통과 |  | adapters·api |
| 57 | 워크스페이스 | PR 저장소 기준 검증 | #63 (#59) | `cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoPRRepo)$'`<br>`cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestCrossRepoVerifiesInThePRRepository\|TestCrossRepoPRNotInWorkspaceFails\|TestSameRepoKeepsTheIssueRepository\|TestCrossRepoBaseNotDefaultNeedsConfirming\|TestCrossRepoResolvesTheDefaultBranchOncePerInterval\|TestUnreadablePRURLWarnsOnce\|TestTargetKeyNamesThePRRepository\|TestCrossRepoApprovalWithRealGit)$'` | 통과 |  | api |
| 58 | 운영 | 지식 저장소 | #56 (#24) | `cd backend && go test ./internal/service/ladoknowledge/ -count=1 -run '^(TestWriteNewNoteAndUpdate\|TestWritePermissions\|TestConcurrentWritesWithSameBase\|TestExternalEditIsAdopted\|TestWriteRefusals\|TestWriteNoteCap\|TestForeignAndClaim\|TestForeignByPathWithoutRootCommit\|TestUnreadableNoteIsNotWrittenOver\|TestFreshness\|TestFreshnessWithoutSourcesCallsNoGit\|TestFreshnessBaseRef\|TestIndexOfMissingFolderAndUnknownProject\|TestClaudeProjectDirName\|TestSlugify\|TestImportClaudeMemory\|TestImportClaudeMemoryPaths\|TestImportFromArchivedProject\|TestImportMakesOwner)$'`<br>`cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoPlanWorkerAllowsAKnowledgeNoteInLadosForm\|TestLadoPlanWorkerDenyMessageNamesTheKnowledgeForm\|TestLadoKnowledgeWriteSendsTheNoteAsTheSession\|TestLadoKnowledgeWriteShowsAChangedNote\|TestLadoKnowledgeWriteUsageErrors)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoProjectKnowledgeCard.test.tsx` | 통과 |  | api·feboard |
| 59 | 운영 | 지식 정원사(보관·합치기) | #117 (#113) | `cd backend && go test ./internal/service/ladoknowledge/ -count=1 -run '^(TestGardenSettings\|TestGardenDueStaleCount\|TestGardenDueNoteCount\|TestGardenIndexOverflowWithNothingToDo\|TestGardenRunLifecycle\|TestGardenerWriteIsFresh\|TestGardenChangeLimit\|TestGardenFailedRunKeepsChanges\|TestGardenAttemptSessions\|TestGardenWorklistGroups\|TestGardenWorkspaceProject\|TestCutWorklist\|TestGardenLargestReports\|TestGardenDamagedState\|TestGardenRunNeedsLadoMode\|TestArchiveAndRestore\|TestArchivedRevisionsDoNotCollide\|TestWriteSessionsOnlyRefusals\|TestNoteCapAfterArchive\|TestOwnerRestore\|TestArchiveRetention\|TestLargestArchiveLog\|TestUnreadableArchiveLog\|TestArchivePermissions\|TestMerge\|TestMergeUndoesOnFailure\|TestNotesCreatedByRun)$'`<br>`cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestDueKnowledgeStartsAGardenerWithThePlanStage\|TestGardenAsksEachProjectEveryHalfHour\|TestOneGardenerRunsAtATime\|TestAGardenerWaitsWithoutAnAlert\|TestGardenerSpawnFailures\|TestAGardenerStopsOnceItsRunIsDone\|TestGardenerFailures\|TestGardenerGoesOnAfterARestart\|TestGardenerMessagesShowTheDomainReportCommand)$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^(TestWireLadoGatesKnowledgeGardenersOnTheirRun)$'` | 통과 |  | api |
| 60 | 운영 | 로그 감시·대상별 이슈 저장소 | #88 (#87), #93 (#91) | `cd backend && go test ./internal/service/ladologwatch/ -count=1`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^(TestWireLadoLogWatchFollowsOnlyWhatIsTurnedOnAndClosesOnShutdown\|TestWireLadoLogWatchChecksTargetRepositoriesAgainstTheWorkspace)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoLogWatchCard.test.tsx src/renderer/components/lado/LadoCardWatch.test.tsx` | 통과 |  | api·feboard |
| 61 | 운영 | 운영 DB SQL 통합 승인 | #98 (#97) | `cd backend && go test ./internal/service/ladodbchange/ -count=1`<br>`cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestDBChangesItemOnlyWhenTheSettingsAreOn\|TestDBChangesHoldTheIntegrationStatus\|TestMergeGateRefusesPendingDBChanges\|TestSettleTellsTheDBChangesFirst\|TestDBChangeSecretNamesExcludeTheRunnersVariables)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoDBChangeSettingsCard.test.tsx` | 통과 |  | api·feboard |
| 62 | 운영 | 계정 한도 해제·0019 이동 | #94 (#92), #96 (#95) | `cd backend && go test ./internal/service/ladowatch/ -count=1 -run '^(TestLimitRecordsTheLoginAndLiftsWhenItChanges\|TestLaunchAccountLimitLiftsWhenTheLoginChanged\|TestLimitHoldsWhenTheLoginIsTheSameOrUnknown\|TestLoginIsCheckedOnceAMinuteAKey\|TestLaunchDoesNotWaitForARunningCheck\|TestLiveLimitKeepsItsFirstLoginOverALaterRecord\|TestEarlyReleaseResumesLimitedWorkersOfEveryProject\|TestEarlyReleaseKeepsTheResumeCap\|TestReleaseAtTheResetWaitsForTheResumeDelay\|TestOlderSessionDoesNotHoldAnEarlyReleasedAccountAgain\|TestLimitAndReleaseTellEveryLadoProject\|TestReleaseAccountLimitByHand\|TestReleaseRecordsNoEmail\|TestParseLimitReadsTheRealMessages\|TestParseLimitTakesAResetJustPassedAsThisMinute)$'`<br>`cd backend && go test ./internal/service/agentaccounts/ -count=1 -run '^(TestAccountFingerprint)$'`<br>`cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^(TestLadoMigrate0019AddsAccountLimitReleaseColumns\|TestLadoMigrate0019ReleaseChecks\|TestLadoMigrate0019ReleasePublishesNothing\|TestLadoMigrate0019StepsKeep0018)$'`<br>`cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoLimitsTable\|TestLadoLimitsEmptyAndNoHint\|TestLadoLimitsJSON\|TestLadoLimitsRelease\|TestLadoLimitsUsageErrors\|TestLadoLimitsReleaseSurfacesDaemonErrors)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoAccountLimitRelease.test.tsx` | 통과 |  | api·session·storage·feboard |
| 63 | 운영 | 자기 squash 병합 겹침 | #79 (#75) | `cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestTickKeepsTheApprovalOfAPRTheHostMerged\|TestTickRevokesWhenTheHostCannotBeRead\|TestTickKeepsTheApprovalOfASiblingTheHostMerged\|TestMergeGateDoesNotAskTheHostWhetherThePRMerged)$'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoApprovalRevokedAfterTheMergeCountsForTheMergedHead)$'` | 통과 |  | api·storage |
| 64 | 운영 | 운영 기능 — 실제 로그 감시·SQL 없음 경로 | #88, #93, #98 | 병합 뒤 카나리 C6(본문 "병합 뒤 카나리 확인") | 해당 없음(격리 밖: 실제 Docker 로그·운영 DB. 병합 전에는 실사용으로 동작) |  | 통합 |
| 65 | CI | macOS 건너뛰기 | #115 (#114) | main 최근 CI(`gh run list --repo LJY981008/agent-orchestrator-fork --branch main`)에서 macOS 작업이 skipped 이고 macOS 행렬 항목이 없는지 본다. 병합 뒤: PR head 의 모든 macOS 작업(upstream frontend.yml 의 macos-26-intel·macos-latest 포함)이 skipped 이고 queued 로 남지 않는지 `gh pr checks` | 통과(0d79ac5360 의 Frontend 46814021068: mac-update-helper skipped; CLI E2E 46814021056: native 행렬에 ubuntu·windows 만, macOS 없음) |  | merge·통합 |
| 66 | CI | SQLite race 시간(sqlite-race 6샤드 → upstream storage-race 대체 예정) | #100 (#99) | 병합 전: main 의 Go 실행에서 sqlite-race 6샤드 중 가장 긴 소요 시간과 결론. 병합 뒤: PR head 의 storage-race 소요 시간·결론(대체) | 통과(0d79ac5360 의 Go 46814021103: sqlite-race (0)~(5) 모두 success, 가장 긴 샤드 (5) 658초, go test -timeout 20m 안) |  | merge·통합 |
| 67 | CI | Go·프런트·Gitleaks CI 전체(main 최근 실행) | #115, #100 | main 최근 CI 의 워크플로 결론. 병합 뒤: PR head 의 같은 워크플로와 ci-ok·Gitleaks | 통과(0d79ac5360: Go 46814021103·Frontend 46814021068·CLI E2E 46814021056·Mobile 46814021066·e2e-gate tests 46814021093·gitleaks 46814021080 모두 success) |  | merge·통합 |

### 첫 부모 커밋과 행의 대조

`git log --first-parent --format='%h %s' 55b02b848d..0d79ac5360` 의 59개 커밋이 모두 행에 있다. 커밋 제목의 `#N`(PR·이슈 번호) 92개도 모두 PR 열에 있다(`git log --first-parent --format=%s 55b02b848d..0d79ac5360 | grep -oE '#[0-9]+' | sort -u`).

| 커밋 | 제목 | 행 |
|---|---|---|
| `0d79ac5360` | feat(lado): 응답 언어 설정을 모든 세션 지시문과 오케스트레이터 알림에 넣는다 (#116) (#118) | 18, 39 |
| `956987216a` | feat(lado): 지식 노트 보관·합치기와 자동 정리(정원사)로 노트를 최신으로 유지한다 (#113) (#117) | 59 |
| `a9d71ede2b` | feat(lado): 채팅 원본 이벤트와 활동 출력을 보관 기간 뒤 정리하고 /clear 이전 글을 접는다 (#110) (#112) | 40 |
| `cbf37a1ed5` | ci: 포크 PR·push CI 에서 쓰지 않는 macOS 작업을 건너뛴다 (#114) (#115) | 65, 67 |
| `77cc37dc19` | fix(chat): 긴 대화의 turn 조회에 색인을 더하고 실패한 시작 재연결을 다시 시도한다 (#109) (#111) | 41, 42 |
| `06b9be960f` | feat(lado): 프로젝트마다 단계별(계획·검수·실행·통합·해결) 워커의 모델과 effort 를 정한다 (#103) (#108) | 32 |
| `b65d59e934` | fix(lado): 새 프로젝트의 겹침 대기(overlapWait) 기본값을 꺼짐으로 바꾼다 (#101) (#102) | 31 |
| `4da2c031d7` | feat(lado): PR 의 운영 DB SQL 을 통합 승인에 묶어, 승인하면 SQL 적용과 병합이 함께 일어나게 한다 (#97) (#98) | 61, 64 |
| `9071df69e9` | ci(go): sqlite-race 를 6샤드·측정 시간 기준으로 나눠 20분 제한을 넘지 않게 한다 (#99) (#100) | 66, 67 |
| `90d7d3fa99` | fix(lado): 계정 한도 해제 마이그레이션을 0019 로 옮겨 중복된 0018 때문에 DB 가 열리지 않던 문제를 고친다 (#95) (#96) | 62 |
| `044c388792` | feat(lado): 계정 전환을 감지하고 손으로 풀 수 있게 해, 계정 한도가 새 워커를 리셋까지 붙잡지 않게 한다 (#92) (#94) | 62 |
| `f5cebf3ec8` | feat(lado): 로그 감시 대상마다 이슈를 올릴 저장소를 고른다 (#91) (#93) | 60, 64 |
| `19b967e53d` | fix(lado): 한 관측의 리뷰 코멘트를 워커에게 메시지 하나로 묶어 보낸다 (#89) (#90) | 44, 47 |
| `1d09aafc03` | feat(lado): 운영 서버 Docker 로그의 오류를 감지해 이슈·카드·계획 요청을 만들고 보드에 빨간 테두리로 보인다 (#87) (#88) | 60, 64 |
| `86824c67c6` | fix(lado): 리뷰 반영 뒤 스레드를 ao pr resolve-comments 로 닫도록 안내하고 남은 스레드를 LADO 가 알린다 (#85) (#86) | 45, 47 |
| `5227338b45` | fix(lado): GitLab 실행 중 파이프라인의 job 종료를 관찰해 승인 전 pending 교착을 푼다 (#83) (#84) | 52, 53 |
| `0b30c4d6db` | feat(lado): 워크스페이스 세션 준비 실패 해결 — 자산 제외·루트 밖 링크 정책, git-lfs 점검, worktree_dirty (#22) (#81) | 55 |
| `206b548e3f` | feat(lado): 프로젝트 스킬·에이전트를 워커 지시문에 전문가 목록으로 알리고 로컬 설정에서 저장소 파일을 따로 묶는다 (#29) (#82) | 30 |
| `31e7d1331c` | fix(lado): 워커가 세션 브랜치 밖에서 연 PR/MR 을 세션에 붙이고 이유를 보여 준다 (#71) (#77) | 46, 47 |
| `8f15a12f88` | feat(lado): 토큰을 저장하면 데몬 재시작 없이 GitLab 감시에 반영하고, 설정에서 데몬을 다시 시작한다 (#19) (#80) | 51, 53 |
| `7863a5e1cc` | fix(chat): 채팅 승인·질문 대기를 blocked 로 기록하고 입력 없이 컴포저에 바로 띄운다 (#39) (#74) | 37 |
| `beadcd33cf` | fix(lado): PR 자신의 squash 병합을 base 겹침으로 보고 승인을 철회하지 않는다 (#75) (#79) | 63 |
| `6f87e0615b` | feat(lado): GitLab 통합 보호(보호 브랜치·상태 게시)와 파이프라인 없는 MR 병합 (#21) (#78) | 50, 53 |
| `c8451e4697` | feat(lado): 계획 워커가 작업 크기에 맞게 파트를 나눈다 (#69) (#76) | 29 |
| `13160e1758` | feat(lado): GitLab 워커가 glab 없이 push 옵션으로 MR 을 열도록 지시한다 (#20) (#73) | 49, 53 |
| `f0b1d3ec7e` | feat(lado): 계획 검토 레인을 계획과 대기열 사이에 둔다 (#30) (#72) | 27, 28 |
| `1dd06513f2` | feat(lado): 워크스페이스 작업이 여러 하위 저장소의 통합 브랜치와 PR 을 함께 추적·승인한다 (#64) (#70) | 54 |
| `48a1e1a2d1` | fix(chat): /clear 직후 재시작해도 새 대화로 이어지고 브랜치 소유자 규칙을 한곳에 둔다 (#68) | 36 |
| `5cf1553285` | fix(lado): 워크스페이스에서 PR 이 열린 저장소 기준으로 검증한다 (#59) (#63) | 57 |
| `096433dd8f` | fix(lifecycle): 리뷰 스레드의 워커 답글을 다시 워커에게 주입하지 않는다 (#48) (#67) | 43, 47 |
| `2f1d1836c2` | fix(lado): 워크스페이스 파트 실행이 LADO 파트 브랜치를 그대로 쓰고 빈 병합을 막는다 (#60) (#66) | 56 |
| `2f35a37d68` | fix(lado): 새 리비전 파트 실행 중 칸반에서 카드가 사라지지 않게 한다 (#62) | 26 |
| `2ce2568dd5` | feat(lado): 오케스트레이터가 받은 개발자 지시를 LADO 가 실행 중인 워커에게 전달 (#49) (#58) | 38 |
| `732423e731` | feat(lado): 프로젝트 지식 저장소로 앱 세션이 프로젝트 맥락을 이어 쓴다 (#24) (#56) | 58 |
| `2b9fa77d4f` | feat(chat): 오케스트레이터 /clear 전에 프로젝트 메모를 남기고 새 대화가 읽는다 (#55) | 35 |
| `3ef1db7618` | feat(lado): 겹침 허용 운영 — 충돌 알림 고정, 기준 브랜치 이동 검증·승인 철회, 충돌 해결 워커 (#57) | 25 |
| `847abe7a36` | feat(lado): 자체 호스팅 GitLab 도 GitHub 처럼 — SSH 포트 MR 추적, AO 리뷰 게시, 기준 브랜치 push 차단 (#44) (#52) | 48, 53 |
| `a67b1bc2e0` | feat(lado): LADO 모드 오케스트레이터를 작업 보조자로 정의한다 (#54) | 34 |
| `2ada4ee77f` | feat(lado): 워커 관리 — 컨텍스트 상한, 사용량 알림, 멈춘 워커 재개 (#42) (#47) | 24 |
| `0cc546cd80` | feat(chat): 채팅에서 /clear와 @browser(Claude in Chrome)를 쓴다 (#45) | 33 |
| `14e06e750d` | chore: 체인 러너 하네스를 걷어 낸다 [skip ci] | 19 |
| `944f5f9cf3` | feat(lado): 작업 단계별 소요 시간과 조사 비용을 기록한다 (#43) | 23 |
| `4e29f72591` | feat(lado): 작업 하나를 여러 워커가 병렬 파트로 나눠 한다 (#38) | 22 |
| `97e9a70508` | feat(lado): 계획 워커가 계획을 쓰고 오케스트레이터는 알림만 받는다 (#37) | 20, 21 |
| `7863bfe68c` | Merge pull request #31 from LJY981008/ao/lado-review-fixes/root | 15, 16, 17 |
| `1112300fc6` | Merge pull request #14 from LJY981008/feat/lado-local-setup | 14, 18 |
| `5f5171adce` | Merge pull request #13 from LJY981008/feat/lado-queue-dispatcher | 12, 13, 18 |
| `3659fb9531` | Merge pull request #12 from LJY981008/docs/lado-release-step | 19 |
| `b1352a2f10` | Merge pull request #11 from LJY981008/feat/lado-rules-core | 11, 18 |
| `db167dcaf3` | Merge pull request #10 from LJY981008/chore/lado-chain-harness | 19 |
| `c9ed1e754d` | Merge pull request #9 from LJY981008/docs/lado-readme | 19 |
| `d240943003` | Merge pull request #8 from LJY981008/feat/lado-plan-approval | 9, 10 |
| `ffdaecce57` | Merge pull request #6 from LJY981008/feat/lado-issue-tasks | 8 |
| `77fe581a5b` | Merge pull request #5 from LJY981008/feat/lado-worker-gate | 7 |
| `ec9c1ce15f` | Merge pull request #4 from LJY981008/feat/lado-storage-track | 5, 6 |
| `10aa7541a7` | Merge pull request #7 from LJY981008/chore/lado-korean-default | 3, 4 |
| `91a92131e7` | Merge pull request #3 from LJY981008/feat/lado-login-start | 2 |
| `a8f902262c` | Merge pull request #2 from LJY981008/chore/lado-fork-defaults | 1 |
| `652f5597b0` | Merge pull request #1 from LJY981008/docs/lado-spec | 19 |

### 행별 명령(복사용)

<details>
<summary>자동 테스트 행의 명령 원문 (저장소 루트에서)</summary>

```bash
# 1. 포크 기본값 (#2)
npm --prefix frontend test -- src/main/lado-fork-defaults.test.ts
# 2. 로그인 시 시작 (#3)
npm --prefix frontend test -- src/main/lado-autostart.test.ts
# 3. 한국어 기본 (#7)
npm --prefix frontend test -- src/main/lado-ui-locale.test.ts src/main/ui-settings.test.ts
# 5. LADO 저장소 트랙·감사 로그 (#4)
cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^(TestOpenAppliesLadoTrackInItsOwnVersionTable|TestMigrateAppliesLadoTrackAfterUpstreamOnUpgrade|TestReopenLeavesLadoTrackUnchanged|TestReopenKeepsTheAuditLogAppendOnly|TestOpenRecreatesLadoChangeTriggersAfterUpstream|TestMigrateDropsLadoChangeTriggersBeforeUpstreamRebuilds|TestLadoMigrateCreatesRuleTables|TestLadoMigrateCreatesQueueTables|TestLadoQueueMigrationRoundTrip|TestLadoMigrateCreatesSetupTables|TestLadoMigrateCreatesVerifyTables|TestLadoVerifyTablesPublishExecutionEvents|TestLadoMigrate0008DownRemovesWhatItAdded|TestLadoMigrate0008SettlesEarlierExecutions)$'
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestAppendLadoAuditEventChainsEachEntryToThePreviousOne|TestAppendLadoAuditEventDefaultsAnEmptyPayloadToAnObject|TestAppendLadoAuditEventRejectsIncompleteEvents|TestLadoAuditEventsRefuseUpdatesAndDeletes|TestVerifyLadoAuditChainFindsTheEntryAfterAnEdit|TestAppendLadoAuditEventKeepsOneChainUnderConcurrentWriters)$'
# 7. 워커 게이트 (#5)
cd backend && go test ./internal/service/ladogate/ -count=1
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestLadoSendOriginReadsTheDeliveryFacts|TestSpawnRefusedByTheWorkGateCreatesNothing|TestSpawnAllowedByTheWorkGateProceeds|TestSendRefusedByTheWorkGateDeliversNothing|TestSendRefusedByTheWorkGateStagesNoAttachment|TestSendTellsTheWorkGateWhoSent|TestLadoRelayLabelPassesTheGateOnlyWithoutASenderSession|TestLadoRelayLabelReachesAChatWorker|TestLadoPromptSectionComesFromTheSource|TestWorkerSystemPromptAsksForTheLadoSection|TestOrchestratorSystemPromptKeepsTheLadoRole|TestSwitchAgentAsksTheLadoGate|TestStartInterfaceTransitionAsksTheLadoGate|TestResolveDefaultBranchAsksTheWorkspace|TestRestoreAsksTheLadoGate)$'
cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestLadoGateRefusesAnotherSessionsMessageBeforeDelivery|TestLadoGateLeavesSteerRecoveryAlone|TestLadoGateLetsAPersonsMessageThrough|TestSetTurnSettingsUsesTheLadoCap|TestSetConfigOptionAsksTheLadoGate|TestLadoReadOnlySessionStartsReadOnly)$'
# 8. 이슈 작업 (#6)
cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestCreateMakesOneIssueAndLinksIt|TestCreateNeedsALadoProject|TestCreateChecksTheText|TestCreateKeepsNothingWhenTheTrackerRefuses|TestCreateFindsAnIssueWhoseAnswerWasLost|TestCreateKeepsNothingWhenNoIssueWasCreated|TestCreateLeavesAnUnconfirmedTaskForTheNextPass|TestRestartResolvesTasksWithoutAnIssue|TestStartStopsWithItsContext|TestImportWritesNothingToTheTracker|TestImportableIssuesLeaveOutIssuesWithALiveTask|TestRefreshAllRecordsIssueChanges|TestGetFallsBackToTheLastObservation|TestCancelAndPreferences|TestSelfManagedGitLabRefsKeepTheHost|TestCreateWithoutAToken|TestRepositoriesListAWorkspacesChildrenWithAnOrigin|TestWorkspaceTaskGoesToTheChosenRepository|TestWorkspaceImportsFromEveryRepository|TestWorkspaceReportsARepositoryItCannotRead|TestWorkspacePendingTaskResolvesInItsRepository|TestWorkspaceWithoutARepositoryOrigin)$'
cd backend && go test ./internal/adapters/tracker/github/ -count=1 -run '^(TestLadoCreateIssuePostsTitleAndBody|TestLadoCreateIssueAnswersWithoutAnIssueAreNotCreated|TestLadoCreateIssueUnknownOutcomes|TestLadoCreateIssueSendsNothingWithoutAToken|TestLadoCreateIssueRefusesOtherRepositories|TestLadoCheckAccess|TestLadoCheckAccessRejectedToken|TestLadoLogin|TestLadoIssueCommentsFollowsPagesInOrder|TestLadoIssueCommentsTrustsOwnersMembersAndCollaborators|TestLadoIssueCommentsDeletedAccountIsAnUntrustedGhost|TestLadoIssueCommentsReadsTheNewestPages|TestLadoIssueCommentsStopsAfterTenPages|TestLadoIssueCommentsFailedAnswers|TestLadoIssueCommentsUnreadablePageFailsTheCall|TestLadoIssueCommentsRefusesOtherIssues)$'
npm --prefix frontend test -- src/renderer/components/lado/LadoImportIssuesDialog.test.tsx
# 9. 계획 승인·presence (#8)
cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestWatchPlansPinsEachVersionOfARequestMadeBeforePlanWorkers|TestWatchPlansRecordsProblemsAndSkipsTamperedVersions|TestApprovePlanBindsTheExactRevision|TestApprovePlanStoresTheRuleSnapshot|TestApprovePlanRefusesChangedRules|TestApprovePlanMapsADeletedRuleToRulesChanged|TestApprovePlanNeedsThePolicySHA|TestTaskStateFollowsRuleChanges|TestApprovePlanQueuesTheTask|TestApprovalAgainFollowsTheTaskState|TestApprovalRefusedWhileThePRIsVerifiedOrIntegrated|TestListResolvesTheRulesOfApprovedTasksAtOnce|TestReviewRequiredTaskCanBeApprovedAgain|TestRequestsMadeBeforePlanWorkersAreStillDelivered|TestViewShowsIssueChangesSinceThePlan|TestPlansNeedAnOpenTaskInALadoProject|TestPromptSourceAddsTheSectionOnlyInLadoMode|TestRenderIssueFileFencesEveryText|TestPlanViewCountsThePartsFiles|TestPlanViewKeepsAFailedFileCount|TestPlanViewWithoutPartsListsNoFiles)$'
cd backend && go test ./internal/service/ladopresence/ -count=1
npm --prefix frontend test -- src/main/lado-presence.test.ts
# 11. 규칙 코어 (#11)
cd backend && go test ./internal/service/ladopolicy/ -count=1
npm --prefix frontend test -- src/renderer/components/settings/RulesSection.test.tsx src/renderer/components/lado/LadoProjectRulesSection.test.tsx
# 12. 큐·디스패처 (#13)
cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestDispatchSpawnsAnApprovedTask|TestDispatchStopsAtTheFirstFailingCheck|TestIssueEditedAfterApprovalNeedsReview|TestUnsupportedAgentBlocksWithoutSpawning|TestDispatchRetriesThenFails|TestDispatchKeepsTokensOut|TestTickClaimsWithinTheGlobalCap|TestTickHandsBackClaimsWhenStopping|TestDispatchStopsAWorkerItsTaskNoLongerWants|TestDispatchLeavesALostClaimToRecovery|TestBaseCheckFindsTheBranchAOStartsFrom|TestStartDispatchesAtOnceAndStops|TestOneWorkerPerTask|TestUnreadableIssueBacksOff|TestDeletedIssueFailsTheEntry|TestDisplayNameFitsAO|TestIssueBackoffSurvivesAnEarlierWait|TestAdmissionHoldsAtTheCaps|TestMemoryTightHoldsWhenEnabled|TestMemoryTightThresholds|TestModeOffProjectsWait|TestFullProjectsAreNotClaimed|TestLeaseStartsAtTheClaim)$'
# 14. 로컬 설정 채택 (#14)
cd backend && go test ./internal/service/ladosetup/ -count=1
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestPrepareWorkspaceBuildsTheLadoHomeFirst|TestChatResumeBuildsTheLadoHome|TestSafeNativeTranscriptPathFollowsProjectsLink|TestApplyLadoSetupHomeMarksPlanWorkers|TestLadoReadOnlySessionsAreMarked|TestChatMCPListsCarryAdoptedCodexServers|TestLadoPromptSectionKnowsTheHarness)$'
cd backend && go test ./internal/adapters/agent/codex/ -count=1 -run '^(TestCodexAdapterAppendsLadoOverrides|TestCodexAdapterAppendsTheLadoCompactLimit)$'
cd backend && go test ./pkg/agentcreds/ -count=1 -run '^(TestCredentialsFileFollowsSecureStorageDir)$'
npm --prefix frontend test -- src/renderer/components/settings/LocalSetupSection.test.tsx
# 15. 검증·통합 승인 (#31 (#15))
cd backend && go test ./internal/service/ladoverify/ -count=1
cd backend && go test ./internal/service/pr/ -count=1 -run '^(TestMergeAsksTheGate|TestMergeWaivesAMissingPipelineOnlyThroughTheGate|TestMergeBlockers)$'
cd backend && go test ./internal/daemon/ -count=1 -run '^(TestWireLadoWorkStartsTheVerifier|TestLadoReviewsAskAOAndReturnTheCreatedRuns)$'
npm --prefix frontend test -- src/renderer/components/lado/LadoVerificationSection.test.tsx
# 20. 계획 워커 (#37 (#27))
cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestRequestPlanStartsAPlanWorkerWithoutTheOrchestrator|TestPlanWorkerSkipsTheReviewOfASmallPlanAndPinsTheFinal|TestPlanWorkerReviewsALargePlanWithACritic|TestPlanWorkerCritiqueFailsTwiceThenTheDesignerSaysSo|TestCriticRemindersAreForgottenOnceTheReviewEnds|TestChangeRequestStartsANewPlanWorkerWithThePreviousRevision|TestPlanWorkersWaitForASlotAndMemory|TestPlanWorkerFailures|TestPlanWorkerRemindsOnceThenGivesUp|TestSubmitPlanAndCritiqueRefuseWhatTheRequestDoesNotTake|TestSubmitPlanReportsAPlanFileItCannotWrite|TestAnUnreadableDraftIsReviewed|TestSubmitCritiqueValidatesTheFindings|TestRequestPlanNamingACommentAsThePlan|TestPlanWorkerSectionsUseTheRoleRules)$'
cd backend && go test ./internal/adapters/chatdriver/claudeacp/ -count=1 -run '^(TestClaudeSessionMetaGivesPlanWorkersTheirToolLists)$'
cd backend && go test ./internal/service/ladogate/ -count=1 -run '^(TestAuthorizeSpawnGrantsPlanWorkersOnlyToLADO|TestPlanWorkersStayBelowBypassAndReadOnly)$'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestLadoAPI_SubmitPlanAndCritique|TestLadoAPI_TaskAndPlanShowThePlanWorker)$'
# 22. 병렬 파트 (#38 (#32))
cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestAPartsRunMergesItsPartsAndStartsTheIntegrationWorker|TestAPartThatEndsWithoutDoneIsRetriedThenFailsTheTask|TestCancellingATaskStopsItsPartWorkers|TestPartsWaitForAWorkerSlot|TestAMergeIsNotAppliedTwiceAfterARestart|TestTwoTasksRunTheirPartsAtOnce|TestTheTaskCapCountsTasksNotWorkers|TestAPartWhoseWorkerDoesNotStartWaitsBeforeItTriesAgain|TestAMergeWorkersBranchIsMergedOntoAMovedIntegrationBranch|TestATaskApprovedAgainRunsItsPartsOnNewBranches|TestAMergeWorkersMoveIsRecordedAfterARestart|TestAnIntegrationWorkerThatDoesNotStartWaitsBeforeItTriesAgain)$'
cd backend && go test ./internal/domain/ -count=1 -run '^(TestParseLadoPlanReadsParts|TestParseLadoPlanWithoutPartsStaysAsItWas|TestParseLadoPlanRefusesBadParts|TestLadoPathsOverlap|TestLadoRunClientRequestIDsRoundTrip|TestLadoPartBranches|TestATaskRunningPartsIsRunning|TestParseLadoPlanReadsAllowEmpty|TestLadoPlanOutsideRepo|TestLadoPlanWarnsOfASmallPlanSplit|TestLadoPlanPartWarnings|TestParseLadoPlanKeepsSizeOutOfProblems)$'
npm --prefix frontend test -- src/renderer/components/lado/LadoParts.test.tsx
# 23. 단계별 타이밍 (#43 (#34))
cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestRefreshMetricsStoresThePlanSessionsWithoutARevision|TestTaskAndProjectTimings)$'
cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoTimingsTaskTable|TestLadoTimingsProjectTable|TestLadoTimingsJSON|TestLadoTimingsUsageErrors|TestLadoTimingsSurfacesDaemonError|TestLadoHelpCoversEveryLadoCommand)$'
npm --prefix frontend test -- src/renderer/components/lado/LadoTaskTimings.test.tsx
# 24. 워커 관리(컨텍스트 상한·사용량·재개) (#47 (#42))
cd backend && go test ./internal/service/ladowatch/ -count=1
cd backend && go test ./internal/service/ladousage/ -count=1
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestChatResumeGetsClaudeChromeWithoutASetupHome|TestClaudeChromeOverridesTheProjectEnvForLadoWorkers|TestApplyLadoSetupHomeGivesClaudeChromeToTheStartingAgent|TestChatSpawnGetsTheCompactWindowAndThePlanFolder|TestChatResumeGetsTheCompactWindowWithoutASetupHome|TestChatResumeOfAProjectWithoutLadoModeGetsNoCompactWindow|TestApplyLadoSetupHomePutsTheCompactWindowOnEveryAgentStart|TestLadoChatDirectoriesKeepsTheCallersSlice)$'
npm --prefix frontend test -- src/renderer/components/lado/LadoWatchSettingsCard.test.tsx
# 25. 겹침 허용 운영 (#57 (#53))
cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestTickRevokesAnApprovalOnceTheBaseOverlaps|TestTickRetriesThePendingStatusOfARevokedApproval|TestTickKeepsTheApprovalWhenTheBaseAdvances|TestTickSendsTheBaseOverlapToTheOwner|TestTickFetchesTheBaseEveryTwoMinutesAndAfterAMerge|TestUrgentFirstOrdersTheMovedTarget|TestMergeGateChecksTheBaseOfAnApprovedHead|TestBaseMovedUnderTheHead|TestBaseRecordHashUnchangedWithoutAMove)$'
cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestAResolveWorkerTakesTheConflictOfAnExitedRun|TestAResolvePushSeenLateAfterDoneCounts|TestTwoFailedResolvesLeaveThePRToAPerson|TestAResolveWorkerAskingForADecisionNeedsAPerson|TestAClearedResolveStopsItsWorkerAndANewConflictGetsANewOne|TestAResolveWorkerIsNotToldTwiceOfABaseOverlap|TestAResolveWorkerHearsOfNewConflictsAndStopsWithTheMerge|TestAResolveStartStoppedBeforeItsLinkIsLinkedLater|TestAResolveWorkerThatDidNotStartIsCleared)$'
cd backend && go test ./internal/lifecycle/ -count=1 -run '^(TestLadoRunWorkerGetsEachMergeConflictOnce|TestLadoRunWorkerAtAnUntrustedWaitingInputGetsNoConflictNudge|TestLadoRunWorkerExitedOrTerminatedGetsNoConflictNudge)$'
# 26. 새 리비전 중 카드 유지 (#62 (#61))
cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestQueueListsTheOpenEntries|TestExecutionShowsWhatTheWorkerRuns|TestSetSettingsAuditsTheChangeAsTheAPI)$'
npm --prefix frontend test -- src/renderer/components/lado/LadoLanes.test.tsx
# 27. 계획 검토 레인 (#72 (#30))
npm --prefix frontend test -- src/renderer/components/lado/LadoLanes.test.tsx
npm --prefix packages/product-ui test -- src/SessionsBoardView.test.tsx
# 29. 파트 크기 (#76 (#69))
cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestCriticPromptStatesThePartSizingLimits|TestCriticPromptListsASmallSplitPlan|TestCriticPromptListsAPartOfManySteps|TestCountPartFilesInOneRepository|TestCountPartFilesInAWorkspaceRepository|TestCountPartFilesCountsAFileOnce|TestPartFilesCacheEmptiesWhenFull|TestExecGitListsTheFilesOfACommit)$'
# 30. 프로젝트 스킬·에이전트 목록 (#82 (#29))
cd backend && go test ./internal/service/ladosetup/ -count=1 -run '^(TestProjectReferencesListsSkillsAgentsAndInstructions|TestProjectReferencesNamesOnOneLine|TestProjectReferencesLeavesOutTheAgentRulesFile|TestProjectReferencesDoesNotFollowLinks|TestProjectReferencesSkipsLargeFiles|TestProjectReferencesProjectsWithoutAList|TestProjectReferencesSkipsControlCharacterPaths)$'
cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestReferencesSectionGivesEachRoleItsSentences|TestReferencesSectionListsByTool|TestReferencesSectionLimits|TestReferencesSectionLeftOut)$'
# 31. 새 프로젝트 overlapWait 기본값 (#102 (#101))
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoProjectSettingsDefaultToModeOff|TestSetLadoModeStoresTheLatestChoice|TestLadoOverlapWaitDefaultsOffForNewProjects)$'
# 32. 단계별 모델·effort (#108 (#103))
cd backend && go test ./internal/service/ladostage/ -count=1
cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestASingleExecutionSpawnsWithItsStageAgent|TestStageSettingsAfterApprovalWithTheRules)$'
cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestPlanAgentFollowsTheStageSettings|TestPlanWorkersSpawnWithTheirStageAndAuditIt|TestPlanWorkerStartedAuditsTheOrchestratorValue)$'
npm --prefix frontend test -- src/renderer/components/lado/LadoStageAgentsCard.test.tsx
# 33. /clear·@browser(Claude in Chrome) (#45 (#40))
cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestClearContextStartsFreshProviderBoundary|TestClearContextWithoutHistoryChangesNothing|TestClearContextRefusesRunningTurnAndQueuedWork|TestClearContextStartFailureRestoresSource|TestClearContextSucceedsWhenBoundaryRowFails|TestClearContextBoundsMessageEditing|TestClearContextWakesHibernatedSession|TestClearContextThenEditKeepsTheBranchOwnerCurrent|TestBranchOwnerStaysCurrentAcrossTwoEdits)$'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestClearConversationRouteReportsTheNewBranch|TestClearConversationRouteRefusesARunningTurn|TestClearConversationRouteMapsSharedChatErrors|TestClearConversationRouteIsNotImplementedWithoutTheCapability|TestClearConversationRouteReportsTheMemoStep)$'
cd backend && go test ./internal/service/ladochrome/ -count=1
npm --prefix frontend test -- src/renderer/components/chat/browserMention.test.ts src/renderer/components/chat/chatCommands.test.ts
# 34. 오케스트레이터 보조 정의 (#54 (#51))
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestBuildSystemPrompt_ProjectMemoSectionOnlyForOrchestrator|TestOrchestratorSystemPromptMatchesTheGolden|TestWorkspaceOrchestratorPromptMatchesTheGolden)$'
cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestOrchestratorSectionInstructsWorkersThroughLadoRelay|TestOrchestratorRelayExampleSurvivesTheShell|TestOrchestratorSectionReleasesAccountLimitsThroughTheCLI)$'
# 35. 프로젝트 메모 (#55 (#50))
cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestClearContextSavesOrchestratorMemoBeforeClearing|TestClearContextMemoRequestIncludesCurrentMemoAndShrinksOnce|TestClearContextClearsWhenMemoStepFails|TestClearContextHoldsMessagesUntilTheNewBranch|TestClearContextTwiceKeepsTheControllerOwnerCurrent|TestClearContextFailedCloseReleasesTheMemoHold|TestClearContextHoldsSteerOrSendUntilTheNewBranch|TestClearContextLeavesWorkerReportsForTheFirstTurnAfter|TestClearContextOnWorkerSkipsTheMemo|TestClearContextOnEmptyOrchestratorSkipsTheMemo|TestClearContextRefusesBusyOrchestratorWithoutMemoTurn|TestClearContextFailedStartReturnsHeldMessagesToTheSource|TestProjectMemoInjection)$'
cd backend && go test ./internal/projectmemo/ -count=1 -run '^(TestSaveGetRoundTrip|TestSaveRejectsTooLongAndInvalid|TestInvalidProjectIDRejected|TestHistoryKeepsTenAndPrunes|TestBaseRevisionConflict|TestRedactsKnownSecrets|TestStale|TestFilePermissions|TestConcurrentSavesSerialise|TestClockStepBackKeepsOrder|TestClearOutcomeHelpers)$'
cd backend && go test ./internal/httpd/ -count=1 -run '^(TestProjectMemoRoutesSaveReadAndRestore|TestProjectMemoRoutesRejectBadWrites|TestProjectMemoReportsAStaleMemo|TestProjectMemoRoutesAreNotImplementedWithoutAService|TestClearRouteOutlivesTheOrdinaryRequestTimeout)$'
npm --prefix frontend test -- src/renderer/components/settings/ProjectMemoSection.test.tsx
# 36. /clear 재시작 (#68 (#46))
cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestFreshIfMissingRestartAnswersOnClearedBranch)$'
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestResumeClearedBranchStartsFreshWhenProviderNeverPersisted|TestResumeClearedBranchWithWorkKeepsRequiringHistory|TestResumeClearedBranchRootSwapMovesReservedAgentSessionID|TestResumeClearedBranchThenActivateKeepsOwnerInStep)$'
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestReplaceUnpersistedChatProviderMovesUntouchedClearedBranch|TestReplaceUnpersistedChatProviderRefusesTouchedClearedBranch|TestReplaceUnpersistedChatProviderRefusesClearedBranchOfAnotherOwner|TestReplaceUnpersistedChatProviderClearedBranchRootAgentSessionID|TestBranchOwnerMatchesActivatedChatBranchAfterBranchActivation)$'
# 37. 채팅 승인·질문 대기 blocked (#74 (#39))
cd backend && go test ./internal/lifecycle/ -count=1 -run '^(TestToolPrecedence_ChatEventsReleaseBlocked|TestToolPrecedence_ChatEventsBlockedSurvivesToolTraffic|TestToolPrecedence_ChatEventsInputRequestBlocks)$'
cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestResolvingOneOfMultipleApprovalsKeepsBlocked|TestProviderResolutionKeepsBlockedUntilFinalApproval|TestInputRequestReportsBlockedUntilResolved|TestAccountReauthReportsWaitingInput)$'
npm --prefix frontend test -- src/renderer/components/chat/ChatWorkspace.test.tsx src/renderer/hooks/useConversation.test.tsx
# 38. relay(오케스트레이터→워커 전달) (#58 (#49))
cd backend && go test ./internal/service/ladorelay/ -count=1
cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestRelayWithDisplayNameStoresTheLabelWithoutASenderSession|TestRelayFromASessionIgnoresTheDisplayName|TestRelayWithoutDisplayNameKeepsTheAutomationLabel)$'
cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoRelaySendsTheRequestAsTheSession|TestLadoRelayReadsTheInstructionFromStdin|TestLadoRelayReadsTheEvidenceAndTheInstructionFromFiles|TestLadoRelayShowsTheCandidatesOfARefusal|TestLadoRelayPassesARefusalOn|TestLadoRelayUsageErrors)$'
npm --prefix frontend test -- src/renderer/components/lado/LadoTaskRelays.test.tsx
# 39. 응답 언어 (#118 (#116))
cd backend && go test ./internal/service/ladolanguage/ -count=1 -run '^(TestResponseLanguageResolvesTheFiles|TestResponseLanguageWithoutStateDir|TestResponseLanguageReadsEveryCall|TestResponseLanguageLogsBrokenFilesAtDebug)$'
cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestStandingGivesEverySessionTheResponseLanguage|TestStandingLeavesTheResponseLanguageOut|TestStandingFollowsAChangedResponseLanguage|TestResponseLanguageSectionText|TestOrchestratorSectionRelaysNoticesInTheResponseLanguage)$'
cd backend && go test ./internal/service/ladonotify/ -count=1 -run '^(TestNoticesFollowTheResponseLanguage|TestNoticeLanguageIsReadWhenTheNoticeIsMade|TestNoticesWithoutALanguageStayKorean)$'
cd backend && go test ./internal/daemon/ -count=1 -run '^(TestLadoSetupWiringAddsTheResponseLanguage|TestLadoResponseLanguageWithoutRunFile|TestLadoReviewerSectionKeepsTheLanguage)$'
npm --prefix frontend test -- src/renderer/components/lado/LadoResponseLanguageRow.test.tsx
# 40. 채팅 보관 기간 (#112 (#110))
cd backend && go test ./internal/service/ladoretention/ -count=1
cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestLadoRetentionKeepsWhatAChatShows|TestLadoRetentionThenLiveReconnect|TestLadoRetentionThenColdReconnect|TestLadoRetentionLetsAChatWrite)$'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestSnapshotReportsPrunedActivityText)$'
npm --prefix frontend test -- src/renderer/components/chat/ChatWorkspaceClearFold.test.tsx
# 41. 긴 대화 재연결 (#111 (#109))
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestConversationTurnQueriesAreAllClassified|TestConversationTurnQueryPlans|TestConversationTurnQueryPlansNeedTheIndexes|TestLoadConversationSnapshotOfLongBranchedConversation)$'
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestStartupReconnectRetriesAfterTimeout|TestStartupReconnectGivesUpAfterThreeRetries|TestStartupReconnectOnlyRetriesUncertainChatFailures|TestStartupReconnectLeavesChangedSessionsAlone|TestStartupReconnectRereadsSessionHibernatedBehindTheGate|TestStartupReconnectSkipsOwnedSessions|TestStartupReconnectDropsExecutionsLadoStopped|TestStartupReconnectTreatsReadErrorsAsFailedAttempts|TestStartupReconnectHeldInputDoesNotBlockOtherSessions|TestStartupReconnectRunsOneSessionAtATime|TestStartupReconnectStopsWithTheDaemon|TestStartupReconnectWaitsForInterfaceTransition)$'
cd backend && go test ./internal/service/session/ -count=1 -run '^(TestStatusReadinessDetailIsPublishedOnlyWithItsSnapshot)$'
npm --prefix frontend test -- src/renderer/hooks/useConversationConnecting.test.tsx
# 43. 답글 재주입 거르기 (#67 (#48))
cd backend && go test ./internal/lifecycle/ -count=1 -run '^(TestReviewReplyFilter_WorkerReplyNotInjected|TestReviewReplyFilter_NewRunCommentInSameThreadInjected|TestReviewReplyFilter_OtherAccountsAndBotsInjected|TestReviewReplyFilter_NoRunsInjectsEverything|TestReviewReplyFilter_EmptyReviewIDInjected|TestReviewReplyFilter_AuthorNormalized|TestReviewReplyFilter_ClaimedPROriginalAuthorInjected|TestReviewReplyFilter_RunListErrorSkipsReviewCommentsOnly|TestReviewReplyFilter_StoreWithoutListerInjectsEverything|TestReviewReplyFilter_FinishedRunWithoutIDOnThisPRDisablesFilter|TestReviewReplyFilter_RunningRunCommentInjectedOnceIDRecorded|TestReviewReplyFilter_RunsReadOnlyWhenCommentsWouldBeInjected)$'
# 44. 리뷰 코멘트 묶음 (#90 (#89))
cd backend && go test ./internal/lifecycle/ -count=1 -run '^(TestReviewCommentBatch_OneMessageThenOnlyNewComments|TestReviewCommentBatch_SpentBudgetCommentLeftOut|TestReviewCommentBatch_PayloadFromBeforeBatchingStillDedups|TestReviewCommentBatch_CountLimitNamesTheRestAndSendsThemLater|TestReviewCommentBatch_ByteLimit|TestReviewCommentBatch_OmittedListCapped|TestReviewCommentBatch_NoOmittedKeepsMessage|TestReviewCommentBatch_SharedEmptyKeyOnce|TestReviewCommentBatch_SuppressedRecordsNothing|TestReviewCommentBatch_AlongsideCIAndChangesRequested)$'
# 45. 스레드 닫기 안내 (#86 (#85))
cd backend && go test ./internal/lifecycle/ -count=1 -run '^(TestReviewCommentsMessage_NamesResolveCommandWithPRNumber|TestReviewCommentsMessage_PlaceholderWithoutPRNumber|TestReviewCommentsMessage_NoCommentsBranchNamesResolveCommand|TestReviewCommentsSignature_IgnoresMessageWording)$'
cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestUnresolvedReviewThreadsCountsThreadsThatBlockMerging|TestTickAsksARestingWorkerToResolveReviewThreads|TestTickTellsAWorkerThatReportedDone|TestResolveMessageWithoutANumber|TestTickDoesNotAskToResolve|TestResolveWaitStartsOverWhenTheWorkerWorks|TestResolveMessageRetriesAndASettledPRForgets|TestPruneReviewSeenForgetsExecutionsNotListed|TestHeadCountsUnresolvedReviewThreads|TestHeadWithoutACommentListerCountsNone)$'
cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestOwnerPromptsTellHowToResolveReviewThreads|TestResolvePromptLeavesReviewThreadsAlone)$'
# 46. 보고된 PR 연결 (#77 (#71))
cd backend && go test ./internal/daemon/ -count=1 -run '^(TestLadoReportedPRClaimerClaimsWithoutTakeoverAndSortsErrors)$'
cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestReportedPRIsClaimedAndAudited|TestReportedPRClaimsAreCappedPerPass|TestReportedPRsWithoutClaimsAreLeftAlone|TestReportedPRRefusedOrOfAnEndedSessionIsNotClaimed|TestReportedPRRefusalIsStored|TestReportedPRFailingForNowIsRetriedThenUnreachable|TestReportedPRFailuresResetOnSuccess)$'
# 48. SSH 포트 MR 추적·기준 브랜치 push 차단·AO 리뷰 게시 (#52 (#44))
cd backend && go test ./internal/adapters/scm/gitlab/ -count=1 -run '^(TestParseRepositorySSHPortMapsToAllowlistedHost)$'
cd backend && go test ./internal/observe/scm/ -count=1 -run '^(TestPoll_GitLabSSHPortOriginRecordsSessionMR)$'
cd backend && go test ./internal/service/session/ -count=1 -run '^(TestClaimPRGitLabSSHPortOrigin|TestClaimPRGitLabSSHPortWorkspaceChild)$'
cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoPushGuardDecidesCommands|TestLadoPushGuardReasonNamesTheWorkBranch|TestLadoBaseBranchesEnvRoundTrip|TestHooksRefuseALadoWorkersBasePush|TestHooksDenyALadoWorkersBasePushPrompt|TestHooksReadTheRepositoryForABarePush|TestLadoPushGuardFollowsCdIntoAPathWithTilde)$'
cd backend && go test ./internal/service/review/ -count=1 -run '^(TestSubmitPostsGitLabReviewWithCommentsAndReviewedSHA|TestSubmitGitLabPostFailureStillCompletesRun|TestSubmitGitHubRunDoesNotCallPoster|TestSubmitGitLabWithoutPosterIsNotPosted|TestGitLabReviewRefFallsBackToMergeRequestURL)$'
# 49. push 옵션 MR (#73 (#20))
cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestSpawnConfigTellsAGitLabWorkerHowToOpenTheMergeRequest|TestChangeRequestParagraphFallsBackToTheTaskRepo|TestWorkerPromptOfAGitHubTaskHasNoMergeRequestOptions|TestWorkerPromptInSeveralGitLabReposLeavesTheMergeRequestTargetOut|TestIntegrationPromptTellsHowToOpenTheMergeRequest)$'
# 50. 통합 보호·상태 게시·파이프라인 없는 MR 병합 (#78 (#21))
cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestProtectionItem|TestProtectionCacheRefreshes|TestProtectionReadsABranchOnceAtATime|TestGitLabProtectionItem|TestProtectionReadCarriesTheLastPost|TestTickPostsTheWaitingStatusOfUnapprovedGitLabHeads|TestAFailedGitLabPostLeavesTheBranchUnprotected|TestTheWaitingStatusNeverBuriesAnApproval|TestRevokingALegacyGitLabApprovalPostsNothing|TestAGitLabStatusNeedsTheMergeRequest|TestTickBuildsARecordForAGitLabMergeRequest)$'
# 51. 토큰 핫리로드·데몬 다시 시작 (#80 (#19))
cd backend && go test ./internal/adapters/scm/gitlab/ -count=1 -run '^(TestSetHostsReplacesAllowlistAndTokens|TestSetHostsSSHPortRemote|TestSetHostsCredentialsAvailable|TestSetHostsRefetchesCachedIdentities|TestSetHostsConcurrentReaders|TestSetHostsDoesNotWaitForIdentityRequest)$'
cd backend && go test ./internal/adapters/tracker/gitlab/ -count=1 -run '^(TestNew_SkipTokenPreflight|TestSkipTokenPreflight_GitLabComFailsAtCallTime|TestSetHosts_AllowsThenRejectsHost|TestSetHosts_TokenRules|TestSetHosts_DoesNotReadTokens|TestSetHosts_Concurrent)$'
cd backend && go test ./internal/daemon/ -count=1 -run '^(TestLadoConnectionReachesAOGitLabAdaptersWithoutRestart|TestLadoGitLabHubNeverGivesAStoredHostTheDefaultToken|TestLadoGitLabHubKeepsHostsWhenTheStoreCannotBeRead|TestLadoRepoClientsUseAReplacedStoredToken|TestNewMultiTrackerWithOnlyHostTokensDoesNotWarn)$'
npm --prefix frontend test -- src/renderer/components/settings/DaemonRestartRow.test.tsx
# 52. 실행 중 파이프라인 pending 교착 (#84 (#83))
cd backend && go test ./internal/adapters/scm/gitlab/ -count=1 -run '^(TestFetchCI_NoPipeline|TestFetchCI_SkippedPipelineIsAPipeline|TestFetchCI_NoPipelineVersionCachedPerHead|TestFetchCI_HeadMismatchIsNotCached|TestFetchCI_ExternalPipelineDoesNotHideRealCI|TestFetchCI_ExternalPipelineRollsUpToWorse|TestFetchCI_OnlyExternalPipeline|TestFetchCI_NonExternalLatestSkipsLookback|TestCommitChecksGuard_ExternalLatestWatchesRealCI|TestCommitChecksGuard_NonExternalSingleRead|TestCommitChecksGuard_RunningPipelineJobsFinish|TestCommitChecksGuard_JobDurationDoesNotFlap|TestCommitChecksGuard_ExternalLatestWatchesRealCIJobs|TestCommitChecksGuard_FinishedPipelineSkipsJobs|TestCommitChecksGuard_JobsReadFailure|TestMRVersionCacheBounded)$'
# 54. 다중 저장소 (#70 (#64))
cd backend && go test ./internal/domain/ -count=1 -run '^(TestParseLadoPlanReadsRepos|TestLadoPlanRepos|TestLadoPlanOutsideRepos|TestLadoMatchWorkspaceRepo|TestLadoExecutionStateWithSeveralPRs|TestLadoExecutionStateWithOnePRIsUnchanged|TestLadoExecutionTrackedPRs|TestLadoMergeBlockers|TestLadoIntegrationApprovalRenewable|TestLadoPartRunRepoHelpers)$'
cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestMultiRepoPartsRunMergesEachRepository|TestMultiRepoConflictInOneRepositoryIsResolvedThere|TestMultiRepoEachConflictingRepositoryGetsItsOwnMergeAttempts|TestMultiRepoUnchangedRepositoryGetsNoPR|TestMultiRepoPlanOutsideItsReposFails|TestASingleWorkerKeepsThePlansRepos|TestMultiRepoMergeLeftUnrecordedIsRecoveredInItsRepository|TestAResolveWorkerWorksInThePRsRepository|TestAResolveMovesOnToTheNextConflictingPR)$'
cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestTrackPinsOnePRPerRepository|TestTrackLeavesASecondOpenPRUntracked|TestTrackFollowUpPRAfterAMerge|TestBackMergedFirstFrontStillVerifiedAndSettled|TestGitLabRelativeRootMRIsVerifiedInItsChildRepository|TestApproveTaskApprovesEveryPRWithOneProof|TestApproveTaskRefusesWhileAPRIsNotReady|TestApproveTaskWithARepositoryWithoutAPR|TestMergeGateKeepsThePlansOrder|TestSiblingRevokedAndApprovedAgain|TestCrossRepoVerifiesInThePRRepository|TestCrossRepoPRNotInWorkspaceFails|TestSameRepoKeepsTheIssueRepository|TestCrossRepoBaseNotDefaultNeedsConfirming|TestCrossRepoResolvesTheDefaultBranchOncePerInterval|TestUnreadablePRURLWarnsOnce|TestTargetKeyNamesThePRRepository)$'
# 55. 자산·git-lfs·worktree_dirty (#81 (#22))
cd backend && go test ./internal/adapters/workspace/gitworktree/ -count=1 -run '^(TestLadoWorkspaceAssetsDefaultExcludesSkipVenvAndNestedNodeModules|TestLadoWorkspaceAssetsEmptyExcludeCopiesEverything|TestLadoWorkspaceAssetsSlashPatternMatchesFromRoot|TestLadoWorkspaceAssetsSkipsOutsideLinksByDefault|TestLadoWorkspaceAssetsKeepPointsWhereTheSourcePoints|TestLadoWorkspaceAssetsKeepNeverLinksManagedDataOrGit|TestLadoWorkspaceAssetsSkippedListIsCapped|TestLadoWorkspaceAssetsCopyFailureHasSummary|TestLadoGitLFSMissingFailsBeforeWorktreeAdd|TestLadoGitLFSNotUsedCreatesWithoutGitLFS|TestLadoGitLFSMissingInWorkspaceChildRollsBack|TestLadoWrapWorktreeAddErrorKeepsTextAndSentinels|TestLadoHooksDirGuardSingleRepo|TestLadoHooksDirGuardWorkspaceProject|TestLadoHooksDirGuardLeavesTrackedHooksAlone|TestLadoHooksDirGuardIgnoresPathsOutsideTheWorktree)$'
cd backend && go test ./internal/service/importer/ -count=1 -run '^(TestLadoValidateWorkspaceImportFlagsMissingGitLFS|TestLadoValidateProjectImportFlagsMissingGitLFS|TestLadoValidateImportWithoutCommitSkipsGitLFSCheck)$'
cd backend && go test ./internal/gitlfs/ -count=1 -run '^(TestUsesLFS|TestUsesLFSReadsTheGivenRef|TestUsesLFSUnknownRef|TestInstalled)$'
cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestWorktreeCheckListsTheDirtyPaths|TestCommandsItemCarriesTheDirtyPaths|TestTickAsksTheWorkerToCleanADirtyWorktree|TestTickDoesNotTellAnEndedWorkerToClean|TestTickRetriesTheCleanMessageAndForgetsASettledPR|TestPruneDirtyForgetsExecutionsNotListed)$'
npm --prefix frontend test -- src/renderer/components/WorkspaceAssetsSettings.test.tsx
# 56. 파트 브랜치 재사용·빈 병합 차단 (#66 (#60))
cd backend && go test ./internal/adapters/workspace/gitworktree/ -count=1 -run '^(TestWorkspaceReuseExistingBranchKeepsLadoBranchAndMergesBack|TestWorkspaceReuseExistingBranchOffKeepsSuffixedBranch|TestWorkspaceReuseExistingBranchRejectsUnsafeRequests|TestWorkspaceReuseExistingBranchFailureRemovesWorktreesAndKeepsBranch)$'
cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestAPartDoneWithoutACommitFailsTheRun|TestRunWorkersAskToReuseExistingBranch|TestAWorkspacePartsRunMergesInTheIssuesRepository|TestAWorkspacePartsPlanOutsideTheRepositoryFails)$'
# 57. PR 저장소 기준 검증 (#63 (#59))
cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoPRRepo)$'
cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestCrossRepoVerifiesInThePRRepository|TestCrossRepoPRNotInWorkspaceFails|TestSameRepoKeepsTheIssueRepository|TestCrossRepoBaseNotDefaultNeedsConfirming|TestCrossRepoResolvesTheDefaultBranchOncePerInterval|TestUnreadablePRURLWarnsOnce|TestTargetKeyNamesThePRRepository|TestCrossRepoApprovalWithRealGit)$'
# 58. 지식 저장소 (#56 (#24))
cd backend && go test ./internal/service/ladoknowledge/ -count=1 -run '^(TestWriteNewNoteAndUpdate|TestWritePermissions|TestConcurrentWritesWithSameBase|TestExternalEditIsAdopted|TestWriteRefusals|TestWriteNoteCap|TestForeignAndClaim|TestForeignByPathWithoutRootCommit|TestUnreadableNoteIsNotWrittenOver|TestFreshness|TestFreshnessWithoutSourcesCallsNoGit|TestFreshnessBaseRef|TestIndexOfMissingFolderAndUnknownProject|TestClaudeProjectDirName|TestSlugify|TestImportClaudeMemory|TestImportClaudeMemoryPaths|TestImportFromArchivedProject|TestImportMakesOwner)$'
cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoPlanWorkerAllowsAKnowledgeNoteInLadosForm|TestLadoPlanWorkerDenyMessageNamesTheKnowledgeForm|TestLadoKnowledgeWriteSendsTheNoteAsTheSession|TestLadoKnowledgeWriteShowsAChangedNote|TestLadoKnowledgeWriteUsageErrors)$'
npm --prefix frontend test -- src/renderer/components/lado/LadoProjectKnowledgeCard.test.tsx
# 59. 지식 정원사(보관·합치기) (#117 (#113))
cd backend && go test ./internal/service/ladoknowledge/ -count=1 -run '^(TestGardenSettings|TestGardenDueStaleCount|TestGardenDueNoteCount|TestGardenIndexOverflowWithNothingToDo|TestGardenRunLifecycle|TestGardenerWriteIsFresh|TestGardenChangeLimit|TestGardenFailedRunKeepsChanges|TestGardenAttemptSessions|TestGardenWorklistGroups|TestGardenWorkspaceProject|TestCutWorklist|TestGardenLargestReports|TestGardenDamagedState|TestGardenRunNeedsLadoMode|TestArchiveAndRestore|TestArchivedRevisionsDoNotCollide|TestWriteSessionsOnlyRefusals|TestNoteCapAfterArchive|TestOwnerRestore|TestArchiveRetention|TestLargestArchiveLog|TestUnreadableArchiveLog|TestArchivePermissions|TestMerge|TestMergeUndoesOnFailure|TestNotesCreatedByRun)$'
cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestDueKnowledgeStartsAGardenerWithThePlanStage|TestGardenAsksEachProjectEveryHalfHour|TestOneGardenerRunsAtATime|TestAGardenerWaitsWithoutAnAlert|TestGardenerSpawnFailures|TestAGardenerStopsOnceItsRunIsDone|TestGardenerFailures|TestGardenerGoesOnAfterARestart|TestGardenerMessagesShowTheDomainReportCommand)$'
cd backend && go test ./internal/daemon/ -count=1 -run '^(TestWireLadoGatesKnowledgeGardenersOnTheirRun)$'
# 60. 로그 감시·대상별 이슈 저장소 (#88 (#87), #93 (#91))
cd backend && go test ./internal/service/ladologwatch/ -count=1
cd backend && go test ./internal/daemon/ -count=1 -run '^(TestWireLadoLogWatchFollowsOnlyWhatIsTurnedOnAndClosesOnShutdown|TestWireLadoLogWatchChecksTargetRepositoriesAgainstTheWorkspace)$'
npm --prefix frontend test -- src/renderer/components/lado/LadoLogWatchCard.test.tsx src/renderer/components/lado/LadoCardWatch.test.tsx
# 61. 운영 DB SQL 통합 승인 (#98 (#97))
cd backend && go test ./internal/service/ladodbchange/ -count=1
cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestDBChangesItemOnlyWhenTheSettingsAreOn|TestDBChangesHoldTheIntegrationStatus|TestMergeGateRefusesPendingDBChanges|TestSettleTellsTheDBChangesFirst|TestDBChangeSecretNamesExcludeTheRunnersVariables)$'
npm --prefix frontend test -- src/renderer/components/lado/LadoDBChangeSettingsCard.test.tsx
# 62. 계정 한도 해제·0019 이동 (#94 (#92), #96 (#95))
cd backend && go test ./internal/service/ladowatch/ -count=1 -run '^(TestLimitRecordsTheLoginAndLiftsWhenItChanges|TestLaunchAccountLimitLiftsWhenTheLoginChanged|TestLimitHoldsWhenTheLoginIsTheSameOrUnknown|TestLoginIsCheckedOnceAMinuteAKey|TestLaunchDoesNotWaitForARunningCheck|TestLiveLimitKeepsItsFirstLoginOverALaterRecord|TestEarlyReleaseResumesLimitedWorkersOfEveryProject|TestEarlyReleaseKeepsTheResumeCap|TestReleaseAtTheResetWaitsForTheResumeDelay|TestOlderSessionDoesNotHoldAnEarlyReleasedAccountAgain|TestLimitAndReleaseTellEveryLadoProject|TestReleaseAccountLimitByHand|TestReleaseRecordsNoEmail|TestParseLimitReadsTheRealMessages|TestParseLimitTakesAResetJustPassedAsThisMinute)$'
cd backend && go test ./internal/service/agentaccounts/ -count=1 -run '^(TestAccountFingerprint)$'
cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^(TestLadoMigrate0019AddsAccountLimitReleaseColumns|TestLadoMigrate0019ReleaseChecks|TestLadoMigrate0019ReleasePublishesNothing|TestLadoMigrate0019StepsKeep0018)$'
cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoLimitsTable|TestLadoLimitsEmptyAndNoHint|TestLadoLimitsJSON|TestLadoLimitsRelease|TestLadoLimitsUsageErrors|TestLadoLimitsReleaseSurfacesDaemonErrors)$'
npm --prefix frontend test -- src/renderer/components/lado/LadoAccountLimitRelease.test.tsx
# 63. 자기 squash 병합 겹침 (#79 (#75))
cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestTickKeepsTheApprovalOfAPRTheHostMerged|TestTickRevokesWhenTheHostCannotBeRead|TestTickKeepsTheApprovalOfASiblingTheHostMerged|TestMergeGateDoesNotAskTheHostWhetherThePRMerged)$'
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoApprovalRevokedAfterTheMergeCountsForTheMergedHead)$'
```

</details>

## 격리 절차 기록 (병합 전, origin/main 빌드)

실제 데몬(포트 3001)·실제 앱·실제 `~/.ao` 는 건드리지 않았다. 아래는 통합(20·21단계)이 병합 빌드로 그대로 되풀이할 절차와 병합 전 값이다.

### 스냅숏 (한 번만)

- 폴더: `mkdir -m 700 /var/tmp/ao-sync-lab`, 파일은 `umask 077` 로 만든다.
- DB: 실제 데이터 폴더(`running.json` 이 가리키는 데몬의 `~/.ao/data`)의 `ao.db` 를 `VACUUM INTO` 로 일관되게 복사했다(sqlite3 CLI 가 없어 "도구"의 임시 Go 도구 `dbt snap`). 2026-12-08 16:23 KST.
  - `/var/tmp/ao-sync-lab/snapshot/ao.db` — 14,250,680,320 바이트, sha256 `7e38f2db1fe552c2df5a6652067830b18b0fff9a92856633d988531f3f0e82b0`
  - `/var/tmp/ao-sync-lab/snapshot/lado/` — `~/.ao/data/lado` 복사(288 MB). 파일 목록 sha256(`find lado -type f -print0 | sort -z | xargs -0 sha256sum | sha256sum`) `d87090939ab88c75a09ce16f06eaeac6d9a08eef38b15dfe5c1efc0baaead5ef`
- 스냅숏 상태: `goose_db_version` 188행, 마지막 210·211·212·**216**(is_applied=1). `lado_goose_db_version` 23행, 최대 22. `lado_audit_events` 10,822행. lado_ 표 58개.
- 실행마다 스냅숏을 `/var/tmp/ao-sync-lab/run-<before|after>/data/` 로 복사해 쓴다. 스냅숏은 고치지 않는다.

### 덤프

- `dbt dump <db> <파일>`: `lado_` 로 시작하는 표마다 `SELECT * FROM <표> ORDER BY rowid` 를 `표<TAB>열=값…` 줄로, `sqlite_master` 의 lado 객체 정의도 함께 쓰고 정렬한다.
- 시작 전 `run-before/before.sql`(63,031줄), `goose-before.txt`, `lado-goose-before.txt` 를 만들었다.
- 비교는 `comm -3 before.sql after.sql`.

### 격리 데몬

```bash
R=/var/tmp/ao-sync-lab/run-before            # 병합 뒤는 run-after
unshare -rmnp --fork --mount-proc /var/tmp/ao-sync-lab/tools/lab-inner.sh $R daemon   # 앱은 마지막 인자 app
```

`lab-inner.sh`(아래 "도구")가 이름공간 안에서 하는 일:

1. 루프백만 켠다(`ip link set lo up`). 네트워크가 없어 GitHub·GitLab 호출은 모두 실패한다.
2. `~/.ao` 와 `~/project`(사본의 projects 표에 적힌 저장소가 모두 그 아래)를 읽기 전용 bind mount 로 다시 올린다. 이 워크트리만 다시 쓰기 가능하게 올린다(Vite 빌드 출력 때문).
3. `/tmp/tmux-1000` 위에 tmpfs 를 올린다. 실제 tmux 서버 소켓에 닿지 않게 한다.
4. `env -i` 로 HOME·AO_DATA_DIR·AO_RUN_FILE·TMUX_TMPDIR·AO_DEV_ELECTRON_DIR·TMPDIR 를 `$R` 아래로, `AO_PORT=3312` 로 두고 `frontend/daemon/ao daemon`(또는 `npx electron-forge start -- --no-sandbox --remote-debugging-port=9333`)을 띄운다.

계획 본문의 `unshare -rmn` 에 **`-p --fork --mount-proc`(PID 이름공간)를 더했다.** 같은 uid 라 사용자 이름공간만으로는 격리 데몬이 실제 프로세스에 신호를 보낼 수 있기 때문이다.

이름공간 안의 포트에는 바깥에서 닿지 않는다. `nsenter -t <이름공간 안 프로세스의 호스트 PID> -U -n --preserve-credentials curl …` 로 부른다. 멈출 때는 데몬에 SIGTERM(정상 종료 로그 `daemon stopped cleanly`) 뒤, 앱이면 이름공간의 PID 1(forge)에 SIGTERM 을 보낸다.

**병합 전 결과(데몬 단독, origin/main 빌드 `frontend/daemon/ao`)**

- 기동 16:28:22.08 → `daemon listening 127.0.0.1:3312` 16:28:24.37(2.3초), `/readyz` status=ready.
- 기동 로그의 ERROR 17줄은 모두 격리 탓이다: scm observer 의 GitHub 인증·GitLab 연결 실패, 자동화의 "LADO mode" 거절. 마이그레이션·타임스탬프 오류는 없다.
- 채팅 세션 재연결은 모두 `ACP start stage … process_open outcome=error`(격리 탓: 데몬 단독 실행에는 `AO_ACP_RUNTIME_DIR` 가 없다).
- 멈춘 뒤 `goose_db_version`·`lado_goose_db_version` 은 시작 전과 같다. 감사 체인은 `VerifyLadoAuditChain`=0 이다.
- **lado_ 덤프 차이 22줄 — 모두 (가) 격리 탓.** origin/main 빌드도 격리 기동만으로 이만큼 바뀐다. 병합 뒤 비교에서 같은 유형은 (가)로 분류한다.
  - `lado_audit_events` 2행 추가: `knowledge.garden_requested` → `knowledge.garden_failed`(spawn_failed). 지식 정원사가 워커를 띄우지 못함.
  - `lado_orchestrator_notices` 6행 갱신: `account_released:*`. HOME 이 바뀌어 Claude 로그인 지문이 달라졌다고 보고 계정 한도를 해제.
  - `lado_verifications` 4행 재계산: 네트워크 없이 다시 계산(`wait`/`review_pending`).
- 앱 기동(같은 스냅숏을 다시 복사)에서는 26줄이 달랐다. 위 세 유형에 `lado_session_watch` 2행 갱신이 더해졌다. 감사 체인은 그대로 0 이다.

### 격리 앱

- 준비(이름공간 밖에서, 네트워크가 필요한 것만):
  - `cd frontend && node node_modules/electron/install.js`(캐시된 Electron 44.7.0).
  - `npm run build:daemon -- --dev && node ./scripts/build-wake-helper.mjs --if-supported && node ./scripts/ensure-browser-runtime.mjs && npm run build:acp-runtime`(= predev).
  - `node_modules/.bin/electron-rebuild -v 44.7.0 -f`. 이름공간 안에서는 forge 가 better-sqlite3 를 다시 빌드하려다 Electron 헤더를 못 받아 멈춘다.
- 실행: `unshare -rmnp --fork --mount-proc lab-inner.sh $R app`. 이름공간 안 사용자가 root 라 `--no-sandbox` 를 준다. X 는 실제 화면 `:0` 이다(Xvfb 없음).
- 조작·캡처: `/var/tmp/ao-sync-lab/tools/lab`(= `nsenter … node cdp.mjs`)가 Playwright `connectOverCDP('http://127.0.0.1:9333')` 로 렌더러를 다룬다. `lab shot <png>`, `lab goto '<hash>'`, `lab click '<글자>' [exact]`, `lab clickrole button '<이름>'`. 보드 카드는 `labn card.mjs '#<이슈>' <png>` 가 카드(`role=listitem`)의 제목 쪽을 누른다.
- 앱 기동: forge 시작 16:31:22.6 → 데몬 listening 16:31:29.1(6.5초).
- 주의할 점:
  - 카드의 `#N` 글자는 이슈 링크다. 누르면 바깥 브라우저를 연다.
  - 계획·통합 승인 확인 창은 Electron 네이티브 창이라 CDP 로 찍히지 않는다. `xwininfo -root -tree` 로 개발 창 위치를 찾아 `ffmpeg -f x11grab -video_size <크기> -i :0.0+<x>,<y> -frames:v 1` 로 찍었다. 이 방법은 화면 전체(다른 창)를 함께 찍을 수 있다. 개발 창 부분만 잘라 두고, 확인 창은 승인하지 않고 앱을 멈춰 닫는다.
  - 홈 화면의 "GitHub 연결" 카드가 격리 HOME 에서 `gh auth login` 터미널을 연다. 무해하다(네트워크 없음).
  - 데몬이 실제 `/tmp` 에 `ao-brd-<이름공간 PID>-*` 브라우저 런타임 링크를 만들 수 있다. 끝나면 확인한다.
- 화면 확인 순서(병합 뒤도 같은 순서·같은 행 번호): 4(첫 화면) → 28(보드 레인) → 13(대기열 작업 대화상자) → 16(실행 패널·검증) → 18(설정 일반·규칙·로컬 설정·실행) → 10(계획 보기, 마지막에 승인 확인 창).

### 정리 상태

- 남긴 것(700 폴더, 소유자 확인·24단계 정리 대상):
  - `/var/tmp/ao-sync-lab/snapshot/`(스냅숏).
  - `run-before/`(덤프·로그. 사본 DB 는 디스크를 아끼려고 측정 뒤 지웠다).
  - `captures/before/`, `tools/`(아래 도구, `results-before.json` 은 자동 테스트 137개의 종료 코드·시간).
- 병합 뒤 측정은 `run-after/` 를 새로 만들어 스냅숏을 복사해 쓴다.

### 도구 (커밋하지 않는 임시 코드의 원문)

<details>
<summary><code>lab-inner.sh</code></summary>

```bash
#!/bin/bash
# Isolated lab (#130 baseline): runs inside `unshare -rmnp --fork --mount-proc`.
set -e
R="$1"; MODE="$2"   # MODE: app | daemon
REALHOME=$HOME   # the real home: unshare keeps the caller environment
WT=$REALHOME/.ao/data/worktrees/agent-orchestrator-fork/agent-orchestrator-fork-335
ip link set lo up
mount --bind $REALHOME/.ao $REALHOME/.ao && mount -o remount,bind,ro $REALHOME/.ao
mount --bind $REALHOME/project $REALHOME/project && mount -o remount,bind,ro $REALHOME/project
mount --bind $WT $WT && mount -o remount,bind,rw $WT
mount -t tmpfs tmpfs /tmp/tmux-1000
echo $$ > $R/lab.pid
umask 077
exec env -i HOME=$R/home AO_DATA_DIR=$R/data AO_RUN_FILE=$R/running.json TMUX_TMPDIR=$R/tmux \
  AO_DEV_ELECTRON_DIR=$R/electron AO_PORT=3312 DISPLAY=:0 XAUTHORITY=/run/user/1000/gdm/Xauthority \
  PATH=$REALHOME/.nvm/versions/node/v24.21.0/bin:$REALHOME/.ao/desktop/toolchain/go/bin:$REALHOME/.local/bin:/usr/bin:/bin \
  TZ=Asia/Seoul LANG=ko_KR.UTF-8 TMPDIR=$R/tmp \
  bash -c '
    cd '"$WT"'/frontend
    if [ "'"$MODE"'" = daemon ]; then
      exec ./daemon/ao daemon > '"$R"'/logs/daemon.log 2>&1
    else
      exec npx electron-forge start -- --no-sandbox --remote-debugging-port=9333 > '"$R"'/logs/forge.log 2>&1
    fi'
```

</details>

<details>
<summary><code>dbt</code>(스냅숏·덤프 도구, 별도 모듈 <code>modernc.org/sqlite v1.51.0</code>)</summary>

```go
// Temporary tool for the #130 baseline (not committed): consistent DB copy and lado_ dumps.
package main

import (
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"sort"
	"strings"

	_ "modernc.org/sqlite"
)

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func open(p string, ro bool) *sql.DB {
	dsn := "file:" + p + "?_pragma=busy_timeout(60000)"
	if ro {
		dsn += "&mode=ro"
	}
	db, err := sql.Open("sqlite", dsn)
	must(err)
	db.SetMaxOpenConns(1)
	return db
}

func val(v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case []byte:
		return "x'" + hex.EncodeToString(x) + "'"
	default:
		return fmt.Sprintf("%q", fmt.Sprint(x))
	}
}

func dumpQuery(db *sql.DB, label, q string) []string {
	rows, err := db.Query(q)
	must(err)
	defer rows.Close()
	cols, _ := rows.Columns()
	var out []string
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		must(rows.Scan(ptrs...))
		parts := make([]string, len(cols))
		for i, c := range cols {
			parts[i] = c + "=" + val(vals[i])
		}
		out = append(out, label+"\t"+strings.Join(parts, "\t"))
	}
	must(rows.Err())
	return out
}

func main() {
	switch os.Args[1] {
	case "snap":
		db := open(os.Args[2], true)
		_, err := db.Exec("VACUUM INTO ?", os.Args[3])
		must(err)
	case "dump":
		db := open(os.Args[2], true)
		rows, err := db.Query("SELECT name FROM sqlite_master WHERE type='table' AND name LIKE 'lado\\_%' ESCAPE '\\' ORDER BY name")
		must(err)
		var tables []string
		for rows.Next() {
			var n string
			must(rows.Scan(&n))
			tables = append(tables, n)
		}
		rows.Close()
		var all []string
		for _, t := range tables {
			all = append(all, dumpQuery(db, t, "SELECT * FROM \""+t+"\" ORDER BY rowid")...)
		}
		all = append(all, dumpQuery(db, "sqlite_master(lado)", "SELECT type,name,tbl_name,sql FROM sqlite_master WHERE name LIKE 'lado%' OR tbl_name LIKE 'lado%' ORDER BY type,name")...)
		sort.Strings(all)
		f, err := os.Create(os.Args[3])
		must(err)
		for _, l := range all {
			fmt.Fprintln(f, l)
		}
		must(f.Close())
		fmt.Println(len(tables), "tables", len(all), "lines")
	case "q":
		db := open(os.Args[2], true)
		for _, l := range dumpQuery(db, "q", os.Args[3]) {
			fmt.Println(l)
		}
	}
}
```

</details>

<details>
<summary>감사 체인 임시 테스트(<code>backend/internal/storage/sqlite/zz_lab_auditchain_test.go</code>, 돌린 뒤 지운다)</summary>

```go
package sqlite

import (
	"context"
	"os"
	"testing"
)

func TestLabAuditChain(t *testing.T) {
	dir := os.Getenv("AO_LAB_DATA")
	if dir == "" {
		t.Skip("AO_LAB_DATA unset")
	}
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	bad, err := st.VerifyLadoAuditChain(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("first broken entry: %d (0 = intact)", bad)
	if bad != 0 {
		t.Fail()
	}
}
```

`env -i HOME=$HOME PATH=<go>:/usr/bin:/bin GOCACHE=… GOPATH=… GOTOOLCHAIN=local TZ=UTC AO_LAB_DATA=$R/data go test ./internal/storage/sqlite/ -run '^TestLabAuditChain$' -count=1 -v`. 병합 빌드에서는 `Open` 이 마이그레이션을 실제로 적용하므로 **사본에만** 돌린다.

</details>
