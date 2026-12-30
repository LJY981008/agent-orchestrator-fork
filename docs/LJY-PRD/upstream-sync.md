# upstream 동기화 — 공유 파일 목록과 기능 점검표

이 문서는 upstream(`OrchestratorInc/agent-orchestrator`)을 포크에 합치는 작업의 기록이자, 다음 동기화의 공유 파일 목록이다. 지금까지 세 번 합쳤다: #130(`117d16aa17`, PR #131), #214(`95c23fa329`, PR #226), #251(`ba67de7e3d`).

- **기준 커밋, 공유 파일 표, 점검표의 결과 열은 가장 최근 동기화(#251)의 값이다.** #251 의 결정과 겹침, 격리 기록은 "이번 동기화 기록 (#251)" 절에 있다. #214 의 기록은 "이번 동기화 기록 (#214)" 절에 남아 있다.
- 제목에 #130 이나 파트 이름이 있는 절은 첫 동기화의 기록이다. 그때의 점검표 결과는 git 이력(`c517a60b4a` 의 이 파일)에서 본다.
- 첫 동기화에서 "공유 파일 목록"과 "기능 점검표"의 병합 전 결과는 baseline 파트가 **병합 전에** origin/main 그대로인 워크트리에서 채웠다.
- 공유 파일 목록 표의 "처리" 열은 merge 파트(3단계)가 채웠고, `#214:` 뒤가 이번 동기화의 처리다. 첫 동기화에서 점검표의 "병합 뒤 결과" 열은 통합(22단계)이 채웠다. 파트를 서로 맞춰 본 결과는 "통합 검수" 절에 있다.
- 격리 데몬·앱 절차와 그 도구는 "격리 절차 기록" 절에 있다. 통합(20·21단계)이 같은 절차를 병합 빌드로 다시 돈다.

## 미리 가져온 upstream 커밋

다음 동기화 범위에 들어올 upstream 커밋 가운데, 포크가 먼저 필요해 일부를 미리 옮긴 것이다. 다음 동기화 때 그 커밋이 범위에 들어오면 upstream 쪽을 받고 포크 훅만 다시 넣는다.

지금 미리 가져온 커밋은 없다. #232(PR #233)가 미리 가져온 `5d9f2e5d09`(upstream PR 11883, `acp/client.go` 의 `mergePermissionToolCall` 과 그 호출)는 #251 의 범위에 들어왔다. #251 은 `acp/client.go`·`acp/permissions_test.go` 를 upstream 쪽으로 받고, 정책 뒤·사람 승인 앞의 #196 훅 블록(`hook != nil` 부터 `approvalToolDetailNoted` 까지)만 다시 넣었다. 훅은 병합된 `params.ToolCall` 을 본다(`acp/lado_permission_merge_test.go`, `claudeacp/lado_permission_wire_test.go`).

`claude-agent-acp` 0.118.0 은 AIR 클라이언트에게 `session/request_permission` 을 `toolCallId`·`title`·`rawInput` 만으로 보낸다. 병합이 빠지면 읽기 전용 리뷰어의 제출이 모두 거부되고 워커 자동 허용(#196)이 '요청한 도구를 알 수 없음' 으로 사람에게 묻는다.

## 다음 동기화 절차

- 절차 전체는 TDD §1.4(Upstream sync)를 따른다.
- #136 부터 LADO 가 동기화 PR 을 다룬다([adr/0018](adr/0018-upstream-sync.md)). 프로젝트의 LADO 페이지 'upstream 동기화' 카드에서 remote(`upstream`)·branch(`main`)를 저장한다(저장 때 원격 URL 이 고정되고, `origin` 과 같은 URL·워크스페이스 프로젝트는 거절된다).
- 설정이 있으면 commit_messages 가 고정한 upstream 커밋에서 닿는 커밋을 판정하지 않고, 포크 커밋과 upstream 병합 커밋의 제목만 본다. #130·#132 처럼 규칙을 끄지 않는다. 동기화 병합 커밋 제목과 포크 쪽 보정 커밋은 한국어로 쓴다. 검증 카드의 commit_messages 줄에 'upstream 커밋 N개 제외(<ref> @sha7)'가 보이는지 확인한다(원격 URL 이 바뀌었거나 ref 가 없으면 제외하지 않고 이유가 보인다).
- 앱의 병합(통합 동작·작업 대화상자·DB 변경 뒤 자동 병합)은 동기화 PR 을 기본으로 병합 커밋으로 병합한다. squash 를 고르면 경고가 뜨지만 막지는 않는다 — 동기화 PR 에서는 squash 를 고르지 않는다.
- 카드의 '정기 확인'을 켜면 주기(기본 7일)마다 upstream 새 커밋 수·겹치는 파일 수를 보고, 임계(기본 커밋 200, 겹침 0=안 봄) 이상이면서 열린 동기화 작업이 없을 때 동기화 이슈와 대기 작업을 하나 만든다. 그 밖에는 upstream 커밋마다 한 번 오케스트레이터에 알린다. 이슈 본문의 고정 sha 를 1단계의 기준으로 쓴다. '지금 확인'은 주기와 상관없이 바로 확인한다.
- 동기화 PR 은 GitHub 의 "Create a merge commit" 으로 병합한다. squash 로 들어갔으면 `git merge -s ours --no-ff <upstream sha>` 로 이력을 보정한다(#130 은 #131 squash 뒤 #132 로 보정).
- 점검표 68행(GitLab MR AO 리뷰 제출)과 병합 뒤 카나리 C5 를 반드시 돌린다(#142).
- 카나리 C1~C6 은 PR #226 본문의 병합 뒤 순서에 있다(처음 정한 것은 PR #131). C5(GitLab 프로젝트 하나에서 작업 돌리기)에는 'GitLab MR 의 AO 리뷰 제출 → 노트·디스커션 게시'를 포함한다(#142): 그 작업의 AO 리뷰가 Review failed 로 끝나지 않고, MR 에 리뷰 노트와 필수 변경 디스커션이 붙는지 본다.

## 기준 커밋

| 무엇 | 커밋 | 날짜 |
|---|---|---|
| 공통 조상 | `95c23fa3296544e961c7bd03559003511a139d41` | 2026-12-17 (#214 가 병합한 upstream) |
| 병합할 upstream(고정) | `ba67de7e3d04ecbc9b2e29d27072bee17c02f4d0` | 2026-12-28 upstream/main |
| 시작 때 origin/main(점검표 기준) | `83a3dfe59885cc98fd0fbb8a3e474febba83ebd9` | 2026-12-28 (#260) |

upstream 은 공통 조상 뒤 커밋 814개로 4,169개 파일을 바꿨다(`--no-renames` 기준: 추가 1,003, 삭제 269, 수정 2,897). 새 마이그레이션은 35개다. #214 때는 `117d16aa17` 뒤 커밋 391개, 파일 3,345개, 마이그레이션 25개였다. 병합 뒤 포크가 upstream 과 다르게 두는 파일은 아래 두 표에 있다.

#214 의 origin/main 은 `c517a60b4a595d2759f2a1dcd6465156aec5b7d7`(#223)이었다. 첫 동기화의 공통 조상은 `55b02b848dd3f05f4d010fc5d603d5e9e6217669`(2026-10-19), origin/main 은 `0d79ac53600b1c8384fae6255b425befec21084a`(#118)이었다.

## 이번 동기화 기록 (#251)

`95c23fa329..ba67de7e3d` 의 커밋 814개를 병합 커밋 `b78a18d2ef`(부모 `83a3dfe598`·`ba67de7e3d`) 하나로 합치고, 보정은 그 뒤 단계별 커밋으로 나눈다. 충돌은 #214 와 같은 규칙(R1~R7, TDD §1.4)으로 풀었다. 병합 전 기준선은 origin/main `83a3dfe598` 에서 쟀다. 운영 DB 의 봇 행(`bots`·`bot_repos`·`session_bot_repos`·`sessions.bot_id`·`sessions.bot_repo_id`)은 모두 0 이다(읽기 전용으로 셈).

### 진행

| 단계 | 커밋 | 한 일 |
|---|---|---|
| 1 기준선 | — | 병합 전 실패 목록(Go 8, 프런트 73, 디자인 lint 오류 56)과 포크 수정 파일 목록을 남겼다. 기준 커밋 표를 `ba67de7e3d` 로 바꿨다 |
| 2 병합 | `b78a18d2ef` | 충돌을 풀고 sqlc·API·tray 카탈로그를 다시 만들었다. i18n 10개 언어는 키별 3자 병합, `HomePage.tsx` 는 upstream 삭제를 따랐다(R3, 포크 변경은 저장소 링크 한 줄뿐이고 대체 홈에 그 자리가 없음) |
| 3 채팅 훅 가드 | `0a693102b9` | upstream #12045 가 채팅 세션에서 뺀 `PreToolUse`(매처 없음)·`PermissionRequest` 를 LADO 표식(`AO_LADO_PLAN_WORKER`·`AO_LADO_WORKER`·`AO_LADO_READONLY_AUTOMATION`·`AO_LADO_WORKER_AUTOMATION`·`AO_LADO_ORCHESTRATOR` 가 `1`)이 있는 세션에, `SessionStart` 를 재확인 파일(`domain.LadoRecheckPath`)이 있는 세션에 다시 단다(`claudecode/lado_chat_hooks.go`). 그 밖의 채팅 세션은 upstream 과 같다. 터미널 리뷰어와 폴더를 빌린 subagent 는 `ChatMode` 가 거짓이라 전체 훅을 받는다. upstream 이 지운 awake 재연결(#12153)은 대체 경로가 없다. 테스트: `TestChatLaunchInstallsLadoGuardHooksForEveryLadoSession`, `TestLadoGuardHooksSurviveChatStartsAndBorrowingSubagents` |
| 4 백엔드 훅 | `1246ff1645` | 앱 전체 기본 권한(#11698)과 Settings 의 저장된 모델·노력(#11664)은 LADO 가 만드는 세션(`lado:` client request id)에 넣지 않는다(`session_manager/lado_gate.go` `ladoMadeSpawn`). LADO 세션은 권한을 늘 명시하고, 단계 모델이 비면 에이전트 자체 기본값으로 시작한다. 읽기 전용 자동화(#135)와 LADO 오케스트레이터는 권한을 비워 시작하므로 앱 기본값을 받는다: 앞의 것은 훅과 acp 정책이 모드와 상관없이 읽기 전용으로 묶고, 뒤의 것은 upstream 과 같다. `LoadOrchestratorMode` 도 v1 이라 upstream 의 시작 뒤 V2 지시문 재시작(`RefreshOrchestratorPromptsAfterStart`)은 돌지 않는다. upstream 이 SCM 관찰자를 `ListLiveSessions` 로 바꿔 보관된 LADO 세션(#53)이 빠지던 것을 ID 로 따로 읽어 고쳤다(`observe/scm/observer.go` `loadRetainedSessions`). Codex 에 보내는 AO 글을 첨부로 돌리는 upstream #11808 에서 /clear 전 메모 요청은 원문으로 보낸다(`service/chat/clear_memo.go`). V2 워커의 resolve-comments 실패 보고는 `--blocked`(`ladoBlockedReportFlag`). upstream 이 더한 turn_id 쿼리 14개는 `store/conversation_query_plan_test.go` 의 `turnQueryPlans` 에 쓰는 색인대로 분류했다. 테스트: `TestLadoSpawnKeepsItsModeAndModelOverSettingsDefaults`, `TestOrchestratorModeIsV1WhateverIsSaved`, `TestPoll_RetainedTerminatedSessionKeepsOpenPRObserved`, `TestClearContext*`. upstream 시험 중 `TestNativeOriginsReadTheAgentsOwnConfiguration`(`CLAUDE_CONFIG_DIR`), `TestCommitSelectionReportsConflict`(한국어 locale), Codex 계정 시험(umask 0002)은 워커 환경 탓에 실패하고 깨끗한 환경에서는 통과한다 |
| 5 게이트 밖 경로 | `3e90a0bc40` | 새 시작·입력·병합 경로 13개를 #138 절에 적었다. 게이트를 건너뛰던 넷(턴 중 모델 바꾸고 이어 가기 #11994, Codex 목표 #11232, 미리 띄운 에이전트 #11816, 종료 뒤 재개 #10008)을 막았고, MCP HTTP(#12048)와 관리자 병합(#11950·#12441)은 거절 테스트만 더했다 |
| 6 DB | `9b472385be` | `lado_migrate_upstream_sync_test.go` 를 두 동기화 표(#214 전 `20261208081618535`·LADO 42, #251 전 `20261216135312664`·LADO 47)로 바꿨다. #251 행은 이번 upstream 마이그레이션 35개를 모두 적용하고, 알림 표 재작성 뒤 알림 6종이 남고, 새 표(`session_transfers`·`session_reads`·`orchestrator_follow_ups`·`session_artifact_versions`·`session_folders`)가 생기고, 봇 표(`bots`·`bot_repos`·`session_bot_repos`)와 `sessions.bot_id` 가 지워져도 LADO 트랙 버전·LADO 행·CDC 트리거·감사 체인이 그대로인지 본다. 기준선보다 번호가 낮은 `20261215114559574_session_reads`·`20261215125113438_session_reads_cdc` 도 적용된다. LADO 마이그레이션의 FK 는 LADO 표만 참조하므로 upstream 표 재작성이 LADO 행에 닿지 않는다. `shippedMigrations` 의 포크 추가분은 그대로다 |
| 7 백엔드 린트 | `d94dba972c` | upstream 이 켠 depguard 층 규칙·durationcheck 에 걸린 LADO 코드 7건을 예외 없이 고쳤다. `ladosetup` 은 어댑터의 훅 이벤트를 `Deps.AOHooks` 로 받고(daemon `ladoAOHooks`), `CurrentAOSystem` 은 서비스 메서드가 됐다. `ladotask` 는 tracker 의 "이슈 없음" 판정을 `Deps.IssueNotFound` 로 받는다(daemon `ladoIssueNotFound`). 채팅 승인 재생 표시(#105)의 context 는 store 에서 `ports.WithInteractionReplay`·`ports.MarkInteractionReplay` 로 옮겼다. `ladoretention` 의 `restFactor` 는 정수다. `.golangci.yml` 의 포크 차이는 `run.timeout` 10m 하나다 |
| 8 프런트 | `2b6749c086` | upstream 의 막는 디자인 lint(맨 `<button>`, `@/components/app-icons` 밖 아이콘, 모션 토큰, 반경)에 걸린 LADO 화면 50건을 고쳤다(Pressable·app-icons 아이콘 셋 추가). `design-lint-baseline.json` 728 → 720. `lint:types` 의 switch `default` 3건, `lint:hooks` 가 병합 커밋의 첫 부모와 비교해 새로 보는 upstream `react-hooks/exhaustive-deps` 13줄(프런트·모바일 11개 파일)에 이유를 단 억제 주석을 넣었다. upstream 인스펙터가 늘 modular 가 되어 LADO Ask 탭이 `+` launcher 로 갔고, 열린 질문이 있으면 `+` 에 점이 뜬다(`SessionInspector.tsx` launcher badge). `event-transport.ts` `hasGeneralPending` 에 LADO 대기 조건을 다시 넣었다. 승인 group 이름표(`id={questionId}`) 밖으로 #192 목적 줄을 뺐다(`ChatTimelineItems.tsx`). `ChatComposer` 의 클릭 제안(#40)이 upstream 의 낡은 선택 확인을 거치게 했다. 병합 뒤 깨진 LADO 시험 4개 파일을 새 구조에 맞췄다. 전체 vitest: 기준선 밖 실패 0(부하 때 흔들린 `SessionView.remote`·`ContextMeter` 는 따로 돌려 통과), EMFILE 2건은 기준선의 환경 오류 |
| 9 CI·저장소 정책 | `48aef920c7` | 워크플로는 upstream 것을 받았고 포크 차이(CI 표)가 모두 남았다. .github/dependabot.yml 을 지우고 `security-audit.yml` 은 받았으며 `ci-main-broken.yml`·`launch-benchmark.yml` 은 그대로 둔다. `ci-ok` 가 새로 기다리는 `hooks-lint`·`doc-links` 를 CI 표에 적었다. `doc-links` 를 통과시키려고 `scripts/check-doc-links.mjs` 의 `HISTORY` 에 포크 이력 폴더(`docs/work-history/`·`docs/LJY-PRD/adr/`)를 더하고, 현재 문서 43곳의 낡은 경로를 고쳤다(지워진 파일은 backtick 을 빼 기록으로 남김). `scripts/ci-lanes.test.mjs` 의 포크 시험과 required check 이름은 `CI / ci-ok` 가 그대로이고, `storage-race` 는 행렬이 되어 `CI / go / storage-race (<패키지>)` 로 바뀌었다(위 CI 표 머리말). `node --test scripts/*.test.mjs` 95 통과 |
| origin/main 병합 | `6784c9f774` | #266(#257 무거운 실행 차례)을 받았다. `daemon.go` 충돌은 `wireLadoHeavy(cfg, wiredSessMgr, store, log)` 를 `NoteInterruptedWork` 바로 뒤에 두어 풀었다. `cli/hooks.go`·`session_manager/manager.go`·`lado_setup_home.go` 의 #257 훅은 충돌 없이 들어왔고 TDD §1.2 #251 표에 적었다 |
| 4 보충 | `2ffb31f35d` | 디스패처 모양의 스폰(`lado:` client request id, 부모·만든 이·자동화 실행 없음)이 상한보다 많이 실패해도 `AUTO_SPAWN_PAUSED` 가 나오지 않음을 고정했다(`TestLadoDispatcherStartsNeverPause`). `CreatedBy: automation` 을 넣으면 실패하는 것을 확인했다 |
| 10 문서·스킬 | `fe30ca8dcc` | 공유 파일 두 표를 `ba67de7e3d` 와의 diff 로 다시 계산했다(고친 파일 334행, 더한 파일 125행). 아래 결정·겹침 절, 점검표 #251 행, TDD §1.2 "After the third upstream sync (#251)", `upstream-overlap.md` §6, ADR 0033 을 썼다 |
| 11 전체 확인 | `c84a6b5fff`, `eaad6f5a02` | 점검표 118행을 병합 전(`25105b1cc8`)·뒤로 다시 쟀다: 자동 명령 101행 468개가 두 쪽 모두 통과, 98행은 upstream 이 지운 `botrepos` 대신 같은 Windows 작업의 정리 시험으로 대체. 102행을 단독으로 돌려 `TestSyncedBuildOpensForkMainDatabase` 의 서브테스트 이름 `#` 이 임시 DB 경로(file: URI)를 자르는 것을 찾아 `before_214`·`before_251` 로 바꿨다. 실제 DB 사본으로 격리 데몬·앱을 띄웠다("격리 기록"). 빈 랩 데몬에서 LADO 워커의 낮은 우선순위와 남은 프로세스 정리를 봤다(110·113행) |
| origin/main 병합 | `5ac13348e8` | #268(#263 자동 허용의 `timeout` 감싼 명령 판정)을 받았다. 바뀐 코드는 LADO 전용 `ladoroutine`(`rules_timeout.go` 추가)·`ladoqueue` 시험뿐이라 충돌이 없었고, 공유 파일 표·점검표에 더할 훅 줄은 없다(95행 자동 허용의 판정 안쪽 변경). `go test ./internal/ladoroutine/ ./internal/service/ladoqueue/` 통과 |

### 맞춰 본 결정

#214 의 여섯 결정(V1 고정, LADO 세션 자동 보관 제외, Claude in Chrome 포크 설정, 사이드 fork 삭제 대체 등)은 그대로다. 아래는 이번 범위에서 새로 정한 것이다.

| upstream 커밋 | 결정 | 포크에서 하는 일 | 지키는 테스트 |
|---|---|---|---|
| `2302885d51` 채팅 세션의 TUI 훅 생략(#12045) | 가드가 읽는 값이 있는 세션에만 복구 | `claudecode/lado_chat_hooks.go`: LADO 표식 다섯 중 하나가 `1` 이면 `PreToolUse`(매처 없음)·`PermissionRequest`, 재확인 파일이 있으면 `SessionStart`. 나머지 채팅 세션은 upstream 의 축소를 받는다. 이벤트 목록은 upstream 채팅 목록 그대로이고 그 항목에 명령만 채운다 | `TestChatLaunchInstallsLadoGuardHooksForEveryLadoSession`, `TestLadoGuardHooksSurviveChatStartsAndBorrowingSubagents` |
| `Service.LoadOrchestratorMode` 추가 | 이것도 V1 고정 | `service/settings/lado_orchestrator_mode.go` 가 `OrchestratorMode`·`LoadOrchestratorMode` 둘 다 v1 로 돌린다. 시작 뒤 V2 지시문 재시작(`RefreshOrchestratorPromptsAfterStart`)은 v2 가 아니라 돌지 않는다 | `TestOrchestratorModeIsV1WhateverIsSaved`, `daemon/lado_orchestrator_mode_test.go` |
| `b6b1f9fd3e` 앱 전체 기본 권한(#11698), 저장된 모델·노력(#11664) | LADO 가 만든 세션에는 넣지 않음 | `session_manager/lado_gate.go` `ladoMadeSpawn`: `lado:` client request id 세션은 계획 권한과 단계 모델만 쓴다 | `TestLadoSpawnKeepsItsModeAndModelOverSettingsDefaults` |
| `30e090c85c` MCP over HTTP(#12048) | 받고 거절 코드가 stdio 와 같은지 고정 | 호출자는 bearer 토큰의 세션이다. LADO 게이트가 같은 세션을 보고, 세션을 못 알아내면 거절한다 | `mcpserver/relay_test.go` `TestLadoRefusalsMatchOverHTTPAndStdio` |
| `3b3a6610b4` 봇 은퇴(#10732, `20261219210000000_drop_bots`) | upstream 삭제를 따름 | daemon 의 봇 배선을 지웠다. 운영 DB 의 봇 행은 0 이라 지워질 데이터가 없다(읽기 전용으로 셈) | `lado_migrate_upstream_sync_test.go` #251 행 |
| `24ef9557a9` 디자인 lint 를 막는 검사로(#12962) | LADO 코드를 고침 | 오류급 LADO 화면 50건을 `Pressable`·`@/components/app-icons` 로 바꿨다. 예외나 경고 모드는 더하지 않았다 | `npm run lint:design` |
| depguard 층 규칙 | 포트 주입 | `ladosetup`·`ladotask`·store 의 재생 표시를 `Deps` 와 `ports` 로 옮겼다. `.golangci.yml` 예외 목록은 늘리지 않았다 | golangci-lint v2.14.0 0건 |
| `5288a0f9b8`·`7653bf03b7` dependabot·security-audit | dependabot 은 받지 않고 security-audit 는 받음 | `.github` 의 `dependabot.yml` 을 지웠다(포크에 매주 의존성 PR 이 열린다). security-audit 는 읽기 전용이고 `ci-ok` 밖이다 | `test ! -e .github/dependabot.yml` |
| ci-main-broken·launch-benchmark 워크플로 | 그대로 받음 | 앞은 upstream 저장소 조건, 뒤는 수동 실행 전용이라 포크에서 돌지 않는다 | — |
| AGENTS.md 의 draft PR 규칙 | LADO 워커는 non-draft | AGENTS.md "PR hygiene" 에 LADO 줄을 더했다. draft 에서는 CI 레인이 돌지 않는다 | — |
| `a939699819`·`b870e00ad2` 앱을 닫아도 데몬 유지(#12756, #12829) | 받음 | 앱 없이 도는 데몬에는 데스크톱 서명(`X-LADO-Desktop`)이 없으므로 LADO 워커에 대한 사람 입력은 거절된다. 셸 세션의 `onBeforeSendHeaders` 리스너는 여전히 `installLadoDesktopOrigin` 하나다(`browser-identity.ts` 는 Browser panel partition 에만 단다) | `TestHumanInputWithoutTheDesktopOriginIsRefusedAndAudited`, `TestDesktopRefusesWhatTheAppDidNotSign` |

### 따로 찾은 겹침과 고친 것

충돌 없이 합쳐졌거나 충돌을 풀며 따로 맞춘 자리다. 다음 동기화에서도 다시 본다.

- **게이트 밖 경로**: 5단계 표(#138 절의 #251 행)에 13개가 있다. 턴 중 모델 바꾸고 이어 가기(#11994, `authorizeLadoMessage`·`authorizeLadoSameAgentSwitch`), Codex 목표(#11232, `authorizeLadoGoal`), 미리 띄운 에이전트(#11816, `ladoRefusesEarlyTaskAgent`), 데스크톱 종료 뒤 재개(#10008, `authorizeLadoRestore`)를 막았다.
- **자동 시작 차단기**(`service/session/auto_spawn_breaker.go`): 디스패처 시작에는 부모·만든 이·자동화 실행이 없어 세지 않는다(`TestLadoDispatcherStartsNeverPause`).
- **첨부 폴더 숨김**: upstream `attachmentstore/agent_text.go` 의 `ignoreWorkspaceAttachments` 가 같은 `.gitignore` 를 써서 포크 `lado_ignore.go` 를 지웠다(R7 대체). `lado_ignore_test.go` 는 회귀 확인으로 남았다.
- **SCM 관찰자**: upstream 이 `ListLiveSessions` 로 바꿔 보관된 LADO 세션(#53)의 열린 PR 을 놓쳤다. `observe/scm/observer.go` `loadRetainedSessions` 가 ID 로 따로 읽는다.
- **Codex 첨부 전송**(#11808): /clear 전 메모 요청은 첨부가 아니라 원문으로 보낸다(`service/chat/clear_memo.go`).
- **채팅 전송 보류**: 포크의 `memoHold`·`dispatchFenced`·`busyOrHeld` 를 upstream 의 새 조건(endpoint refresh, `waitingForResume`, `pauseDrain`)과 함께 둔다. 봇 홈 동기화 필드는 upstream 과 함께 지웠다.
- **kill 실패 단계**: upstream 의 `result`·`recordKillTermination` 흐름에 맞춰 실패 단계를 `KillStage.failed(result, err)`(`lado_kill_stage.go`)로 싣는다.
- **세션 전환**: upstream 이 `launchSourceFor` 를 지워(#10732) `lado_switch.go` 는 `launchSource{env: project.Config.Env}` 를 쓴다.
- **계정 이동**: 포크의 `handoffRoom`·`mostRoom` 구조 안에 upstream 의 같은 로그인 건너뛰기(`sameAccountLogin`)를 넣어 시작 계정(#161)도 같은 규칙을 따른다.
- **SQLite 드라이버**: `timestamp_driver.go` 는 upstream statement cache(포인터 리시버)에 포크 `NewRestore` 를 포인터 리시버로 맞췄다.
- **워크트리 자산 복사**(#22, #137): upstream 이 `CreateWorkspaceProject` 를 wave 로 병렬화했다. 자산 복사는 루트 wave(깊이 0, 인덱스 0) 바로 뒤, 루트가 이미 있지 않을 때 한다.
- **turn_id 쿼리**: upstream 이 더한 14개를 `store/conversation_query_plan_test.go` 의 `turnQueryPlans` 에 쓰는 색인대로 넣었다.
- **데스크톱 main**: tmux 스테이징은 upstream terminal host 로 지웠고, `keepDaemonAlive` 에 LADO 기본값을 둔다. `sentry-config.ts` 는 nightly DSN 도 빈 문자열이다(포크는 DSN 을 싣지 않는다).
- **인스펙터**: upstream 인스펙터가 늘 modular 라 LADO Ask 탭이 `+` launcher 로 갔다. 열린 질문이 있으면 `+` 에 점이 뜬다.
- **이벤트 대기**: `event-transport.ts` `hasGeneralPending` 에 LADO 대기 조건을 다시 넣었다.
- **승인 이름표**: upstream 승인 group 의 `id={questionId}` 밖으로 #192 목적 줄을 뺐다(`ChatTimelineItems.tsx`).
- **워커 목록**: upstream 새 파일 `WorkerListControls.tsx` 의 `WorkerRowActions` 에 `canMessage` 를 더해 #129 동작을 지켰다.
- **i18n**: 10개 언어를 키별 3자 병합했다. upstream 이 지운 키는 en 에 없으면 버렸다(ko 107개).
- **lint:hooks**: 병합 커밋에서는 첫 부모(`HEAD^1`)와 비교하므로 upstream 쪽 `react-hooks/exhaustive-deps` 13줄이 새로 보였다. 이유를 단 억제 주석으로 맞췄다.
- **doc-links**: upstream 이 지운 파일 경로도 실패로 본다. 포크 이력 폴더(`docs/work-history/`, `docs/LJY-PRD/adr/`)를 `HISTORY` 에 두었다. 다음 동기화에서도 이 줄을 지킨다.
- **storage-race**: 행렬이 되어 required check 이름이 `CI / go / storage-race (<패키지>)` 로 바뀌었다.
- **환경 실패**: httpd/controllers 의 파일 감시 시험 4개는 워커 컴퓨터의 inotify 인스턴스(128)가 다 차서 실패한다. 기준선에서도 같았다.

### 기준선과 비교

같은 기계에서 병합 전 기준선(1단계, origin/main `83a3dfe598`)과 병합 뒤 트리(`fe30ca8dcc`)에 같은 명령을 돌려 비교했다(2026-12-28~29). 병합 때문에 새로 실패한 테스트는 없다.

| 명령 | 병합 전 | 병합 뒤 | 차이 |
|---|---|---|---|
| `cd backend && go build ./... && go vet ./...` | 통과 | 통과 | 없음 |
| `cd backend && GOOS=windows go build ./...` | 통과 | 통과 | 없음 |
| `cd backend && go test ./...` | 환경 실패 8건 | 환경 실패만 | 아래 원인 목록. `storage/sqlite` 는 부하 때 기본 10분 제한을 넘어 `-timeout 45m` 으로 다시 돌려 통과했다 |
| `npm run lint` 의 golangci-lint | 0 issues | 0 issues | 없음 |
| `npm run frontend:typecheck` | 통과 | 통과 | 없음 |
| `npm --prefix frontend test` | 73건 실패 / 24,203, 오류 1 | 9건 실패 / 26,608, 오류 2 | 9건(5개 파일)은 따로 돌려 760건 모두 통과. 기준선의 `browser-profile-import` 53·`browser-cookie-repair` 2 는 upstream 이 `better-sqlite3` 를 `node:sqlite` 로 바꿔 통과한다 |
| `npm run product-ui:check` | 통과 | 통과 | 없음 |
| `npm run lint:design`(frontend) | 오류 56(그때는 경고 모드) | 오류 0 | 8단계에서 LADO 화면을 고쳤다 |
| `node --test scripts/*.test.mjs` | 통과 | 통과(95) | 없음 |
| `npm run sqlc && npm run api && node frontend/scripts/sync-tray-catalog.mjs && git diff --exit-code` | — | 차이 없음 | — |

환경 실패의 원인:

- **inotify**: 이 기계의 `fs.inotify.max_user_instances` 는 128 이고 다른 프로세스가 180개 넘게 쓰고 있어 `couldn't initialize inotify: too many open files` 로 실패한다. `workspacewatch`(19건), `observe/usage`(3건), `daemon` `TestUsagePipelineWatchRootsIncludesKimiWrites`, `httpd/controllers` `TestSessionsAPI_StreamWorkspaceChanges`(감시기를 못 만들어 500). 같은 때 기준선 트리(`25105b1cc8`)의 `workspacewatch` 도 같은 문구로 실패했고, 사용자 이름공간(`unshare -r`) 안에서도 부모 한도가 적용돼 피할 수 없다. CI 에서는 통과한다.
- **로그인 셸**: `agentlaunch` `TestLoginShellEnvKeepsThePinFirst`. 기준선과 같다.
- **Keychain**: `pkg/agentcreds` 의 2건은 macOS 전제다. 기준선과 같다.
- **ComputerUse**: `mcpserver` 의 `TestMCP*ComputerUse*`·`TestMCPListsBothTools` 3건은 워커 세션의 `AO_*` 환경 변수를 물려받아서다. 그 변수를 빼면 병합 뒤 트리에서 통과한다. 기준선과 같다.
- **기준선에만 있던 것**: `runtime/tmux` `TestRuntimeIntegration` 은 upstream 이 tmux 런타임을 지워 없어졌다. `TestDevicesAPI_PacedInputReplaysTouchSpacing` 은 병합 뒤 통과했다.
- **프런트 부하**: 전체 실행의 `auto-updater`·`CloudProjectSettingsForm`·`GlobalSettingsForm`(5)·`ProjectSettingsForm`·`ChatMarkdown` 9건은 시간 초과와 `EMFILE` 감시 오류다. 다섯 파일을 따로 돌리면 모두 통과한다. 기준선에도 `GlobalSettingsForm`·`CloudProjectSettingsForm`·`ProjectSettingsForm` 이 같은 이유로 있었다.

### 격리 기록

실제 데이터가 든 사본으로 병합 뒤 빌드(`fe30ca8dcc`)만 띄웠다(2026-12-29, 시각은 KST). 디스크가 DB 크기의 세 배에 모자라 개발자 답에 따라 스냅숏 하나로 병합 뒤 빌드만 보고, 병합 전 값은 스냅숏 자체(병합 전 앱이 쓰던 DB)에서 읽었다. 절차는 아래 "격리 절차 기록"과 같고, 달라진 점은 이 절 끝에 적었다.

**띄우기 전 검사.** `lab-inner.sh` 의 검사가 14:10:54(check)·14:10:57(daemon)·14:21:19(app) 세 번 모두 `isolation ok` 였다. 출력은 #214 기록과 시각·방식·폴더(`run-251`)만 다르다.

**스냅숏.** 14:04:36~14:09:27 에 `VACUUM INTO` 로 만들었다. `ao.db` 22,168,322,048바이트, `lado/` 755 MB. `lado_` 표 89개, 덤프 99,906줄.

**병합 뒤 데몬.** 14:10:57 에 기동해 14:14:45 에 listening 이었다. 그 가운데 3분 27초는 upstream 이 첫 기동 때 만드는 업데이트 전 DB 사본(`backups/ao-before-update.db`, DB 크기만큼)이고, 마이그레이션은 약 20초였다. `/readyz` 는 ready, ERROR 16줄은 모두 네트워크 차단에 따른 scm observer 오류였다. 14:18:59 에 `daemon stopped cleanly` 로 끝났다.

| 값 | 병합 전(스냅숏) | 병합 뒤 |
|---|---|---|
| `goose_db_version` | 333행(최고 `20261216135312664`) | 368행(최고 `20261227111242049`, 새 35개, 빠진 것 0) |
| `lado_goose_db_version` | 48행(최대 47) | 49행(최대 48: #266 의 0048. 실제 앱이 #266 전 빌드라서) |
| `lado_tasks`·계획 리비전·실행·감사 이벤트 | 773·931·2,347·17,806 | 773·931·2,347·17,806 |
| `VerifyLadoAuditChain` | | 0(데몬 뒤, 앱 뒤) |
| 설정 | | `orchestratorMode` v1. `PATCH {"mode":"v2"}` 는 409 `LADO_ORCHESTRATOR_V2_UNSUPPORTED` |

- **LADO API**: 큐·규칙·적용 설정·계정 한도·채팅 보관과 프로젝트별 설정·Ask·지식·보호·저장소·자동 허용·upstream 동기화·단계 에이전트·리뷰 지표·스킬 제안·자가 감시·사용량, 작업·세션 목록이 모두 200 이었다.
- **`lado_` 덤프 차이**(99,906 → 99,909줄)는 두 갈래다. 스키마: 0048 이 `lado_dispatch_settings` 에 `max_heavy_runs`·`worker_cpu_limit`(-1)을 더했다. 시간·격리: 비용 알림 1행과 그 알림 공지 1행, 로그 감시 `down_since`, 대기열 2행의 `next_attempt_at`, 세션 감시 7행의 오프셋, 스킬 검사 64행의 시각, GitLab 보호를 읽지 못한 검증 4행. 지워진 행이나 사라진 값은 없다(#214 와 같은 유형).

**앱.** Electron 44.13.3(dev)을 14:21:19 에 띄워 약 7초 만에 데몬이 listening 이었다. 업데이트 전 사본은 다시 만들지 않았다. 화면은 4 → 28 → 13 → 16 → 18 → 10 순서로 찍었고(점검표 해당 행), 계획 승인 확인 창까지만 보고 승인하지 않았다. 데몬은 SIGTERM 뒤 열린 SSE 때문에 10초 뒤 `graceful shutdown timed out` 으로 끝났고(upstream 동작), 앱은 exit 0 이었다. 실제 `/tmp` 에 격리 실행의 소켓은 남지 않았다.

**정리.** 확인을 마친 뒤 사본(`data/`)과 격리용 `home`·`tmp`·`electron`·`tmux` 를 지웠다. 덤프·goose 목록·API 응답·캡처는 700 폴더 `run-251` 에 남겼고 PR 을 연 뒤 지운다.

**LADO 워커 프로세스.** 실제 데이터 없이 빈 랩(`ao` 를 `c84a6b5fff` 로 빌드, 가짜 `claude` 가 자식 하나와 `setsid` 로 떨어진 자손 하나를 띄우고 sleep 으로 남음)에서 봤다. API 는 `lado:` 요청 id 를 409 `LADO_TASK_REQUIRED` 로 막으므로, 일반 세션을 띄워 끝내고 데몬을 멈춘 뒤 랩 DB 의 `client_request_id` 를 `lado:lado-queue-1/1` 로 바꾸고 다시 띄워 `POST /api/v1/sessions/{id}/restore` 했다(#249 때와 같은 길).

- 사슬은 `ao serve → ao pty-host → ao agent-process supervise → claude` 였다. 일반 세션의 프로세스는 물려받은 scope 에 그대로 있었고, 복원한 LADO 세션의 워커·자식·자손 셋은 새 `ao_lado_workers.slice/ao-lado-worker-<supervise pid>-<ns>.scope` 에 nice 10 으로 있었다. 확인한 세션 자체가 LADO 워커라 nice 는 처음부터 10이었으므로, 구분은 scope 로 했다.
- 워커 환경에는 `AO_LADO_WORKER=1`·`AO_LADO_OWNER=<설치 키>:<세션 id>` 가 있었고, `AO_LADO_LOW_PRIORITY` 는 supervise 가 적용한 뒤 지워 없었다.
- `ao session kill` 5초 뒤 `LADO reap signaled a leftover process … result=sigterm` 으로 setsid 자손이 끝났다(훑은 프로세스 639개, 신호 1개, 10.5ms). 표식 없는 일반 세션의 자손은 남아 있다가 직접 끝냈다. 랩 폴더는 지웠다.

**#214 절차와 달라진 점**

- upstream 이 첫 기동 때 DB 전체를 `~/.ao/data/backups/ao-before-update.db` 로 복사한다. 격리에서도 사본 크기만큼 디스크가 더 든다(이번에 약 22G, 3분 27초). 실제 업데이트도 같으므로 PR 의 첫 기동 안내에 적는다.
- 이 기계의 화면은 `DISPLAY=:1` 이다(`:0` 아님).
- dev 앱의 준비는 upstream 의 `frontend/scripts/dev-prepare.mjs` 가 한다(데몬·브라우저 확장·agent-browser·acp-runtime 을 `~/.ao/build-cache` 에 캐시, 이번에 33초).
- 첫 실행 안내 창은 "이제 병합 시 워커 세션이 자동으로 보관됩니다" 하나였다(`확인`).
- 보드의 `작업` 버튼은 upstream 의 새 작업 화면(`#/new?project=`)으로 간다. 작업 대화상자는 계획 카드 본문을 눌러 연다.

## 이번 동기화 기록 (#214)

`117d16aa17..95c23fa329` 의 커밋 391개를 병합 커밋 `83efb89fb8` 하나로 합치고, 보정은 그 뒤 주제별 커밋으로 나눴다. 충돌은 78개 파일이었고 첫 동기화와 같은 규칙(R1~R7, TDD §1.4)으로 풀었다. 고정 커밋 뒤의 upstream 커밋과 v0.16.2 릴리스 브랜치 전용 커밋은 들지 않았다.

### 맞춰 본 변경 여섯 가지의 결정

| upstream 커밋 | 결정 | 포크에서 하는 일 | 지키는 테스트 |
|---|---|---|---|
| `b3e24eb656`(+`823083ab3b`) 오케스트레이터 V2 | V1 고정 | `service/settings/lado_orchestrator_mode.go`: `OrchestratorMode`·`Get` 은 저장값과 상관없이 v1, `SetOrchestratorMode(v2)` 는 409. 화면의 전환 행은 감췄다. V2 전용인 예약 워커(`daemon/routine_workers.go`)도 돌지 않는다. `prompt.go` 에서 LADO 오케스트레이터 분기가 V2 보다 앞이다. LADO 를 쓰지 않는 프로젝트에서도 V2 는 켤 수 없다(설정이 앱에 하나뿐) | `daemon/lado_orchestrator_mode_test.go`, `GeneralSettingsSection.test.tsx` |
| `c148944ee5` 병합된 세션 자동 보관 | 받고 LADO 세션 제외 | `lifecycle/reactions.go` `canAutoArchiveOnPRMerge` 가 `domain.IsLadoWorkerClientRequestID` 를 뺀다. SCM observer 의 폴링 범위(`observe/scm/lado_archive.go`)도 같은 판정이다. LADO 워커는 계속 `ladoqueue/finished.go` 가 닫는다. 보통 워커는 upstream 기본값(켜짐)이다 | `lado_auto_archive_test.go`, `lado_archive_test.go` |
| `30306a64e3` Claude in Chrome | 포크 설정 유지 | upstream 카드를 감추고(`LocalHarnessContent.tsx`) 15초 재시작 경로를 끊었다(`daemon.go`). 값은 `applyLadoLaunchEnv` 가 마지막에 정한다. upstream 의 `/settings/claude-in-chrome` GET·PATCH 는 남아 있지만 저장된 값을 읽는 곳이 없다 | `lado_upstream_chrome_test.go`, `TestDaemonKeepsLadoSyncWiring` |
| `f73d689de4` 브라우저 승인 제거 | 받기 | LADO 코드는 지워진 승인 코드를 쓰지 않는다. 마이그레이션 `20261216132855659` 이 `browser_approval` 알림 행을 지우고 나머지 알림은 그대로 옮긴다 | `lado_migrate_upstream_sync_test.go` |
| `dccedb13ee` 상시 지침 축소 | 받고 LADO 재적용 | `ladoReadOnlyDroppedSections` 를 새 절 제목으로, `ladoSystemPromptGuard` 의 치환 문구와 `ladoPanelPointer` 의 경로 추출을 새 문구로 맞췄다. 치환 대상이 원문에 없으면 실패하는 테스트를 뒀다 | `lado_worker_prompt_test.go`, `lado_prompt_test.go` |
| `138733505c` 사이드 fork 삭제 | upstream 으로 대체 | `lado_side_cleanup.go` 와 `ladoCleanup` 배선을 지웠다(점검표 72행 '대체') | `service/chat/side_cleanup_test.go`, `acp/lado_fork_delete_test.go` |

### 따로 찾은 겹침과 고친 것

다음 동기화에서도 다시 볼 자리다.

- **게이트 밖 시작 경로**
  - `Manager.Spawn` 은 subagent 를 맨 앞에서 `spawnSubagent` 로 보낸다. LADO 게이트를 그보다 먼저 두고, `ladogate` 가 subagent 의 프로젝트를 부모 세션에서 읽는다. LADO 프로젝트의 subagent 는 모두 `LADO_TASK_REQUIRED` 로 거절한다. `subagent.go` 가 설정 폴더를 정하는 두 곳에는 `applyLadoSetupHome` 을 넣었다.
  - 세션을 다른 컴퓨터로 옮기는 길(`session_manager/transfer.go`)은 LADO 세션이면 409 `LADO_SESSION_NOT_MOVABLE`.
  - 만든 PR 자동 claim(`ClaimCreatedPRs`)은 읽기 전용 LADO 세션을 건너뛴다. 보고된 PR 연결(#71)과는 이미 가진 PR 을 서로 건너뛰어 두 번 처리하지 않는다.
  - 저장소 추가가 프로젝트 루트를 옮기는 길(`service/project/repos.go` `AddRepo`)은 LADO 가 켜져 있으면 409 `LADO_PROJECT_ADD_REPO_BLOCKED`. 이미 옮겨진 프로젝트에서 LADO 를 켜면 409 `LADO_PROJECT_ROOT_MOVED`.
  - `SendWithClientMessageID` 가 새 전송 입구다. 첫 줄에서 `authorizeLadoSend` 를 부른다.
- **관리자 병합**(`request.Admin`): 새 관리자 병합도 LADO `authorize`·`authorizeFresh` 를 거친다. readiness 가드와 병합 큐만 건너뛴다.
- **PR 피드백 묶음**(`d396910c09`, `5259875818`): upstream `lifecycle/batch.go` 를 받고, 포크의 #89 묶음 코드 중 같은 일을 하는 부분은 지웠다. 답글 필터, 코멘트 상한, 빠진 코멘트 안내, 해결 안내는 항목을 만들 때 적용한다. LADO 안내 문구는 메시지 끝의 `PR:` 줄보다 앞에 둔다(화면이 `/\nPR: (\S+)\s*$/` 로 읽는다). 업그레이드하는 순간 대기 중이던 옛 형식의 묶음 메시지는 한 번 더 갈 수 있다.
- **4,000자를 넘는 메시지**는 세션 폴더의 첨부 파일로 빠진다. 그 폴더가 추적되지 않은 파일로 보여 LADO 검증이 `worktree_dirty` 를 냈다. `attachmentstore/lado_ignore.go` 가 그 폴더를 git 에서 숨긴다.
- **리뷰어 checkout**(`4e30b6636c`): 저장소 host 를 글자 그대로 비교해, SSH 포트가 붙은 자체 GitLab origin 이면 `REVIEW_INVALID` 로 막혔다. `domain.LadoSameRemoteHost` 로 비교한다.
- **공유 채팅 호스트**(`e84e3e676a`): 풀은 실행 인자와 공통 env 로 나뉜다. LADO 의 세션별 홈과 읽기 전용 표시는 공통 env 쪽이라 홈이 다른 두 세션은 호스트를 나눠 쓰지 않는다(`lado_pool_home_test.go`, `lado_shared_host_test.go`).
- **`/clear`**: upstream 의 새 fresh session(`0d0cb217f4`)이 포크의 `/clear` 와 겹친다. 포크 쪽을 남겼다(`freshSessionEnabled && !onClear`). 비우면서 답하지 못한 메시지를 잇는 길은 `lado_clear_unanswered.go` 가 맡는다.
- **CLI `--json` 계약**: upstream 이 모든 명령에 `--json` 을 요구한다(`TestEveryCommandPrintsJSONOrRefusesIt`). 새 LADO 명령은 `ctx.bindJSON` 으로 플래그를 달거나 `cli/lado_json.go` 의 `ladoJSONRefused` 에 이유와 함께 등록한다.
- **`kill` 의 새 실패 반환 두 곳**(`EndSubagents`, `reposWithCleanup`)도 `killFailed(...)` 로 감쌌다. 이제 20줄이다(점검표 97행).
- **오류 린트 범위 확대**: 아래 "internal/errors 로 바꿀 곳" 끝 문단.
- **디자인 lint**(`dfd8e44492`): 경고 모드로 받았고, LADO 화면은 `--rebaseline` 으로 기준선에 넣었다. 기준선에 넣을 수 없는 오류급 56건(`ao/no-raw-button` 28, `lucide-react` 직접 import 25, `ao/motion-tokens` 3)은 남아 있다. upstream 이 `frontend.yml` 의 `--warn-only` 를 떼면 CI 가 막히므로 다음 동기화에서 먼저 본다.
- **디자인 가드 테스트**(`design-system-guard.test.ts`): lint 와 달리 막는 검사다. 허용한 글자 크기·세기, 아이콘 크기, 모서리 class 만 쓸 수 있어 LADO 화면 class 를 그 목록으로 바꿨다. 새 LADO 화면도 AGENTS.md 의 표에서 고른다.
- **이동한 upstream 패키지**: internal/skillbridge → `backend/pkg/skillbridge`, 사용 한도 → `backend/pkg/usagelimit`, `service/bot/{folders,setup}.go` → `service/reposetup`, `domain.IsActionableReviewComment` → `backend/pkg/contract`. LADO 코드는 import 만 바꿨다.

### 기준선과 비교

같은 기계에서 origin/main `c517a60b4a` 와 병합 뒤 트리에 같은 명령을 돌려 비교했다(2026-12-21). 병합 때문에 새로 실패한 테스트는 없다.

| 명령 | 병합 전 | 병합 뒤 | 차이 |
|---|---|---|---|
| `cd backend && go build ./... && go vet ./...` | 통과 | 통과 | 없음 |
| `cd backend && go test ./...` | 환경 실패 4건 | 같은 4건 | 없음 |
| `npm run lint` 의 golangci-lint | 0 issues | 0 issues | upstream 이 넓힌 규칙에 걸린 LADO 코드 562곳을 고쳤다. CI 의 `go / lint` 는 전체 실행이 5분을 넘어 시간 초과로 한 번 실패했다(지적은 0건). 병합 전에도 4분 20초가 걸려 `run.timeout` 을 10분으로 늘렸다 |
| `npm run frontend:typecheck` | 통과 | 통과 | 없음 |
| `npm --prefix frontend test` | 54건 실패 / 22,461 | 55건 실패 / 24,097 | 1건은 upstream 이 더한 `browser-profile-import.test.ts` 의 새 테스트로 원인이 같다 |
| `npm run product-ui:check` | 통과 | 통과 | 없음 |

환경 실패의 원인:

- **Go 4건**: `runtime/tmux` `TestRuntimeIntegration`(tmux 3.4 의 오류 문구), `agentlaunch` `TestLoginShellEnvKeepsThePinFirst`(로그인 셸 환경), `pkg/agentcreds` 의 Keychain 테스트 2건(macOS 전제).
- **프런트 54·55건**: 모두 `browser-cookie-repair.test.ts` 와 `browser-profile-import.test.ts` 다. `npm ci --ignore-scripts` 로 설치해 `better-sqlite3` 바인딩이 없다. CI 에서는 통과한다.
- **inotify**: 이 기계는 `fs.inotify.max_user_instances=128` 이라 Orchestrator 앱이 떠 있으면 `httpd/controllers` 의 파일 감시 테스트 4건과 `observe/usage` 가 실패할 때가 있다. 병합 전에도 같았고, 병합 뒤 마지막 실행에서는 나지 않았다.
- **부하**: 다른 작업과 겹친 마지막 전체 실행에서 `GlobalSettingsForm.test.tsx` 2건이 시간을 넘겼다. 앞선 전체 실행에서는 통과했고, 단독으로 두 번 돌려 모두 통과했다(65건).

### 격리 기록

실제 데이터가 든 사본으로 병합 전·후 빌드를 차례로 띄워 비교했다(2026-12-21, 시각은 KST). 절차는 아래 "격리 절차 기록"과 같고, 달라진 점은 이 절 끝에 적었다.

**띄우기 전 검사.** `lab-inner.sh` 가 이름공간 안에서 띄우기 직전에 검사하고, 하나라도 다르면 종료 코드 7 로 끝나 데몬을 띄우지 않는다. 17번 모두 `isolation ok` 였다.

| 실행 폴더 | 빌드 | 검사 시각(방식) |
|---|---|---|
| `probe` | 검사만 | 15:16:24(check) |
| `run-verify`(빈 데이터) | 병합 뒤 | 15:59:22, 17:51:35, 18:42:17(daemon) |
| `run-before` | origin/main `c517a60b4a` | 16:55:45(daemon), 17:05:25·17:06:28·17:06:47(app), 18:34:13·18:35:09(daemon) |
| `run-after` | 병합 뒤 | 17:58:20(check), 17:58:25(daemon), 18:03:02(app), 18:18:37(daemon), 18:23:36(app), 18:32:36(daemon) |
| `run-ab` | origin/main(속도 비교용) | 18:18:37(daemon) |

검사 출력(17:58:25 의 것. 나머지는 시각·방식·폴더만 다르다):

```text
== isolation check 2026-12-21 17:58:25 KST mode=daemon run=/var/tmp/ao-sync-lab/run-after
lab mode: 700 /var/tmp/ao-sync-lab / 700 /var/tmp/ao-sync-lab/run-after
devices: lo
curl: (6) Could not resolve host: api.github.com
connect https://api.github.com -> curl exit 6
curl: (7) Failed to connect to 1.1.1.1 port 443 after 0 ms: Couldn't connect to server
connect https://1.1.1.1 -> curl exit 7
curl: (6) Could not resolve host: gitlab.com
connect https://gitlab.com -> curl exit 6
touch: '~/.ao/.lab-probe'에 touch 명령 실행 불가: 읽기전용 파일 시스템
~/.ao is read-only
isolation ok
```

**스냅숏.** 15:15:53~15:18:05 에 `VACUUM INTO` 로 만들었다. `ao.db` 19,352,494,080바이트, `lado/` 619 MB. `lado_` 표 83개, 덤프 86,271줄.

**병합 뒤 데몬.** 17:58:28 에 기동해 약 8초 만에 `/readyz` 가 ready 였다. 첫 동기화 때의 `VACUUM`(7분 44초)은 없었다. 18:02:42 에 `daemon stopped cleanly` 로 끝났다.

| 값 | 병합 전 | 병합 뒤 |
|---|---|---|
| `goose_db_version` | 308행 | 333행(최고 `20261216135312664`) |
| `lado_goose_db_version` | 43행(최대 42) | 43행(최대 42) |
| 세션(살아 있는 것) | 3,901(14) | 3,901(14) |
| `lado_tasks`·계획 리비전·계획 승인 | 677·818·613 | 677·818·613 |
| `VerifyLadoAuditChain` | 0 | 0 |
| 알림 | 그대로 | `browser_approval` 25행만 지워짐(`20261216132855659`) |
| 설정 | | `orchestratorMode` v1, `archiveOnMerge` true, `claudeInChrome` "follow" |

- **자동 보관된 세션은 0개다.** 마이그레이션 `20261210073958715` 이 `terminate_on_pr_merge` 를 1 로 바꾼 살아 있는 세션은 4개인데 모두 LADO 워커라 보관되지 않는다. 살아 있는 보통 워커는 없었다.
- **`lado_` 덤프 차이**는 바뀐 8행과 더한 6행이고, 병합 전 빌드를 같은 사본으로 띄웠을 때와 같은 행들이다. 원인은 네트워크가 없는 것과 지난 시간이다(첫 동기화 기록의 유형).
- **세션 차이 하나**: `egm-1771` 은 병합 전 실행에서 killed, 병합 뒤 실행에서 exited 로 끝났다. 계획 워커 시간 초과 판정과 기동 때의 reconcile 중 어느 쪽이 먼저 도느냐에 따른 것이고 그 코드는 바뀌지 않았다.
- **속도**: 앱을 처음 띄웠을 때 화면이 느렸다. 두 빌드를 나란히 띄워 재니 요청 시간은 같은 범위였다. 첫 기동의 검색 색인과 기계 부하 탓이다.

**화면.** 4 → 28 → 13 → 16 → 18 → 10 순서로 병합 전·후를 찍어 비교했고 내용이 같았다. 여섯 결정은 `captures/after/decision-*.png` 로 확인했다: V2 전환 행과 명령 팔레트 항목이 없고, `병합 시 보관` 이 있고, Claude Code 상세에 upstream Chrome 카드가 없다.

**정리.** 18:35:55 에 `snapshot`·`run-before`·`run-after`·`run-ab`·`run-verify`·`probe` 를 지웠다(18:42 의 `run-verify` 는 빈 데이터이고 18:43 에 지웠다). 랩 폴더에 DB 파일과 심볼릭 링크가 없고 격리 프로세스와 마운트도 남지 않았다. 캡처와 도구만 남아 있다.

**첫 동기화 절차와 달라진 점**

- 격리 검사를 `lab-inner.sh` 안에 넣었다. 유닉스 소켓은 네트워크 이름공간이 막지 못하므로 Docker 소켓과 세션 버스도 `/dev/null` 로 가린다.
- 이 기계는 inotify 인스턴스(최대 128)가 모자랄 때가 있어 `noinotify.so` 를 `LD_PRELOAD` 로 넣었다.
- 확인 창은 창 id 로 찍는다. 화면 좌표로 찍으면 개발자의 다른 창이 찍힌다. 창이 뜨기 앞뒤의 `xwininfo -root -tree | grep -i electron` 을 비교해 id 를 찾고 `ffmpeg -f x11grab -window_id <id> -video_size 647x323 -i :0.0 -frames:v 1 <png>` 로 찍는다.
- 첫 실행 안내 창이 두 개다. "이제 프로젝트를 클릭하면 오케스트레이터가 열립니다"는 `계속 보드 열기`, "이제 병합 시 워커 세션이 자동으로 보관됩니다"는 `확인` 으로 닫는다.
- 세션 화면은 인스펙터가 접혀 있다. `인스펙터 패널 열기` 를 눌러야 LADO 실행 패널이 보인다.

## 공유 파일 목록

### 만든 방법

```bash
B=95c23fa3296544e961c7bd03559003511a139d41; U=ba67de7e3d04ecbc9b2e29d27072bee17c02f4d0
# 포크가 고친 upstream 파일 / 포크가 더한 파일 — 병합이 끝난 브랜치를 고정 커밋과 비교한다
git diff --name-only --no-renames --diff-filter=M $U HEAD
git diff --name-only --no-renames --diff-filter=A $U HEAD
# LADO 전용 파일은 뺀다: 경로 조각이 lado 로 시작(대소문자 무시), docs/LJY-PRD/, LADO*.md, migrations_lado/
grep -viE '(^|/)lado[^/]*(/|$)' | grep -v '^docs/LJY-PRD/' | grep -vE '(^|/)LADO[^/]*\.md$' | grep -v 'migrations_lado/'
# 포크 커밋: 파일마다
git log --first-parent --format='%h %s' 55b02b848d..<병합 전 origin/main> -- <파일>
# upstream 쪽 상태(+줄/-줄은 --numstat)
git -c diff.renameLimit=20000 diff --name-status --no-renames $B $U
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
- **처리(3단계)**: 파일마다 포크 쪽·upstream 쪽·훅 재적용·삭제 수용을 적는다. `#214:` 앞은 첫 동기화와 그 뒤 PR 의 기록(`다음 동기화:` 메모 포함), `#214:` 는 둘째 동기화, `#251:` 은 이번 동기화의 처리다. `#251:` 의 `충돌` 은 병합 때 충돌 표식이 난 파일(98개), `병합 뒤 보정(N단계)` 는 "이번 동기화 기록 (#251)" 진행 표의 그 단계 커밋이 고친 파일이다. 표 밖 행(`docs/work-history` 묶음 등)은 처리를 적지 않았다. `병합 뒤 보정`은 병합 커밋 다음의 커밋이 다시 고쳤다는 뜻이다.

요약:

| | 파일 수 |
|---|---|
| 포크가 고친 upstream 파일 | 357행. 지금 upstream 과 다른 파일은 341개(이번에 upstream 도 바꾸거나 더한 파일 265개, 그대로인 파일 76개)다. 나머지 16행은 이제 upstream 과 같거나 이미 지운 파일로, 이유를 남기려고 둔다 |
| 포크가 더한 lado 접두어 없는 파일 | 126행, 파일 206개(`docs/work-history` 등은 한 행으로 묶음) |

### PR 마다 CI 가 검사한다 (#184)

#182·#183 이 공유 파일을 고치고도 아래 두 표의 PR 번호와 기능 점검표 행을 남기지 않은 채 병합됐다. 그 뒤로 main 을 향한 PR 마다 `.github/workflows/lado-upstream-sync-check.yml` 의 **LADO upstream sync doc / upstream-sync-doc** 검사가 `scripts/lado-upstream-sync-check.mjs` 로 이 문서를 본다.

- **대상 파일**: PR 이 바꾸거나 더한 파일(merge-base..head, 상태 A·M). 위 '만든 방법' 의 LADO 전용 규칙(경로 조각이 lado 로 시작, `docs/LJY-PRD/`, `LADO*.md`, `migrations_lado/`)에 걸리는 파일과 생성 파일(`openapi.yaml`, `frontend/src/api/schema.ts`, `tray-catalog.generated.ts`, `storage/sqlite/gen/`), 지운 파일은 뺀다.
- **요구**: 대상 파일마다 '포크가 고친 upstream 파일' 또는 '포크가 더한 lado 접두어 없는 파일' 표의 행(첫 칸의 경로, `*`·`**` 패턴 포함)의 PR 열에 이 PR 번호가 있다. 대상 파일이 하나라도 있으면 아래 '점검표' 에 PR 열이 이 PR 번호인 행이 있다(`#18` 은 `#183` 에 들지 않는다).
- **어느 표에 더하나**: 행이 없는 파일은 '## 기준 커밋' 표의 '병합할 upstream(고정)' 커밋에 그 경로가 있으면 '고친' 표에, 없으면 '더한' 표에 더하라고 짚는다. 다음 동기화가 그 sha 를 바꾸면 검사도 따라간다.
- **면제**
  - LADO 전용·생성 파일·삭제만 바뀐 PR 은 대상이 없어 통과한다.
  - upstream 동기화 PR: PR 안의 병합 커밋 부모 중 base 에 없고 포크 첫 커밋 `652f5597b0` 을 품지 않는 것(upstream 이력)이 있으면 검사를 건너뛴다. 파트 브랜치·main 을 다시 병합한 커밋은 면제되지 않는다.
  - 기능이 아닌 변경(버그 수정·CI·문서)은 PR 본문에 `upstream-sync-check: no-feature-row <이유>` 줄(이유 5자 이상)을 넣어 점검표 행만 면제한다. 공유 파일 표의 PR 번호는 면제되지 않는다.
- **PR 번호는 PR 을 연 뒤 정해진다.** 첫 실행이 실패하면 번호를 채워 다시 push 한다(synchronize 로 다시 돈다). 본문만 고치면 edited 로 다시 돈다.
- **로컬 재현**: `node scripts/lado-upstream-sync-check.mjs --pr <N> --base origin/main --head HEAD`(문서는 작업 트리의 것을 읽는다. 커밋의 문서로 보려면 `--doc-ref <rev>`, 본문 면제 줄은 `--body-file <파일>`). 종료 코드 0 통과·면제, 1 문서에 빠진 것, 2 사용법·git 오류.
- **Sentry 안전 코드(같은 #184)**: `backend/internal/observe/sentryobs/lado_errorcodes_test.go` 의 `TestLadoServerFaultCodesAreSafeForSentry` 가 상수·변수·한 단계 감싼 함수로 넘긴 500 코드까지 찾는다. 동기화 PR 에서 이 테스트가 upstream 코드를 짚으면 upstream `sentryobs.go` 가 아니라 `lado_safe_error_codes.go` 의 upstream 묶음에 더한다.

### 첫 동기화(#130)에서 미리 본 것

- **upstream 이 지운 파일 5개에 포크 수정이 있다(R3).**
  - `session_manager/agent_switching.go`, `agent_switching_chat.go`: LADO 게이트·`safeNativeTranscriptPath`(`ladoProjectsLinkHolds`)·LADO 프롬프트 harness 훅. 새 전환 경로로 옮긴다(session 파트, 8단계).
  - `frontend/.../GlobalNewTaskDialog.tsx`·`.test.tsx`: `onIssueTasksCreated`·`initialPrompt` 훅. 새 진입점으로 옮긴다(feboard 파트, 17단계).
  - `cloud/Dockerfile`: #102 의 Debian 고정 버전 수정. 삭제를 받는다.
- **upstream 이 안 바꾼 포크 수정 10개**는 병합 때 포크 쪽이 그대로 남는다(`claudecode/install.go`, `scm/gitlab/cache.go`·`provider.go`, `service/session/status_readiness_test.go`, `desktop-version-floor.json`, `frontend/scripts/mac-differential-v2.test.mjs`, `frontend/src/main/daemon-owner.ts`·`feature-builds.ts`·`mac-differential-v2-protocol.ts`·`ui-settings.ts`). 주변 upstream 코드가 바뀌었으면 컴파일로 드러난다.
- **파트 경로 밖의 포크 추가 파일**: `backend/internal/gitlfs/**`, `backend/internal/projectmemo/**` 는 upstream 에 없어 충돌하지 않는다. 어느 영역 파트의 affected_paths 에도 없어 통합으로 적었다. 컴파일을 깨면 merge 파트가 최소 수정한다.
- **마이그레이션 0216**: `storage/sqlite/migrations/0216_conversation_turn_lookup_indexes.sql` 과 그 테스트는 storage 파트(6단계)가 지운다(upstream 의 216 금지 번호).
- **CI**: .github/scripts/sqlite-race-shard.sh·.github/sqlite-race-weights.tsv(#100)는 upstream storage-race 로 대체하며 지운다(merge 파트, 5단계).

### 포크가 고친 upstream 파일 (358)

`httpd/router.go`·`service/chat/queue.go` 두 행은 #130 뒤 #143(PR #180)이 처음 고친 파일이라 #119(PR #181)에서 더했다. `frontend/src/preload.test.ts` 행은 #130 뒤 #124(PR #200)가 처음 고친 파일이라 PR #200 에서 더했다. `cli/report.go`·`httpd/controllers/reports.go`·`service/report/service.go`·`storage/sqlite/store/report_store.go`·`skillassets/using-ao/commands/report.md` 다섯 행은 #130 뒤 #191(PR #205)이 처음 고친 파일이라 PR #205 에서 더했다. `i18n/ru.json`·`tr.json` 두 행은 공통 조상에 없고 upstream(117d16aa17)이 더한 파일인데, #130(PR #131)이 포크 LADO 키를 더해 그 뒤 PR 마다 고쳐 왔다. 위 목록 명령(`--diff-filter=M $B`)에는 잡히지 않아 #184 에서 더했다. `service/session/kept_artifacts_test.go` 행도 공통 조상에 없고 upstream 이 더한 테스트를 #131 이 그대로 받은 파일인데, #106(PR #197)이 날짜 시한폭탄을 고치려고 처음 고쳤고 같은 까닭으로 목록 명령에 잡히지 않아 #201 에서 더했다. `frontend/src/renderer/components/chat/ChatTimelineItems.test.tsx` 행은 #130 뒤 #192(PR #207)가 처음 고친 파일이라 PR #207 에서 더했다. `.gitignore` 행은 #130 뒤 #194(PR #213)가 처음 고친 파일이라 PR #213 에서 더했다. 이 행들의 upstream 쪽 열은 #130 기준으로 재지 않았다. `chatdriver/acp/client.go`·`conversation.go`·`driver.go`·`chatdriver/registry/registry.go`·`registry_test.go` 다섯 행은 #130 뒤 #196(PR #215)이 처음 고친 파일이라 PR #215 에서 더했다. `.github/workflows/ci.yml`·`CONTRIBUTING.md`·`botrepos/workspace_test.go`·`cli/bot_test.go`·`cli/dto_drift_e2e_test.go`·`cli/serve.go`·`scripts/ci-lanes.test.mjs` 일곱 행은 #130 뒤 #222(PR #223)가 처음 고친 파일이라 PR #223 에서 더했다. #214 는 두 표를 고정 커밋과의 diff 로 다시 계산해, #130 뒤 처음 고친 파일과 upstream 이 공통 조상 뒤 더한 파일까지 빠진 행을 모두 더했다. upstream 쪽 열도 이번 범위(`117d16aa17..95c23fa329`)의 값으로 바꿨다. `settings/harness/HarnessConnectorsPanel.tsx`·`HarnessConnectorsPanel.test.tsx` 두 행은 #214 뒤 #162(PR #229)가 처음 고친 파일이라 PR #229 에서 더했다. upstream 쪽 열은 #214 범위의 값이다. `service/agentaccounts/service.go`·`handoff_target_test.go` 두 행은 #214 뒤 #161(PR #228)이 처음 고친 파일이라 PR #228 에서 더했다. `chatdriver/acp/permissions_test.go` 행은 공통 조상에 없고 upstream 이 #214 범위에서 더한 파일인데, #214 뒤 #232(PR #233)가 처음 고친 파일이라 PR #233 에서 더했다. upstream 쪽 열은 #214 범위의 값이다. `.agents/skills/bug-triage/SKILL.md`·`skillassets/bug-triage/SKILL.md`·`domain/usage.go`·`httpd/controllers/sessions.go`·`sessions_latest_message_test.go`·`observe/usage/coordinator.go`·`ingestor.go`·`sqlite_source.go`·`service/usage/collector.go`·`queries/usage.sql`·`store/session_store.go`·`usage_store.go`·`usage_store_test.go` 열세 행은 #214 뒤 #224(PR #244)가 처음 고친 파일이라 PR #244 에서 더했다. `sessions_latest_message_test.go` 는 공통 조상에 없고 upstream 이 #214 범위에서 더한 파일이다. upstream 쪽 열은 #214 범위의 값이다. `sessionenv/sessionenv.go`·`sessionenv_test.go` 두 행은 #214 뒤 #249(PR #254)가 처음 고친 파일이라 PR #254 에서 더했다. upstream 쪽 열은 #214 범위의 값이다. `persistenthost/command.go`·`cli/agent_process.go` 두 행은 #130 뒤 #248(PR #259)이 처음 고친 파일이라 PR #259 에서 더했다. #251 은 두 표를 `ba67de7e3d` 와의 diff 로 다시 계산했다. upstream 쪽 열은 모두 이번 범위(`95c23fa329..ba67de7e3d`)의 값이고, 빠졌던 22행을 더했다: upstream 이 이번 범위에서 더한 파일에 LADO 훅을 단 것(`service/chat/goal.go`·`switch_and_continue.go`, `session_manager/resume_after_quit.go`·`task_agent.go`, `WorkerListControls.tsx` 등), `react-hooks/exhaustive-deps` 억제 주석만 단 upstream 파일 11개, `scripts/check-doc-links.mjs`, 다시 만든 `gen/usage.sql.go` 다. `PRPills.tsx`·`PRTabPane.tsx`·`SessionLinkPreviewCard.tsx`·`SessionQuickDetails.tsx`·`SidebarV2.tsx`·`lib/pr-display.ts`·`lib/session-pr-line.ts` 와 그 테스트, 모바일 `api.ts`·`orchestratorView.ts`·`prView.ts`·`sessionStatus.ts` 와 그 테스트 열아홉 행은 #251 뒤 #267(PR #274)이 처음 고친 파일이라 PR #274 에서 더했다. upstream 쪽 열은 #251 범위의 값이다. `frontend/src/renderer/routeTree.gen.ts` 행은 #251 뒤 #280(PR #287)이 처음 고친 파일이라 PR #287 에서 더했다. upstream 쪽 열은 #251 범위의 값이다.

| 파일 | 포크 커밋(PR) | 종류 | upstream 쪽 | 맡을 파트 | 처리(3단계) |
|---|---|---|---|---|---|
| `.agents/skills/bug-triage/SKILL.md` | #244 | 포크 버그 수정 (문서) | 수정(+1/-1) | 통합 | #244(#224): 로그 설명 한 문단: 옛 `~/.ao/daemon.log` 에는 유지 모드 데몬의 시작 초기 기록과 panic 만 남고 16MiB(+`.1`) 상한이다. `backend/internal/skillassets/bug-triage/SKILL.md` 와 같은 문장이어야 `skillassets` 테스트가 통과한다; #251: 자동 병합 |
| `.github/.gitleaks.toml` | #13 | CI | 그대로 | merge | 자동 병합(포크 줄 + upstream 쪽); 포크의 LADO 합성 토큰 허용 줄(`ghp_[Ll]ado…`)이 자동 병합으로 남음; #214: upstream 변경 없음; #251: upstream 변경 없음 |
| `.github/workflows/ci.yml` | #223, #226 | CI | 수정(+46/-2) | merge | 다음 동기화: `go` 의 `windows` 와 `cli-e2e` 의 `native` 입력에 `\|\| github.repository == 'LJY981008/agent-orchestrator-fork'` 를 유지한다. 빠지면 PR 에서 Windows 작업이 돌지 않고 `scripts/ci-lanes.test.mjs` 가 실패한다(98행); #214: 충돌, upstream 쪽 + 포크 훅; #251: 자동 병합 |
| `.github/workflows/cli-e2e.yml` | #115 | CI | 수정(+3/-2) | merge | R6: upstream 쪽 + 5단계 포크 차이(CI 워크플로 표); #114 macOS exclude 를 upstream 의 `inputs.native` 행렬 아래에 다시 넣음; #214: upstream 변경 없음; #251: 자동 병합 |
| `.github/workflows/frontend.yml` | #115 | CI | 수정(+116/-37) | merge | R6: upstream 쪽 + 5단계 포크 차이(CI 워크플로 표); #114 저장소 조건을 upstream 의 mac-update-helper·mac-dmg-layout 두 작업의 `if` 에 더함; #214: 자동 병합; #251: 자동 병합 |
| `.github/workflows/go.yml` | #31, #100, #272 | CI | 수정(+35/-10) | merge | R6: upstream 쪽 + 5단계 포크 차이(CI 워크플로 표); Windows ladoverify 단계를 windows-workspace 에 다시 넣음; #99/#100 sqlite-race 6샤드는 upstream storage-race 로 대체; #214: 자동 병합; #251: 자동 병합; #272(#271): storage-race 의 `Pre-warm SQLite snapshots and run historical migrations` 단계가 `!race` 테스트를 4묶음이 아니라 테스트 하나씩 `xargs -P 4` 로 돌리고(`-test.v`, 테스트 개수 줄), 위 주석의 파일 수·시간을 고쳤다. 다음 동기화: upstream 이 이 단계를 바꾸지 않았으면 포크 쪽을 유지한다. 바꿨다면 테스트마다 별도 실행과 `-test.timeout=5m` 을 살리고 `scripts/ci-sharding.test.mjs` 의 `historical migrations run each !race test once in its own timed process` 로 확인한다 |
| `.github/workflows/harness-release-feeds.yml` | #269 | CI | 그대로 | 통합 | #251: upstream 변경 없음. `live-feeds` 의 `if` 한 줄에 `github.event_name != 'pull_request'` 를 더해 포크에서는 PR 에서도 건너뛴다(CI 워크플로 표). 다음 동기화에서 upstream 이 이 줄을 바꾸면 포크 저장소의 `pull_request` 를 건너뛰는 조건을 유지한다 |
| `.github/workflows/host-packages.yml` | #131, #269 | CI | 수정(+147/-34) | 통합 | #214: 자동 병합; #251: 충돌, upstream 쪽 + 포크 훅 |
| `.gitignore` | #213, #256, #269 | 설정(포크 줄) | 수정(+0/-1) | 통합 | 다음 동기화도 포크 허용 줄 유지: `# Locally-added agent skills` 목록의 `!.agents/skills/verify/`·`!.agents/skills/verify/**` 두 줄이 빠지면 새로 받은 verify 스킬 파일이 추적되지 않는다; #214: upstream 변경 없음; #256(#255): 같은 목록의 `!.agents/skills/lado-workspace-runs/`·`!.agents/skills/lado-workspace-runs/**` 두 줄도 유지(빠지면 lado-workspace-runs 스킬 본문이 추적되지 않는다); #251: 자동 병합, `# Personal local overrides` 에 `.claude/settings.local.json` 한 줄을 더했다. upstream 이 더한 `scripts/check-doc-links.mjs` 는 무시된 경로만 건너뛰는데, 이 경로를 무시하던 `.claude` 폴더 안의 ignore 파일은 Orchestrator 가 worktree 마다 만드는 추적되지 않는 파일이라 CI 에서는 LADO 문서(HARNESS·PRD·TDD)의 8곳이 깨진 경로로 잡혔다. 다음 동기화도 이 줄을 유지한다 |
| `AGENTS.md` | #3, #128, #204, #226, #269 | 문서(포크 줄) | 수정(+104/-153) | merge(R7) | R7: upstream 쪽 + 포크 줄; 포크의 로그인 시 시작 쓰기 예외 줄 유지. #128(동기화 뒤): 'API contract changes' 의 함께 커밋 줄 아래 'LADO fork:' 한 줄(파트 워커는 생성 파일을 커밋하지 않고 통합 워커가 다시 만든다) — 다음 동기화도 포크 줄로 유지; #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅 |
| `CLAUDE.md` | #3, #204, #226 | 문서(포크 줄) | 수정(+2/-53) | merge(R7) | R7: upstream 쪽 + 포크 줄; 포크의 로그인 시 시작 쓰기 예외 줄 유지; #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽. 포크 예외 줄은 AGENTS.md 에만 둔다(이제 upstream 과 같다) |
| `CONTRIBUTING.md` | #223 | 문서(포크 줄) | 수정(+2/-5) | merge(R7) | R7: upstream 쪽 + 포크 줄. "Native CI coverage" 절 끝의 `LADO fork:` 문단 하나; #214: upstream 변경 없음; #251: 자동 병합 |
| `DESIGN.md` | #6, #8, #11, #13, #14, #31, #37, #38, #45, #72, #88, #183, #226, #269, #287 | 문서 | 수정(+65/-12) | merge(R7) | R7: upstream 쪽 + 포크 줄; 결정 기록 행은 양쪽 모두(포크 행 뒤 upstream 행); #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅 |
| `README.md` | #9 | 문서 | 수정(+3/-2) | merge(R7) | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 자동 병합 |
| `backend/.golangci.yml` | #226 | TDD §1.2 훅 | 수정(+143/-3) | 통합 | #214: 병합 뒤 보정. 린트 규칙은 upstream 그대로이고 `run.timeout` 만 5분에서 10분으로 늘렸다; #251: 자동 병합 |
| `backend/internal/adapters/agent/claudecode/auth_test.go` | #47 | 포크 기능(§1.2 밖) (테스트) | 그대로 | adapters | 자동 병합(포크 줄 + upstream 쪽); #214: upstream 변경 없음; #251: upstream 변경 없음 |
| `backend/internal/adapters/agent/claudecode/claudecode.go` | #47 | 포크 기능(§1.2 밖) | 수정(+74/-10) | adapters | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/adapters/agent/claudecode/hooks.go` | #14, #269 | TDD §1.2 훅 | 수정(+31/-1) | adapters | 자동 병합(포크 줄 + upstream 쪽); #214: upstream 변경 없음; #251: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정(3단계) |
| `backend/internal/adapters/agent/claudecode/install.go` | #47 | 포크 기능(§1.2 밖) | 그대로 | adapters | 포크 쪽 + 컴파일 수정(4단계); 포크의 `InvalidateBinaryResolution` 을 지움(upstream 이 같은 이름·같은 뜻의 메서드를 더함, 컴파일 중복); #214: upstream 변경 없음; #251: upstream 변경 없음 |
| `backend/internal/adapters/agent/claudecode/local_credential_test.go` | #131 | 포크 기능(§1.2 밖) (테스트) | 그대로 | 통합 | #214: upstream 변경 없음; #251: upstream 변경 없음 |
| `backend/internal/adapters/agent/claudecode/reviewer_policy.go` | #131, #144 | 포크 기능(§1.2 밖) | 수정(+29/-0) | 통합 | #214: upstream 변경 없음; #251: 자동 병합 |
| `backend/internal/adapters/agent/codex/codex.go` | #14, #47 | TDD §1.2 훅 | 그대로 | adapters | R4: upstream 쪽 + 포크 훅 재적용; launch·restore 모두 upstream `appendFastTierFlag`/`appendEndpointFlags` 뒤에 `appendLadoOverrides`; #214: 자동 병합; #251: upstream 변경 없음 |
| `backend/internal/adapters/agent/codex/codex_test.go` | #47 | 포크 기능(§1.2 밖) (테스트) | 그대로 | adapters | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: upstream 변경 없음 |
| `backend/internal/adapters/agent/codex/hooks.go` | #14 | TDD §1.2 훅 | 그대로 | adapters | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: upstream 변경 없음 |
| `backend/internal/adapters/agentaccount/claude.go` | #14 | TDD §1.2 훅 | 수정(+24/-7) | adapters | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/adapters/chatdriver/acp/client.go` | #215, #226, #233, #269 | TDD §1.2 훅 | 수정(+357/-8) | adapters | `RequestPermission` 에서 읽기 전용 정책·`PermissionPolicy` 뒤, 요청을 맡기기 전의 훅 호출 블록과 `policyPermissionResponse`(두 정책이 쓰던 응답 코드를 뽑음)·`approvalToolDetailNoted`; #214: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정; #232: upstream `5d9f2e5d09` 의 `mergePermissionToolCall` 과 그 호출을 미리 가져옴. 다음 동기화: upstream 쪽을 받고 훅 블록만 다시 넣는다("미리 가져온 upstream 커밋" 절, 105행); #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/adapters/chatdriver/acp/conversation.go` | #215, #269 | TDD §1.2 훅 | 수정(+239/-51) | adapters | 필드 `permissionHook` 과 `setPermissionHook`; #214: 자동 병합; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/adapters/chatdriver/acp/driver.go` | #215, #269 | TDD §1.2 훅 | 수정(+575/-67) | adapters | `Config.SessionPermissionHook`·`SessionPermissionHook`·`PermissionNote` 타입, `sessionPermissionHook(cfg)`(읽기 전용이면 nil), 대화를 만드는 세 곳(`openNewSession`·`Resume`·`resumeSession`)의 `conv.setPermissionHook(...)`. upstream 이 대화를 만드는 곳을 더하면 거기에도 넣는다; #214: 자동 병합; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/adapters/chatdriver/acp/driver_test.go` | #55 | 포크 기능(§1.2 밖) (테스트) | 수정(+1672/-84) | adapters | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/adapters/chatdriver/acp/fork.go` | #131, #159 | 포크 기능(§1.2 밖) | 수정(+2/-2) | 통합 | #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/adapters/chatdriver/acp/history.go` | #55 | TDD §1.2 훅 | 수정(+5/-3) | adapters | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/adapters/chatdriver/acp/permissions_test.go` | #233 | 포크 기능(§1.2 밖) (테스트) | 수정(+320/-0) | adapters | #232: upstream `5d9f2e5d09` 의 `newPermissionTestConversation`·`TestRequestPermissionMergesStoredToolCallForPolicy`·`TestRequestPermissionMergesStoredToolCallForInteractiveApproval` 과 import 를 미리 가져옴. 다음 동기화: upstream 쪽을 받으면 같아진다; #251: 미리 가져온 `5d9f2e5d09` 이 범위에 들어와 upstream 쪽을 받음(이제 upstream 과 같다) |
| `backend/internal/adapters/chatdriver/claudeacp/driver.go` | #37, #215 | TDD §1.2 훅 | 수정(+75/-12) | adapters | R4: upstream 쪽 + 포크 훅 재적용; upstream `claudeSessionMeta` 끝에서 `withLadoPlanWorkerTools(cfg, meta)`; lado_plan_worker.go 가 기존 `claudeCode.options` 에 도구 목록을 합치게 바꿈; #196: `New` 의 `acpdriver.Config` 에 `SessionPermissionHook: ladoRoutinePermissionHook`(본체 `lado_routine.go`). 빠져도 빌드되고 Claude 자동 허용만 조용히 꺼진다; #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/adapters/chatdriver/claudeacp/driver_test.go` | #45, #233 | 포크 기능(§1.2 밖) (테스트) | 수정(+59/-0) | adapters | R4: upstream 쪽 + 포크 훅 재적용; #214: 자동 병합; #232: upstream `5d9f2e5d09` 의 kind 없는 요청 거부 행을 미리 가져옴. 다음 동기화: upstream 쪽을 받으면 같아진다; #251: 자동 병합 |
| `backend/internal/adapters/chatdriver/codexappserver/conversation.go` | #47, #215 | 포크 기능(§1.2 밖) | 수정(+217/-49) | adapters | 자동 병합(포크 줄 + upstream 쪽); #196: 필드 `ladoRoutine`, `handleServerRequest` 가 승인을 맡기기 직전 `ladoRoutineCheck` 블록; #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/adapters/chatdriver/codexappserver/driver.go` | #14, #47, #215, #226 | TDD §1.2 훅 | 수정(+177/-46) | adapters | 자동 병합(포크 줄 + upstream 쪽); #196: 필드 `ladoRoutine`, `connectSession` 의 `newLadoRoutineCarrier`·`routine.observe`·`routine.wrap`·`conv.ladoRoutine.set`; #214: 충돌, upstream 쪽 + 포크 훅; #251: 자동 병합 |
| `backend/internal/adapters/chatdriver/persistenthost/command.go` | #259 | TDD §1.2 훅 | 그대로 | 통합 | #259(#248): `RunCommand` 의 `cfg.Env = os.Environ()` 바로 앞 `applyLadoLowPriority(ctx, cfg)` 한 줄(본체 `lado_low_priority.go`, `ladopriority.ApplyFromEnv` 를 불러 결과를 그 호스트의 `adapter.log` 에 남김). 빠져도 빌드는 되고 LADO 워커의 채팅 호스트만 조용히 보통 우선순위로 돈다. `TestMarkedHostLowersTheProviderAndLogsIt` 가 실패한다; #251: upstream 변경 없음 |
| `backend/internal/adapters/chatdriver/registry/registry.go` | #215 | TDD §1.2 훅 | 수정(+3/-0) | adapters | `codexappserver.New` 결과를 변수로 받아 `SetLadoRoutine(ladoroutine.ForLaunch)` 를 부른 뒤 등록. 빠져도 빌드되고 Codex 자동 허용만 조용히 꺼진다; #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/adapters/chatdriver/registry/registry_test.go` | #215 | TDD §1.2 훅 (테스트) | 수정(+6/-5) | adapters | `TestBuildWiresLadoRoutine`: 두 드라이버에 훅이 달렸는지 본다; #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/adapters/scm/gitlab/cache.go` | #78 | 포크 기능(§1.2 밖) | 그대로 | adapters | 포크 쪽 그대로(upstream 안 바꿈); #214: upstream 변경 없음; #251: upstream 변경 없음 |
| `backend/internal/adapters/scm/gitlab/observer_provider.go` | #52, #78, #80, #84, #226 | 포크 버그 수정·포크 기능(§1.2 밖) | 그대로 | adapters | 자동 병합(포크 줄 + upstream 쪽); #214: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정; #251: upstream 변경 없음 |
| `backend/internal/adapters/scm/gitlab/provider.go` | #80 | 포크 기능(§1.2 밖) | 그대로 | adapters | 포크 쪽 그대로(upstream 안 바꿈); #214: 자동 병합; #251: upstream 변경 없음 |
| `backend/internal/adapters/scm/multi/provider.go` | #52 | 포크 기능(§1.2 밖) | 그대로 | adapters | R4: upstream 쪽 + 포크 훅 재적용; #214: 자동 병합; #251: upstream 변경 없음 |
| `backend/internal/adapters/tracker/gitlab/tracker.go` | #80 | 포크 기능(§1.2 밖) | 그대로 | adapters | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: upstream 변경 없음 |
| backend/internal/adapters/workspace/botrepos/workspace_test.go | #223 | 포크 버그 수정 (테스트) | 수정(+89/-7) | adapters | `b42a38e0ad`(원본 PR 10737) 와 같은 내용이라 다음 동기화는 upstream 쪽을 받는다; #214: 이제 upstream 과 같다(훅 없음, 확인함); #251: upstream 이 봇과 함께 지웠다(R3) |
| `backend/internal/adapters/workspace/gitworktree/workspace.go` | #66, #81, #226, #269 | TDD §1.2 훅·포크 버그 수정 | 수정(+192/-94) | adapters | R4: upstream 쪽 + 포크 훅 재적용; StartRef → `ladoRequireGitLFS` → `addWorktree(RequireNewBranch)`; #60 `ladoReuseWorkspaceBranch`·#22 `ladoCopyWorkspaceAssets` 유지(upstream #8701 이 자산 복사를 지웠지만 포크 기능이라 남김); #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/attachmentstore/agent_text.go` | #226 | TDD §1.2 훅 | 수정(+98/-4) | 통합 | #214: 자동 병합. 긴 메시지를 세션 폴더 첨부로 쓸 때 `ignoreWorkspaceDir`(본문 `lado_ignore.go`)로 그 폴더를 git 에서 숨긴다. 빠지면 LADO 검증이 worktree_dirty 를 만든다; #251: upstream 의 `ignoreWorkspaceAttachments` 가 같은 폴더를 git 에서 숨겨 upstream 쪽을 받음(R7 대체, `lado_ignore.go` 지움, `lado_ignore_test.go` 는 회귀 확인으로 남김). 이제 upstream 과 같다 |
| `backend/internal/cli/agent_process.go` | #259 | TDD §1.2 훅 | 그대로 | 통합 | #259(#248): import `ladopriority` 와 supervise 명령에서 자식을 만들기 전 `if note := ladopriority.ApplyFromEnv(ctx); ladopriority.Failed(note) { ... }` 블록(실패만 stderr 에 `ao: <문구>`). 빠져도 빌드는 되고 터미널 LADO 워커만 조용히 보통 우선순위로 돈다. `TestAgentProcessSuperviseLowersALadoWorker`(`lado_agent_process_priority_unix_test.go`)가 실패한다; #251: upstream 변경 없음 |
| backend/internal/cli/bot_test.go | #223 | 포크 버그 수정 (테스트) | 수정(+50/-2) | api | `b42a38e0ad`(원본 PR 10737) 와 같은 내용이라 다음 동기화는 upstream 쪽을 받는다; #214: 이제 upstream 과 같다(훅 없음, 확인함); #251: upstream 이 봇과 함께 지웠다(R3) |
| `backend/internal/cli/client.go` | #58 | TDD §1.2 훅 | 수정(+80/-37) | api | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/cli/doctor.go` | #52, #226 | 포크 기능(§1.2 밖) | 수정(+23/-39) | api | 자동 병합(포크 줄 + upstream 쪽); #214: 충돌, upstream 쪽 + 포크 훅; #251: 자동 병합 |
| `backend/internal/cli/dto_drift_e2e_test.go` | #223 | 포크 버그 수정 (테스트) | 수정(+4/-0) | api | `b42a38e0ad`(원본 PR 10737) 와 같은 내용이라 다음 동기화는 upstream 쪽을 받는다; #214: 이제 upstream 과 같다(훅 없음, 확인함); #251: 자동 병합, 이제 upstream 과 같다 |
| `backend/internal/cli/hooks.go` | #37, #52, #266, #284 | TDD §1.2 훅 | 수정(+79/-52) | api | R4: upstream 쪽 + 포크 훅 재적용; 계획 워커·push 가드 블록을 upstream `emitArtifactNudge`·`emitComputerUsePermissionNotice` 앞에; #214: 자동 병합; #251: 자동 병합; #284(#282): `runHook` 의 `holdLadoHookOutput` 두 줄(`emitLadoCompactRecheck` 뒤)과 LADO 블록 뒤 `answerLadoSendGate` 블록(`emitArtifactNudge` 앞). 빠져도 빌드되고 전송·환불이 묻지 않고 실행된다. `TestLadoSendGateReplay` 가 훅 전체 경로를 본다 |
| `backend/internal/cli/hooks_test.go` | #131, #144 | 포크 기능(§1.2 밖) (테스트) | 수정(+73/-0) | 통합 | #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/cli/message_files.go` | #269 | 포크 버그 수정 | 추가(+144/-0) | 통합 | #251: upstream 이 이번 범위에서 더한 `ao send/spawn --attach`(#13306)의 `filepath.Clean(path) != EvalSymlinks(path)` 거절 7줄을 지웠다. symlink 인 상위 폴더(macOS `/var`), Windows 의 8.3 짧은 이름(`RUNNER~1`)·대소문자 정규화 때문에 보통 파일도 `symlinks are not supported` 로 거절돼, 포크 PR 에서만 도는 `CI / cli-e2e / native (windows-latest)` 의 `TestCloudSendFiles`·`TestSendFilesRefusesUnsupportedAndInvalidFiles` 가 실패했다. upstream main 의 `c4943c0706`(#13472)과 같은 변경이다. 다음 동기화: upstream 쪽을 받으면 포크 차이가 없어진다 |
| `backend/internal/cli/orchestrator_shell_test.go` | #269 | TDD §1.2 훅 (테스트) | 추가(+111/-0) | 통합 | #251: 병합 때 보정: 오케스트레이터 셸 명령 목록에 `lado` 를 넣음(upstream 새 시험) |
| `backend/internal/cli/project.go` | #131, #226 | 포크 기능(§1.2 밖) | 수정(+25/-28) | 통합 | #214: 충돌, upstream 쪽 + 포크 훅; #251: 자동 병합 |
| `backend/internal/cli/report.go` | #205, #226, #269 | TDD §1.2 훅 | 수정(+33/-14) | 통합 | 다음 동기화: `--question` 플래그(`StringArrayVar`)·`reportOptions.questions`·`reportAPIRequest.Questions`, 세션 검사 앞의 `validateReportQuestions(selected, o.questions)` 한 줄(본문 `cli/report_lado_question.go`), 요청의 `Questions: o.questions`이 남았는지 90행으로 본다; #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/cli/review.go` | #52 | 포크 기능(§1.2 밖) | 수정(+74/-7) | api | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/cli/root.go` | #37, #52, #226 | TDD §1.2 훅 | 수정(+14/-7) | api | R4: upstream 쪽 + 포크 훅 재적용; `DoctorGitLabHostRESTBase` 와 upstream 새 필드; 명령 목록은 upstream 것 + `newLadoCommand`(upstream 이 cue 명령을 지움); #214: 충돌, upstream 쪽 + 포크 훅; #251: 자동 병합 |
| `backend/internal/cli/serve.go` | #223 | 포크 버그 수정 | 그대로 | api | `b42a38e0ad`(원본 PR 10737) 와 같은 내용이라 다음 동기화는 upstream 쪽을 받는다. `telemetryOptedOut` 하나다: 데이터 폴더가 없으면 거부 안 함, 읽을 수 없으면 거부함; #214: 이제 upstream 과 같다(훅 없음, 확인함); #251: upstream 변경 없음, 이제 upstream 과 같다 |
| `backend/internal/cli/start.go` | #2 | 배포 기본값 | 수정(+16/-7) | api | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/daemon/automation_wiring.go` | #131, #160 | 포크 기능(§1.2 밖) | 수정(+2/-5) | 통합 | #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/daemon/connectors_wiring.go` | #260 | 포크 기능(§1.2 밖) | 그대로 | 통합 | #260(#253): `wireConnectors` 끝의 `wireLadoConnectorSessionKind(svc, store)` 한 줄과 그 함수(세션 종류를 읽지 못하면 닫힌다). 빠지면 오케스트레이터만 받는 커넥터가 어느 세션에도 가지 않는다; 다음 동기화: upstream 쪽 + 포크 훅; #251: upstream 변경 없음 |
| `backend/internal/daemon/connectors_wiring_test.go` | #260, #269 | 포크 기능(§1.2 밖) (테스트) | 그대로 | 통합 | #260(#253): `TestWireConnectorsGivesOrchestratorConnectorsOnlyToOrchestrators`; #251: upstream 변경 없음, 병합 뒤 보정(3단계) |
| `backend/internal/daemon/daemon.go` | #5, #6, #8, #11, #13, #14, #31, #37, #45, #47, #56, #58, #77, #80, #88, #94, #98, #108, #112, #117, #182, #197, #199, #204, #205, #207, #210, #215, #226, #228, #238, #240, #244, #254, #259, #260, #266, #269, #274, #284, #287 | TDD §1.2 훅·포크 버그 수정 | 수정(+302/-69) | api | R4: upstream 쪽 + 포크 훅 재적용; `wireLado` 는 switcher/accounts 앞, `wireLadoWork` 는 projectSvc·WarmCanonicalRepos 뒤; LADO API deps 더하고 Cues 뺌; LADO 대기를 upstream 의 새 채팅 정지 앞에; `deviceClaudeFolder()`; #192: `reportsvc.Deps` 의 `CheckNote: ladoAsk.CheckReport` 한 줄(`wireLadoAsk` 가 `reportsvc.New` 앞에 있어야 컴파일된다); #189: `wireLadoGate(...)` 호출에 `cfg.DataDir` 인자, `ladoWatchDone` 뒤 `ladoBrowserDone := startLadoBrowser(ctx, cfg, store, log)` 시작 줄과 `<-ladoWatchDone` 뒤 `<-ladoBrowserDone` 대기 줄(각각 `LADO fork:` 주석 한 줄, 시작 줄이 빠져도 빌드는 되고 스킬 쓰기와 브라우저 폴더 정리만 조용히 멈춘다); #196: `wireLadoRoutine`(드라이버 만들기 전)·`wireLadoRoutineSettings`(startSession 뒤)·`startLadoRoutinePrune`·`<-ladoRoutineDone`·`LadoRoutine: store`·`setLadoRoutineBoundPort`(본체 `lado_routine_wiring.go`); #214: 충돌, upstream 쪽 + 포크 훅. upstream Claude in Chrome 재시작 루프를 LADO 설정으로 막음, `ClaimCreatedPRs` 의 LADO 판정 연결. 배선 줄은 `TestDaemonKeepsLadoSyncWiring` 이 본다; #244(#224): newDaemonLogger 의 `ladoDaemonLogWriter(os.Stderr)`·`attachFile(rotating)` 두 줄(본체 `lado_stderr_log.go`, `AO_LADO_STDERR_LOG=crash` 이면 파일을 붙인 뒤 slog 를 stderr 에 쓰지 않음)과 `autoreview.New` 의 첫 인자 `ladoLiveSessions(store)`. 빠지면 `TestLadoLiveSessionsWiring` 이 실패한다; #259(#248): `wireLadoRoutineSettings` 뒤 `wireLadoLowPriority(wiredSessMgr, store, log)` 한 줄(본체 `lado_low_priority_wiring.go`, 데몬 환경의 `AO_LADO_LOW_PRIORITY` 를 지우고 세션 매니저·리뷰어에 설정을 잇는다). 빠지면 `TestDaemonWiresTheLadoWorkerPriority` 가 실패한다; #260(#253): `wireConnectors` 뒤 `connectorSvc.SetLadoRecorder(store.RecordLadoConnectorChange)` 한 줄(빠지면 접근 설정 변경·슬랙 전송 승인이 모두 LADO_CONNECTOR_NO_RECORDER 로 거절된다); #251: 충돌, upstream 쪽 + 포크 훅; #274(#267): `sessionSvc.SetLadoMergeVerdicts`·`lcStack.LCM.SetLadoMergeVerdicts` 두 줄(`ladomergeverdict.New(store, ladoDBChanges)` 뒤), `newLadoMergeNotices`·`cdcPipe.Broadcaster.Subscribe(ladoMergeNotices.Observe)`·`Start(ctx)` 와 종료 때 `unsubscribeLadoMergeNotices()`·`<-ladoMergeNoticesDone`(본체 `lado_merge_verdict_wiring.go`). 빠져도 빌드는 되고 병합할 수 없는 LADO 세션이 다시 병합 가능으로 보이거나 알림을 받는다. `TestDaemonKeepsLadoSyncWiring` 이 세 줄을 본다; #284(#282): APIDeps 의 `LadoSendPermits: wireLadoSendPermits(store, sessMgr, log)` 한 줄(본체 `lado_send_permit_wiring.go`). 빠지면 라우트가 501 이고 게이트가 final 을 모두 막는다; #287(#280): APIDeps 의 `LadoTurns: wireLadoMyTurn(store, ladoTasks, ladoAsk, ladoDBChanges, ladoMergeVerdicts, log)`·`LadoDecisionMetrics: wireLadoDecisionMetrics(store)` 두 줄(본체 `lado_my_turn_wiring.go`·`lado_decision_metrics_wiring.go`). 빠져도 빌드는 되고 `/api/v1/lado/my-turn`·`decision-metrics` 가 501, 작업 카드의 차례가 비고 사이드바 건수가 0 으로 보인다 |
| `backend/internal/daemon/lifecycle_wiring.go` | #5, #8, #13, #14, #52, #67, #244, #269 | 포크 버그 수정·TDD §1.2 훅 | 수정(+118/-33) | api | R4: upstream 쪽 + 포크 훅 재적용; 인터페이스에 upstream `PersistChatEffort` + LADO setter; #214: 자동 병합; #244(#224): `reaper.New`(둘째 인자)·`activityobserver.New`·`NewNativeSessionObserver`·`artifactsobserver.New`(첫 인자)가 `ladoLiveSessions(...)` 를 받는다(`TestLadoLiveSessionsWiring`); #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/daemon/scm_wiring.go` | #6, #57, #80, #226, #269 | TDD §1.2 훅 | 수정(+37/-3) | api | R4: upstream 쪽 + 포크 훅 재적용; upstream `scmObserverConfig`·reviewRefresher.Bind + 포크 `SetReviewThreadReader`; #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/daemon/tracker_wiring.go` | #6, #80 | TDD §1.2 훅 | 그대로 | api | 자동 병합(포크 줄 + upstream 쪽); #214: upstream 변경 없음; #251: upstream 변경 없음 |
| `backend/internal/domain/conversation.go` | #68 | 포크 버그 수정 | 수정(+89/-5) | api | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/domain/pr.go` | #78 | 포크 기능(§1.2 밖) | 수정(+10/-6) | api | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/domain/projectconfig.go` | #81, #226 | 포크 기능(§1.2 밖) | 수정(+5/-6) | api | R4: upstream 쪽 + 포크 훅 재적용; `WorkspaceAssets` + upstream `BrowserTemporary`·`Attribution`; #214: 충돌, upstream 쪽 + 포크 훅; #251: 자동 병합 |
| `backend/internal/domain/repository_identity.go` | #52 | 포크 기능(§1.2 밖) | 그대로 | api | R4: upstream 쪽 + 포크 훅 재적용; 포크의 SSH 포트 sameHost 유지, `errors.Errorf` 로; #214: upstream 변경 없음; #251: upstream 변경 없음 |
| `backend/internal/domain/session.go` | #68, #111, #244, #274 | 포크 버그 수정 | 수정(+51/-27) | api | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #244(#224): `SessionRecord.PromptsOmitted`(`json:"-"`): 목록이 끝난 세션의 본문을 비웠다는 표시; #251: 자동 병합; #274(#267): `Session.LadoMerge`(`json:"ladoMerge,omitempty"`)와 `displayStatus` enum 의 `Merge on hold`(본체 `lado_merge_verdict.go`) |
| `backend/internal/domain/usage.go` | #244 | 포크 버그 수정 | 수정(+1/-0) | 통합 | #244(#224): `UsageMissingSourceGiveUpFailures`(5)·`UsageSourceGaveUp`: 계속 없는 사용량 원본을 포기한 상태(`artifact_missing`·`next_retry_at` 없음·`failure_count>=5`); #251: 자동 병합 |
| `backend/internal/httpd/api.go` | #5, #6, #8, #11, #13, #14, #31, #45, #47, #55, #56, #58, #88, #94, #98, #108, #112, #182, #197, #199, #215, #226, #238, #240, #260, #269, #284, #287 | TDD §1.2 훅 | 수정(+95/-23) | api | R4: upstream 쪽 + 포크 훅 재적용; upstream deps + LADO deps, lado·projectMemos 컨트롤러 등록, clear 경로 시간 제한 유지; #196: `APIDeps.LadoRoutine`, `ladoRoutine` 필드·생성·`Register`; #214: 충돌, upstream 쪽 + 포크 훅; #260(#253): `ladoConnects` 컨트롤러 필드·생성·`Register` 한 줄과 `ladoConnectorService` 형 단언(빠지면 `/api/v1/lado/connectors/*` 가 404); #251: 충돌, upstream 쪽 + 포크 훅; #284(#282): `APIDeps.LadoSendPermits`, `ladoSendPerms` 필드·생성·`Register`; #287(#280): `APIDeps.LadoTurns`·`LadoDecisionMetrics` 두 필드와 `LadoController` 리터럴의 `Turns: deps.LadoTurns, DecisionMetrics: deps.LadoDecisionMetrics` |
| `backend/internal/httpd/apispec/openapi.yaml` | #5, #6, #8, #11, #13, #14, #31, #37, #38, #43, #45, #47, #52, #55, #56, #57, #58, #62, #63, #70, #76, #77, #78, #81, #86, #88, #93, #94, #98, #108, #111, #112, #117, #205, #226, #269 | 포크 기능(§1.2 밖)·포크 버그 수정 | 수정(+3690/-2197) | merge(R2 재생성) | R2: upstream 쪽 받고 `npm run sqlc`·`npm run api` 로 다시 만듦; #214: 다시 생성; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/httpd/apispec/specgen/build.go` | #5, #31, #45, #52, #55 | TDD §1.2 훅 | 수정(+437/-119) | api | R4: upstream 쪽 + 포크 훅 재적용; #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/httpd/controllers/connectors.go` | #260 | 포크 기능(§1.2 밖) | 수정(+1/-1) | 통합 | #260(#253): `Create` 의 `in.Receivers = connectors.ReceiversOrchestrator`, `connectorInput` 의 `App`, `connectorResponse` 의 `Lado`, 로그인 시작의 `ladoCallbackURL`; 다음 동기화: upstream 쪽 + 포크 훅; #251: 자동 병합 |
| `backend/internal/httpd/controllers/connectors_test.go` | #260 | 포크 기능(§1.2 밖) (테스트) | 그대로 | 통합 | #260(#253): `TestHTTPCreateSavesAConnectorForTheOrchestratorOnly`; #251: upstream 변경 없음 |
| `backend/internal/httpd/controllers/conversations.go` | #45, #55, #112, #269 | TDD §1.2 훅 | 수정(+234/-15) | api | R4: upstream 쪽 + 포크 훅 재적용; clear 경로·`clearContext`·`clearMemoPayload` + upstream prewarm·permission-modes 경로; #214: 자동 병합; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/httpd/controllers/dto.go` | #45, #55, #205, #226, #260, #269 | TDD §1.2 훅 | 수정(+443/-171) | api | 자동 병합(포크 줄 + upstream 쪽); #214: 충돌, upstream 쪽 + 포크 훅; #260(#253): `ConnectorRequest.App`·`ConnectorResponse.Lado` 두 필드(`omitempty`); #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/httpd/controllers/projects.go` | #131, #146 | 포크 기능(§1.2 밖) | 그대로 | 통합 | #214: 자동 병합; #251: upstream 변경 없음 |
| `backend/internal/httpd/controllers/prs.go` | #31, #78, #175 | TDD §1.2 훅 | 수정(+2/-1) | api | R4: upstream 쪽 + 포크 훅 재적용; #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/httpd/controllers/reports.go` | #205, #226, #269 | TDD §1.2 훅 | 수정(+17/-9) | 통합 | 다음 동기화: `create` 의 `CreateInput` 에 `Questions: req.Questions` 한 줄이 남았는지 90행으로 본다; #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/httpd/controllers/reviews.go` | #52 | 포크 기능(§1.2 밖) | 그대로 | api | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: upstream 변경 없음 |
| `backend/internal/httpd/controllers/sessions.go` | #244, #252, #269 | 포크 버그 수정 | 수정(+271/-23) | 통합 | #244(#224): 목록 응답의 `withOmittedPrompts`: 본문을 비운 끝난 세션 중 latestMessage 가 빈 행만 `SessionLatestUserPrompts` 묶음 조회로 채운다. upstream 이 목록 조립을 바꾸면 그 호출 한 줄을 응답 직전에 다시 넣는다. #252(#246): `latestMessageLine` 의 본문은 `ladoLatestMessageLine(text)` 를 부르는 한 줄이다(규칙은 LADO 전용 `lado_latest_message.go`). upstream 이 이 함수를 고치면 upstream 쪽 규칙을 `lado_latest_message_test.go` 의 `oldLatestMessageLine` 에 옮기고, 같은 값을 내도록 `ladoLatestMessageLine` 을 맞춘 뒤 그 한 줄을 다시 넣는다; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/httpd/controllers/sessions_latest_message_test.go` | #244 | 포크 버그 수정 (테스트) | 그대로 | 통합 | #244(#224): `TestWithOmittedPromptsFillsOnlyEmptyOmittedRows`·`TestListedTerminatedSessionLatestMessageMatchesSingleRead` 를 더함. upstream 쪽을 받고 두 테스트를 다시 붙인다; #251: upstream 변경 없음 |
| `backend/internal/httpd/lan_listener.go` | #5, #269 | TDD §1.2 훅 | 수정(+17/-2) | api | R4: upstream 쪽 + 포크 훅 재적용; upstream 경로 + `/api/v1/lado`; #214: 자동 병합; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/httpd/router.go` | #143, #269 | TDD §1.2 훅 | 수정(+61/-13) | 통합 | 다음 동기화: `r.Use(caller.Middleware)` 바로 뒤 `r.Use(ladoDesktopMiddleware(deps.LadoPresence))` 한 줄(본문 `httpd/lado_desktop_middleware.go`)이 남았는지 80행으로 본다; #214: 자동 병합; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/lifecycle/manager.go` | #74, #254, #274 | 포크 버그 수정 | 수정(+131/-45) | adapters | R4: upstream 쪽 + 포크 훅 재적용; upstream 조건 + `\|\| isChatReleaseEvent(event)`; #214: 자동 병합; #251: 자동 병합; #274(#267): `Manager` 의 `ladoMerge ladoMergeState` 필드 한 줄(본체 `lado_merge_verdict.go`) |
| `backend/internal/lifecycle/manager_test.go` | #74, #90, #226 | 포크 버그 수정 (테스트) | 수정(+527/-20) | adapters | 자동 병합(포크 줄 + upstream 쪽); #214: 충돌, upstream 쪽 + 포크 훅; #251: 자동 병합 |
| `backend/internal/lifecycle/reactions.go` | #67, #86, #90, #207, #226, #269, #274 | 포크 버그 수정 | 수정(+45/-10) | adapters | R4: upstream 쪽 + 포크 훅 재적용; #89 묶음 전송·`reviewThreadResolveInstructions` 유지, 문구는 upstream "Orchestrator"; 묶음이 upstream 의 보낼 때 다시 확인(threadID)에 안 맞음; #192: `reviewThreadResolveInstructions` 의 resolve-comments 실패 안내는 `ao report --stuck`; #214: 충돌, upstream 쪽 + 포크 훅. `canAutoArchiveOnPRMerge` 의 `domain.IsLadoWorkerClientRequestID` 제외, 묶음 항목의 답글 필터·상한·해결 안내; #251: 충돌, upstream 쪽 + 포크 훅; #274(#267): `ApplySCMObservation` 의 `m.ladoMerge.mu` 잠금 두 줄과 `ready = m.ladoMergeAllows(ctx, id, ready)` 한 줄. 빠지면 `ready_to_merge` 알림이 LADO 판정 없이 PR 사실만 따른다(`TestReadyToMergeFollowsLadoVerdict`) |
| `backend/internal/lifecycle/toolflight_test.go` | #74 | 포크 버그 수정 (테스트) | 그대로 | adapters | R4: upstream 쪽 + 포크 훅 재적용; #214: upstream 변경 없음; #251: upstream 변경 없음 |
| `backend/internal/mcpserver/connectors.go` | #260 | 포크 기능(§1.2 밖) | 수정(+2/-2) | 통합 | #260(#253): `connector_list` 행의 `receivers`(`connectorReceivers`)와 `connector_propose` 설명·승인 뒤 `next` 문구(오케스트레이터 세션만 받는다); 다음 동기화: upstream 쪽 + 포크 훅; #251: 자동 병합 |
| `backend/internal/mcpserver/connectors_test.go` | #260 | 포크 기능(§1.2 밖) (테스트) | 그대로 | 통합 | #260(#253): `receivers` 와 앱 client id 가 새지 않는지; #251: upstream 변경 없음 |
| `backend/internal/mcpserver/relay_test.go` | #269 | TDD §1.2 훅 (테스트) | 수정(+598/-0) | 통합 | #251: 병합 뒤 보정(5단계): `TestLadoRefusalsMatchOverHTTPAndStdio` 를 더함(MCP HTTP #12048 이 stdio 와 같은 LADO 거절 코드를 돌려준다) |
| `backend/internal/observe/scm/observer.go` | #57, #84, #226, #269 | 포크 버그 수정·포크 기능(§1.2 밖) | 수정(+120/-78) | adapters | R4: upstream 쪽 + 포크 훅 재적용; `discoverSubjects` 다시 씀: #53 retained 세션 + upstream bot 세션 분기; 증분 탐색은 upstream 쪽(포크 #83 `gitlabCIPending` 을 upstream 의 비-GitHub 상시 max-age backstop 이 대체); #214: 충돌, upstream 쪽 + 포크 훅. 자동 보관 폴링 범위를 `archivesOnPRMerge`(본문 `lado_archive.go`)로 정한다; #251: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정(4단계) |
| `backend/internal/observe/scm/observer_test.go` | #84 | 포크 버그 수정 (테스트) | 수정(+164/-2) | adapters | R4: upstream 쪽 + 포크 훅 재적용; #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/observe/sentryobs/errorcodes_test.go` | #131 | 포크 기능(§1.2 밖) (테스트) | 그대로 | 통합 | #214: 자동 병합; #251: upstream 변경 없음 |
| `backend/internal/observe/sentryobs/sentryobs.go` | #131 | 포크 기능(§1.2 밖) | 수정(+12/-7) | 통합 | #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/observe/usage/coordinator.go` | #244 | 포크 버그 수정 | 수정(+74/-11) | 통합 | #244(#224): 결과 처리에서 `MissingRetry` 는 debug, `GaveUp` 은 한 번 warn(본체 `lado_missing_source.go`); #251: 자동 병합 |
| `backend/internal/observe/usage/ingestor.go` | #244 | 포크 버그 수정 | 수정(+27/-2) | 통합 | #244(#224): `ingestorStore.MarkUsageSourceGivenUp`, `IngestResult.MissingRetry`·`GaveUp`, `artifact_missing` 재시도 두 곳이 `ladoMissingSource` 를 부른다; #251: 자동 병합 |
| `backend/internal/observe/usage/sqlite_source.go` | #244 | 포크 버그 수정 | 수정(+27/-7) | 통합 | #244(#224): `artifact_missing` 재시도 두 곳이 `ladoMissingSource` 를 부른다; #251: 자동 병합 |
| `backend/internal/ports/chat.go` | #14, #55, #58 | TDD §1.2 훅 | 수정(+221/-16) | session | R4: upstream 쪽 + 포크 훅 재적용; #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/ports/outbound.go` | #66, #81 | TDD §1.2 훅·포크 버그 수정 | 수정(+20/-48) | session | R4: upstream 쪽 + 포크 훅 재적용; #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/ports/scm_observations.go` | #78 | 포크 기능(§1.2 밖) | 수정(+3/-0) | session | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/ports/session.go` | #66, #226 | 포크 버그 수정 | 수정(+52/-9) | session | R4: upstream 쪽 + 포크 훅 재적용; #214: 충돌, upstream 쪽 + 포크 훅; #251: 자동 병합 |
| `backend/internal/review/launcher.go` | #31, #47 | TDD §1.2 훅 | 수정(+121/-42) | api | R4: upstream 쪽 + 포크 훅 재적용; upstream 문구 + `ladoSystemText`; `endpointEnv` + `prepareIdleInvocation`; #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/review/prompt.go` | #52 | 포크 기능(§1.2 밖) | 수정(+35/-10) | api | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/review/workspace_checkout.go` | #226 | TDD §1.2 훅 | 그대로 | 통합 | #214: 자동 병합. 리뷰 대상 저장소 비교 두 곳을 `domain.LadoSameRemoteHost` 로 한다(SSH 포트가 붙은 자체 GitLab origin). 빠지면 그런 저장소의 리뷰가 REVIEW_INVALID 로 막힌다; #251: upstream 변경 없음 |
| `backend/internal/service/agentaccounts/handoff_target_test.go` | #228, #269 | 포크 기능(§1.2 밖) (테스트) | 수정(+41/-0) | 통합 | 다음 동기화: 끝의 `TestLaunchTargetPicksMostRoomBesideTheDefault`(#161) 가 남았는지 104행으로 본다. 위 upstream 테스트는 고치지 않았다; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/service/agentaccounts/service.go` | #228, #269 | 포크 기능(§1.2 밖) | 수정(+434/-138) | 통합 | 다음 동기화: `HandoffTarget` 의 후보 읽기·고르기를 뺀 `handoffRoom`·`mostRoom` 과, 그 둘을 함께 쓰는 `LaunchTarget`(#161, 한도 때 LADO 새 워커의 시작 계정)이 남았는지 104행으로 본다. upstream 이 `HandoffTarget` 의 고르기를 바꾸면 그 변경을 `handoffRoom`·`mostRoom` 에 옮겨 두 함수가 같은 규칙으로 고르게 한다; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/service/automation/scheduler.go` | #131, #160, #165, #226 | 포크 기능(§1.2 밖) | 수정(+2/-2) | 통합 | #214: 충돌, upstream 쪽 + 포크 훅; #251: 자동 병합 |
| `backend/internal/service/automation/service.go` | #131, #160 | 포크 기능(§1.2 밖) | 수정(+4/-1) | 통합 | #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/service/chat/continuation.go` | #131, #226 | TDD §1.2 훅 | 수정(+17/-1) | 통합 | #214: 자동 병합. 답하지 못한 채 비운 메시지를 잇는 길의 `/clear` 훅(본문 `lado_clear_unanswered.go`); #251: 자동 병합 |
| `backend/internal/service/chat/controller.go` | #55, #74, #226, #269 | 포크 버그 수정·TDD §1.2 훅 | 수정(+771/-90) | session | R4: upstream 쪽 + 포크 훅 재적용; 메모 필드·`dispatchFenced` 유지, `withProjectMemo` 는 upstream 발췌 전달 뒤; `keepQueuedThroughHandoff` 받음; #214: 충돌, upstream 쪽 + 포크 훅. fresh session 조건 `freshSessionEnabled && !onClear`(포크 `/clear` 유지), `withProjectMemo` 의 batched 인자; #251: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정(7단계) |
| `backend/internal/service/chat/controller_test.go` | #74, #226, #269 | 포크 버그 수정 (테스트) | 수정(+400/-5) | session | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합, 병합 뒤 보정; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/service/chat/export_test.go` | #55 | 포크 기능(§1.2 밖) (테스트) | 수정(+41/-0) | session | R4: upstream 쪽 + 포크 훅 재적용; #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/service/chat/goal.go` | #269 | TDD §1.2 훅 | 추가(+130/-0) | 통합 | #251: 병합 뒤 보정(5단계): 목표 설정·재개 앞 `authorizeLadoGoal`(#143). 빠지면 Codex 목표(#11232)가 게이트를 건너뛴다 |
| `backend/internal/service/chat/hibernate.go` | #55 | TDD §1.2 훅 | 수정(+283/-64) | session | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/service/chat/history.go` | #55, #68, #143, #226 | 포크 버그 수정·TDD §1.2 훅 | 수정(+17/-6) | session | R4: upstream 쪽 + 포크 훅 재적용; 세 곳에서 `replacement.memo = source.memo`; 포크 #68 `ActivatedChatBranch` 유지(upstream AgentSessionID 수정과 같은 뜻); #143 `EditMessage` 첫 줄 `s.authorizeLadoMessage(ctx, id, msg)`(80행); #214: 충돌, upstream 쪽 + 포크 훅; #251: 자동 병합 |
| `backend/internal/service/chat/provider_switch.go` | #131, #226 | 포크 기능(§1.2 밖) | 수정(+158/-14) | 통합 | #214: 충돌, upstream 쪽 + 포크 훅; #251: 자동 병합 |
| `backend/internal/service/chat/queue.go` | #143 | TDD §1.2 훅 | 수정(+3/-4) | 통합 | 다음 동기화: `EditQueuedTurn` 첫 줄 `s.authorizeLadoMessage(ctx, id, ports.ChatUserMessage{Origin: domain.MessageOriginHuman})` 이 남았는지 80행으로 본다; #214: upstream 변경 없음; #251: 자동 병합 |
| `backend/internal/service/chat/render_test.go` | #226 | 포크 버그 수정 (테스트) | 그대로 | 통합 | #214: 병합 뒤 보정. `TestPublishRenderStopsWaitingForAMeasureAtTheTimeout` 의 기준 시각을 publish 앞이 아니라 측정이 시작된 순간으로 옮겼다(느린 race 러너에서 publish 만 3초 걸려 실패함). upstream 이 고치면 upstream 쪽을 받는다; #251: upstream 변경 없음 |
| `backend/internal/service/chat/service.go` | #5, #13, #37, #55, #58, #171, #143, #206, #226, #269 | TDD §1.2 훅 | 수정(+696/-186) | session | R4: upstream 쪽 + 포크 훅 재적용; workGate·메모 필드 + upstream 필드; `startLocked` 의 `ladoStartsReadOnly`(#171: 시작 env 의 읽기 전용 표시도 보는 닫힌 판정, 79행); #58 relay 이름은 upstream `SenderName` 으로(`firstNonEmpty`); #143 `Resolve`·`ResolveInput` 첫 줄 `s.authorizeLadoAnswer(ctx, id)`(80행); #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/service/chat/steer.go` | #5, #55, #269 | TDD §1.2 훅 | 수정(+225/-19) | session | 자동 병합 + 컴파일 수정(4단계); `sendLocked(..., nil, nil)`; #214: 자동 병합; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/service/chat/switch_and_continue.go` | #269 | TDD §1.2 훅 | 추가(+767/-0) | 통합 | #251: 병합 뒤 보정(5단계): 이어 가기 메시지 앞 `authorizeLadoMessage`(#143)와 `authorizeLadoSameAgentSwitch`(#138). 빠지면 턴 중 모델 바꾸고 이어 가기(#11994)가 게이트를 건너뛴다 |
| `backend/internal/service/connectors/oauth.go` | #260 | 포크 기능(§1.2 밖) | 그대로 | 통합 | #260(#253): 콜백 비교의 `s.redirectFor(&rec)`, 로그아웃의 `Lado.signedOut()`, `s.ladoSignIn(cfg, rec)`, `s.oauthClient()`. 본문은 `lado_slack_oauth.go`; 다음 동기화: upstream 쪽 + 포크 훅; #251: upstream 변경 없음 |
| `backend/internal/service/connectors/probe.go` | #260 | 포크 기능(§1.2 밖) | 그대로 | 통합 | #260(#253): `s.ladoProbed(ctx, &rec, err == nil)`·`s.ladoProbeListed(rec, listed)` 두 줄(신원 확인·막힌 도구 기록); 다음 동기화: upstream 쪽 + 포크 훅; #251: upstream 변경 없음 |
| `backend/internal/service/connectors/proposals.go` | #260 | 포크 기능(§1.2 밖) | 그대로 | 통합 | #260(#253): 제안 승인의 `Receivers: ReceiversOrchestrator` 한 줄; 다음 동기화: upstream 쪽 + 포크 훅; #251: upstream 변경 없음 |
| `backend/internal/service/connectors/proxy.go` | #260 | 포크 기능(§1.2 밖) | 수정(+12/-1) | 통합 | #260(#253): `ForSession` 의 `ladoIsOrchestrator`·`ladoReceives`, `admit` 의 `ladoAdmits`, `ServeProxy` 의 `ladoSlackRelay`·`ladoAnswers` 네 줄. 슬랙 정책·초안은 `lado_slack_policy.go`·`lado_slack_drafts.go`; 다음 동기화: upstream 쪽 + 포크 훅. 빠지면 `TestAnOrchestratorConnectorReachesOnlyOrchestrators`·`TestSlackRefusesWhatThePolicyDoesNotPassWithoutReachingSlack` 가 실패한다; #251: 자동 병합 |
| `backend/internal/service/connectors/service.go` | #260 | 포크 기능(§1.2 밖) | 그대로 | 통합 | #260(#253): `Service` 의 `ladoState` 묶음과 `s.ladoInit()`, `public(s.view())`, `Create`·`Update` 의 `ladoCreate`·`ladoUpdate`; 다음 동기화: upstream 쪽 + 포크 훅; #251: upstream 변경 없음 |
| `backend/internal/service/connectors/sources.go` | #260 | 포크 기능(§1.2 밖) | 수정(+65/-0) | 통합 | #260(#253): `Import` 의 `in.Receivers = ReceiversOrchestrator` 한 줄; 다음 동기화: upstream 쪽 + 포크 훅; #251: 자동 병합 |
| `backend/internal/service/connectors/store.go` | #260 | 포크 기능(§1.2 밖) | 그대로 | 통합 | #260(#253): `record.Lado *ladoRecord` 한 필드(`omitempty`, 옛 파일은 모든 세션), `public(v ladoView)` 의 `Lado`, `sameTarget` 의 `sameLadoApp`; 다음 동기화: upstream 쪽 + 포크 훅; #251: upstream 변경 없음 |
| `backend/internal/service/connectors/types.go` | #260 | 포크 기능(§1.2 밖) | 그대로 | 통합 | #260(#253): `Connector.Lado`, `Input.Receivers`·`Input.App` 필드; 다음 동기화: upstream 쪽 + 포크 훅; #251: upstream 변경 없음 |
| `backend/internal/service/importer/importer.go` | #81 | 포크 기능(§1.2 밖) | 그대로 | adapters | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: upstream 변경 없음 |
| `backend/internal/service/pr/action_service.go` | #31, #78, #175, #226, #269 | TDD §1.2 훅 | 수정(+202/-21) | adapters | R4: upstream 쪽 + 포크 훅 재적용; MergeQueue 확인 → `ladoMerge.authorizeFresh` → `noChecksSettled` → `mergeBlockersWith(fresh, review, noChecks)`; #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/service/pr/errors.go` | #78 | 포크 기능(§1.2 밖) | 그대로 | adapters | R4: upstream 쪽 + 포크 훅 재적용; #214: upstream 변경 없음; #251: upstream 변경 없음 |
| `backend/internal/service/project/clone.go` | #6 | TDD §1.2 훅 | 수정(+130/-1) | adapters | R4: upstream 쪽 + 포크 훅 재적용; upstream 재시도 루프 + `in.GitConfig` 의 `--config` 쌍; #214: upstream 변경 없음; #251: 자동 병합 |
| `backend/internal/service/project/dto.go` | #6, #269 | TDD §1.2 훅 | 수정(+6/-5) | adapters | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/service/project/repos.go` | #226 | TDD §1.2 훅 | 수정(+13/-0) | 통합 | #214: 자동 병합. `AddRepo` 첫머리에서 LADO 가 켜진 프로젝트를 409 `LADO_PROJECT_ADD_REPO_BLOCKED` 로 거절(본문 `lado_add_repo.go`); #251: 자동 병합 |
| `backend/internal/service/project/store.go` | #6, #226 | TDD §1.2 훅 | 수정(+2/-1) | adapters | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합. 인터페이스에 `LadoProjectSettings`·`AddRepo` 거절에 쓰는 메서드; #251: 자동 병합 |
| `backend/internal/service/report/coordinator.go` | #131, #167, #226, #269 | 포크 기능(§1.2 밖) | 수정(+155/-47) | 통합 | #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/service/report/service.go` | #205, #207, #226, #269 | TDD §1.2 훅 | 수정(+133/-28) | 통합 | 다음 동기화: `CreateInput.Questions`·`Deps.Questions`·필드 `questions`(구조체 끝), `New` 의 `questions: d.Questions`, `Create` 의 `s.store.CreateReport(ctx, rec)` 가 `s.createReport(ctx, session, rec, input.Questions)`(본문 `service_lado_questions.go`)로 바뀐 한 줄이 남았는지 90행으로 본다; #192: `Deps.CheckNote`·필드 `checkNote`·`New` 의 `checkNote: d.CheckNote`, `Create` 에서 worker·bot 거절 뒤 `CreateReport` 앞의 `CheckNote` 호출이 남았는지 92행으로 본다; #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/service/review/review.go` | #52 | 포크 기능(§1.2 밖) | 수정(+9/-1) | session | R4: upstream 쪽 + 포크 훅 재적용; upstream reviewRefresher + 포크 `postGitLabReview`; #214: upstream 변경 없음; #251: 자동 병합 |
| `backend/internal/service/session/auto_spawn_breaker.go` | #131, #160 | 포크 기능(§1.2 밖) | 수정(+62/-9) | 통합 | #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/service/session/claim_pr.go` | #52, #226, #269 | 포크 기능(§1.2 밖) | 수정(+24/-51) | adapters | R4: upstream 쪽 + 포크 훅 재적용; `normalizePRRefWith(ref, claimOrigin, s.originRepo)`; #214: 자동 병합. 자동 claim 앞의 LADO 확인 한 줄(본문 `lado_created_pr.go`); #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/service/session/kept_artifacts_test.go` | #197 | 포크 버그 수정 (테스트) | 그대로 | 통합 | #197: `TestDeleteExpiredKeepsArtifactsOfTheSessionsItDeletes` 의 시계를 고정 시각 `f.now.AddDate(0, 0, 60)` 기준에서 실제 시각 `time.Now().AddDate(0, 0, 60)` 기준으로 옮기고 주석 두 줄을 더함 — 저장소 트리거가 `terminated_at` 을 실제 시각으로 찍어, fixture 시각이 60일 넘게 지나면 자를 시각이 실제 종료 시각보다 앞서 깨지는 날짜 시한폭탄. 다음 동기화: upstream 이 같은 줄을 고쳤으면 upstream 쪽, 아니면 포크 한 줄과 주석 유지; #214: 이제 upstream 과 같다(훅 없음, 확인함); #251: upstream 변경 없음, 이제 upstream 과 같다 |
| `backend/internal/service/session/pr_files.go` | #52, #226 | 포크 기능(§1.2 밖) | 그대로 | adapters | R4: upstream 쪽 + 포크 훅 재적용; upstream 패키지 함수 `remoteURLMatchesPR` + 포크 SSH 포트 메서드; #214: 충돌, upstream 쪽 + 포크 훅; #251: upstream 변경 없음 |
| `backend/internal/service/session/service.go` | #81, #111, #226, #269, #274 | 포크 버그 수정·TDD §1.2 훅 | 수정(+226/-90) | adapters | R4: upstream 쪽 + 포크 훅 재적용; `readinessReason`·`RetryAt` + upstream `deriveStatus`·statusObserver; #214: 자동 병합. 만든 PR 자동 claim 에서 읽기 전용 LADO 세션을 뺀다(본문 `lado_created_pr.go`); #251: 충돌, upstream 쪽 + 포크 훅; #274(#267): `ladoMergeVerdicts` 필드, `sessionsFromRecords`·`toSession` 의 `ladoMergeVerdictsOf` 한 번 읽기, `toSessionWithLadoMerge`, `buildSession` 의 `ladoMergeHeld` 로 `Status`·`SCMStatus`·`KanbanColumn`·`DisplayStatus` 낮추기와 `LadoMerge`(본체 `lado_merge_verdict.go`). 빠지면 `TestListLowersMergeableLadoSessionsThatAreNotReady` 가 실패한다 |
| `backend/internal/service/session/status_readiness_test.go` | #111 | 포크 버그 수정 (테스트) | 그대로 | adapters | 포크 쪽 그대로(upstream 안 바꿈); #214: upstream 변경 없음; #251: upstream 변경 없음 |
| `backend/internal/service/settings/service.go` | #131, #226, #269 | TDD §1.2 훅 | 수정(+185/-27) | 통합 | #214: 자동 병합. `OrchestratorMode`·`Get` 은 늘 v1, `SetOrchestratorMode(v2)` 는 409(본문 `lado_orchestrator_mode.go`); #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/service/usage/collector.go` | #244 | 포크 버그 수정 | 수정(+122/-9) | 통합 | #244(#224): `collectorStore.ListGivenUpUsageSources` 와 `ReconcileSources` 끝의 `ladoRecheckGivenUpSources(ctx, c.store, os.Stat, now)` 한 줄(본체 `lado_missing_sources.go`). 빠지면 `TestLadoMissingTranscriptIsReadWhenItReturns` 가 실패한다; #251: 자동 병합 |
| backend/internal/session_manager/agent_switching.go | #13, #14 | TDD §1.2 훅 | 없음(이미 지움) | session | 삭제 수용(R3); LADO 게이트·`safeNativeTranscriptPath`·프롬프트 harness 훅은 session 파트가 새 전환 경로로 옮김; #214: 이미 지운 파일 |
| backend/internal/session_manager/agent_switching_chat.go | #14, #47 | TDD §1.2 훅 | 없음(이미 지움) | session | 삭제 수용(R3); LADO 훅은 session 파트가 새 전환 경로로 옮김; #214: 이미 지운 파일 |
| `backend/internal/session_manager/chat_cold_switch.go` | #131, #160, #269 | 포크 기능(§1.2 밖) | 수정(+1/-5) | 통합 | #214: 자동 병합; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/session_manager/chat_spawn.go` | #14, #47, #68, #269 | 포크 버그 수정·TDD §1.2 훅 | 수정(+202/-49) | session | R4: upstream 쪽 + 포크 훅 재적용; upstream fork 필드 + `additionalDirectories`·`mcpServers`; restore 는 `ladoChatDirectories`, `chatMCPServers` 에 workspace 인자; #214: 자동 병합; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/session_manager/chat_spawn_async.go` | #81 | 포크 기능(§1.2 밖) | 수정(+138/-44) | session | R4: upstream 쪽 + 포크 훅 재적용; `ladoProvisionError(cause)` 뒤 upstream SetupStepError·ProjectNotARepo; #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/session_manager/interface_transition.go` | #13, #68 | 포크 버그 수정·TDD §1.2 훅 | 수정(+19/-20) | session | R4: upstream 쪽 + 포크 훅 재적용; `nativeHistoryExists` 를 upstream 서명(bool, error)에 맞춤; #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/session_manager/manager.go` | #5, #8, #13, #14, #45, #47, #54, #55, #66, #81, #111, #209, #215, #217, #221, #226, #244, #254, #259, #266, #269 | 포크 버그 수정·TDD §1.2 훅 | 수정(+1138/-327) | session | R4: upstream 쪽 + 포크 훅 재적용; Spawn 은 upstream 서명에 `authorizeLadoSpawn`(isBotSpawn 앞); 작업 공간 설정에 자산·재사용 브랜치; Restore·Resume 게이트; 시작 재연결은 upstream `retryChats` + #109 reconnects 둘 다; 프롬프트 harness·설정 홈·메모 훅 유지; #187 의 `buildSystemPrompt` 끝 두 줄(`ladoRole := m.ladoWorkerPromptRole(ctx, kind, sessionID)`, 반환을 `ladoTrimWorkerPrompt(buildSystemPromptText(cfg), ladoRole)` 로 감쌈, `lado_worker_prompt.go`) 유지; #196: 필드 `ladoRoutineEnv`(본체 `lado_worker_env.go`); #216: `KillResult.FailedStage` 필드 1줄과 `kill` 의 오류 반환 18줄 `return killFailed(<단계>, <그대로의 오류>)`(본체 `lado_kill_stage.go`); #214: 충돌, upstream 쪽 + 포크 훅. `Spawn` 의 LADO 게이트가 subagent 분기보다 앞, `SendWithClientMessageID` 첫 줄의 `authorizeLadoSend`, `kill` 의 `return killFailed(` 20줄; #244(#224): `restoreAllSession` 앞에서 `PromptsOmitted` 인 행을 `GetSession` 으로 다시 읽는다(`TestLadoRestoreAllLaunchesWithStoredPrompt`); #259(#248): 필드 `ladoLowPriority LadoLowPrioritySource` 한 줄(본체 `lado_low_priority.go`, 호출은 `lado_setup_home.go`); #251: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정(4단계) |
| `backend/internal/session_manager/manager_test.go` | #55, #66, #86, #226 | 포크 버그 수정·포크 기능(§1.2 밖) (테스트) | 수정(+704/-196) | session | R4: upstream 쪽 + 포크 훅 재적용; #214: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정; #251: 자동 병합 |
| `backend/internal/session_manager/prompt.go` | #54, #55, #86, #226, #269 | 포크 버그 수정·TDD §1.2 훅 | 수정(+121/-80) | session | R4: upstream 쪽 + 포크 훅 재적용; `ProjectMemoPath`·`LadoOrchestrator` + upstream `TimeZone`·`AdditionalSections`; 링크 덩어리는 upstream 쪽; #214: 충돌, upstream 쪽 + 포크 훅. LADO 오케스트레이터 분기를 V2 보다 앞에 둔다; #251: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정(4단계) |
| `backend/internal/session_manager/prompt_test.go` | #54, #55, #226, #269 | 포크 기능(§1.2 밖) (테스트) | 수정(+124/-27) | session | R4: upstream 쪽 + 포크 훅 재적용; #214: 자동 병합, 병합 뒤 보정; #251: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정(4단계) |
| `backend/internal/session_manager/provider_switch_tui.go` | #131 | 포크 기능(§1.2 밖) | 수정(+1/-7) | 통합 | #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/session_manager/resume_after_quit.go` | #269 | TDD §1.2 훅 | 추가(+405/-0) | 통합 | #251: 병합 뒤 보정(5단계): 종료 뒤 재개(#10008) 두 곳 앞 `authorizeLadoRestore`. 막히면 기록만 지우고 세션은 멈춘 채 둔다 |
| `backend/internal/session_manager/resume_after_quit_test.go` | #269 | 포크 기능(§1.2 밖) (테스트) | 추가(+661/-0) | 통합 | #251: 병합 때 보정: `finishStatusRecovery` 의 포크 인자(빈 문자열)를 upstream 새 시험에 맞춤 |
| `backend/internal/session_manager/skill_bridge.go` | #131, #163 | 포크 기능(§1.2 밖) | 그대로 | 통합 | #214: 자동 병합; #251: upstream 변경 없음 |
| `backend/internal/session_manager/startup_health.go` | #131 | 포크 기능(§1.2 밖) | 수정(+50/-4) | 통합 | #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/session_manager/status_readiness.go` | #111, #269 | 포크 버그 수정 | 수정(+9/-0) | session | 자동 병합(포크 줄 + upstream 쪽); #214: upstream 변경 없음; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/session_manager/subagent.go` | #226 | TDD §1.2 훅 | 수정(+141/-15) | 통합 | #214: 자동 병합. 설정 폴더를 정하는 두 곳에 `applyLadoSetupHome`. LADO 프로젝트의 subagent 는 `Spawn` 의 게이트가 먼저 거절한다; #251: 자동 병합 |
| `backend/internal/session_manager/task_agent.go` | #269 | TDD §1.2 훅 | 추가(+397/-0) | 통합 | #251: 병합 뒤 보정(5단계): 미리 띄운 에이전트(#11816) 앞 `ladoRefusesEarlyTaskAgent`. LADO 프로젝트에서는 미리 띄우지 않는다 |
| `backend/internal/session_manager/task_preparation_test.go` | #131 | 포크 기능(§1.2 밖) (테스트) | 그대로 | 통합 | #214: upstream 변경 없음; #251: upstream 변경 없음 |
| `backend/internal/session_manager/transfer.go` | #226 | TDD §1.2 훅 | 수정(+148/-42) | 통합 | #214: 자동 병합. 다른 컴퓨터로 이동하기 앞에 `authorizeLadoTransfer`(409 `LADO_SESSION_NOT_MOVABLE`); #251: 자동 병합 |
| `backend/internal/sessionenv/sessionenv.go` | #254 | 포크 기능(§1.2 밖) | 수정(+2/-9) | 통합 | #254(#249): `SessionVars` 끝의 `"AO_LADO_OWNER"` 한 줄(주석 `LADO fork (issue #249)`). 빠지면 워커에서 띄운 데몬과 `ScrubForDaemon` 이 옛 소유 표식을 물려준다; #251: 자동 병합 |
| `backend/internal/sessionenv/sessionenv_test.go` | #254 | 포크 기능(§1.2 밖) (테스트) | 수정(+1/-1) | 통합 | #254(#249): `TestScrubForDaemonDropsLadoOwnerMark`; #251: 자동 병합 |
| `backend/internal/skillassets/bug-triage/SKILL.md` | #244 | 포크 버그 수정 (문서) | 수정(+1/-1) | 통합 | #244(#224): `.agents/skills/bug-triage/SKILL.md` 와 같은 로그 설명 문단; #251: 자동 병합 |
| `backend/internal/skillassets/skillassets.go` | #14 | TDD §1.2 훅 | 그대로 | session | R4: upstream 쪽 + 포크 훅 재적용; `Files()` + upstream Install 주석; #214: 자동 병합; #251: upstream 변경 없음 |
| `backend/internal/skillassets/skillassets_test.go` | #86, #94, #228 | 포크 기능(§1.2 밖)·포크 버그 수정 (테스트) | 수정(+24/-0) | session | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/skillassets/using-ao/SKILL.md` | #86, #94, #226, #269 | 포크 기능(§1.2 밖)·포크 버그 수정 | 수정(+7/-7) | session | R7: upstream 쪽 + 포크 줄; #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/skillassets/using-ao/commands/connector.md` | #260 | 포크 기능(§1.2 밖) | 그대로 | 통합 | #260(#253): 머리 두 줄의 '받는 세션', 승인 뒤 문단, `## Who gets a connector`·`## Slack` 두 절; 다음 동기화: upstream 쪽 + 포크 절; #251: upstream 변경 없음 |
| `backend/internal/skillassets/using-ao/commands/pr.md` | #86, #226 | 문서 | 수정(+41/-1) | 통합 | #214: 충돌, upstream 쪽 + 포크 훅. 포크가 더한 파일이었으나 upstream 도 같은 파일을 더해 이 표로 옮김. 포크의 resolve-comments 절을 upstream 글 위에 다시 얹음; #251: 자동 병합 |
| `backend/internal/skillassets/using-ao/commands/report.md` | #205, #226, #269, #287 | 포크 기능(§1.2 훅) | 수정(+41/-19) | 통합 | 다음 동기화: `--done` 사용법 줄의 `[--question <text>]...` 와 `--question` 단락 하나(LADO 워커·done 전용, 5개까지, 답은 오케스트레이터에게)이 남았는지 90행으로 본다; #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/skillassets/using-ao/references.md` | #86, #94, #269 | 포크 기능(§1.2 밖)·포크 버그 수정 | 수정(+2/-2) | session | R7: upstream 쪽 + 포크 줄; #214: upstream 변경 없음; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/storage/sqlite/db.go` | #4 | TDD §1.2 훅 | 수정(+52/-6) | storage | R4: upstream 쪽 + 포크 훅 재적용; `dropLadoCDCTriggers` 를 upstream `prepareTimestampSchemaMigration` 앞에; #214: 자동 병합; #251: 자동 병합 |
| `backend/internal/storage/sqlite/gen/conversations.sql.go` | #68, #269 | 포크 버그 수정 | 수정(+891/-96) | merge(R2 재생성) | R2: upstream 쪽 받고 `npm run sqlc`·`npm run api` 로 다시 만듦; #214: 다시 생성; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/storage/sqlite/gen/models.go` | #4, #5, #6, #8, #11, #13, #14, #31, #37, #38, #43, #47, #57, #58, #70, #77, #88, #93, #94, #98, #108, #112 | 포크 기능(§1.2 밖)·포크 버그 수정 | 수정(+132/-86) | merge(R2 재생성) | 자동 병합 + 컴파일 수정(4단계); #214: 다시 생성; #251: 자동 병합 |
| `backend/internal/storage/sqlite/gen/sessions.sql.go` | #68, #269 | 포크 버그 수정 | 수정(+301/-168) | merge(R2 재생성) | 자동 병합(포크 줄 + upstream 쪽); #214: 다시 생성; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/storage/sqlite/gen/usage.sql.go` | #269 | 포크 버그 수정 | 수정(+34/-32) | merge(R2 재생성) | #251: R2: upstream 쪽 받고 `npm run sqlc` 로 다시 만듦(`queries/usage.sql` 의 #244 쿼리) |
| `backend/internal/storage/sqlite/migrate_burned_versions_test.go` | #111, #226 | 포크 버그 수정 (테스트) | 수정(+42/-1) | storage | R4: upstream 쪽 + 포크 훅 재적용; #214: 충돌, upstream 쪽 + 포크 훅; #251: 자동 병합 |
| `backend/internal/storage/sqlite/queries/conversations.sql` | #68, #269 | 포크 버그 수정 | 수정(+289/-31) | storage | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/storage/sqlite/queries/sessions.sql` | #68, #244, #269 | 포크 버그 수정 | 수정(+34/-13) | storage | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #244(#224): `ListAllSessions`·`ListSessionsByProject` 의 `prompt`·`latest_user_prompt` 는 끝난 세션이면 CASE 로 빈 값, `ListLiveSessions`·`GetSessionPrompts` 더함. upstream 이 열 목록을 바꾸면 CASE 두 줄을 다시 넣고 `npm run sqlc` 로 다시 만든다; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/storage/sqlite/queries/usage.sql` | #244 | 포크 버그 수정 | 수정(+5/-5) | storage | #244(#224): `HasPendingUsageDiscovery` 가 포기한 원본을 세지 않는 조건(`give_up_failures`)과 `ListGivenUpUsageSources` 를 더함. 다시 만든 뒤 `npm run sqlc`; #251: 자동 병합 |
| `backend/internal/storage/sqlite/store/conversation_revision_audit_test.go` | #226 | TDD §1.2 훅 | 그대로 | 통합 | #214: 자동 병합. 포크의 채팅 보관 기간 쓰기 한 곳을 감사 목록에 더함; #251: upstream 변경 없음 |
| `backend/internal/storage/sqlite/store/conversation_store.go` | #68, #226, #269 | 포크 버그 수정 | 수정(+591/-95) | storage | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합, 병합 뒤 보정; #251: 자동 병합, 병합 뒤 보정(7단계) |
| `backend/internal/storage/sqlite/store/report_store.go` | #205, #226 | TDD §1.2 훅 | 수정(+20/-5) | 통합 | 다음 동기화: `CreateReport` 의 트랜잭션 몸통(보고·출력 insert)을 그대로 옮긴 `insertReportTx(ctx, q, rec)`. upstream 이 이 몸통을 바꾸면 `insertReportTx` 로 옮겨 `CreateReportWithLadoQuestions`(`store/lado_report_question_store.go`)도 같은 열을 쓰게 한다이 남았는지 90행으로 본다; #214: 충돌, upstream 쪽 + 포크 훅; #251: 자동 병합 |
| `backend/internal/storage/sqlite/store/session_interface_transition_store.go` | #68, #269 | 포크 버그 수정 | 수정(+31/-2) | storage | 자동 병합 + 컴파일 수정(4단계); fmt.Errorf → errors.Errorf; #214: upstream 변경 없음; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/storage/sqlite/store/session_store.go` | #244, #269 | 포크 버그 수정 | 수정(+118/-20) | storage | #244(#224): `UpdateSession` 의 되쓰기 보호(`PromptsOmitted` 인 행은 저장된 본문을 유지), 목록 매핑의 `ladoMarkPromptsOmitted`(본체 `lado_session_prompts.go`); #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/storage/sqlite/store/usage_store.go` | #244 | 포크 버그 수정 | 수정(+110/-7) | storage | #244(#224): `HasPendingUsageDiscovery` 에 포기 상한 인자, `ListGivenUpUsageSources`·`MarkUsageSourceGivenUp` 더함; #251: 자동 병합 |
| `backend/internal/storage/sqlite/store/usage_store_test.go` | #244 | 포크 버그 수정 (테스트) | 수정(+89/-0) | storage | #244(#224): `TestGivenUpMissingSourceStopsDiscoveryAndIsListedForRecheck` 를 더함; #251: 자동 병합 |
| `backend/internal/storage/sqlite/timestamp_driver.go` | #131, #269 | 포크 기능(§1.2 밖) | 수정(+159/-7) | 통합 | #214: upstream 변경 없음; #251: 충돌, upstream 쪽 + 포크 훅 |
| `backend/internal/storage/sqlite/timestamp_repair.go` | #131 | 포크 기능(§1.2 밖) | 그대로 | 통합 | #214: 자동 병합; #251: upstream 변경 없음 |
| `backend/internal/telemetrymeta/cli.go` | #37, #226 | TDD §1.2 훅 | 수정(+7/-10) | api | 자동 병합(포크 줄 + upstream 쪽); #214: 충돌, upstream 쪽 + 포크 훅; #251: 자동 병합 |
| `backend/pkg/agentcreds/resolve.go` | #14 | TDD §1.2 훅 | 그대로 | adapters | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: upstream 변경 없음 |
| `backend/sqlc.yaml` | #4 | TDD §1.2 훅 | 수정(+25/-44) | storage | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 자동 병합 |
| `cloud/Dockerfile` | #102 | 포크 버그 수정 | 없음(이미 지움) | merge(R3 삭제 수용) | 삭제 수용(R3); upstream 이 cloud/ 를 공개 저장소에서 뺌(#102 Debian 고정은 같이 사라짐); #214: 이미 지운 파일 |
| `desktop-version-floor.json` | #2 | 배포 기본값 | 그대로 | merge | 포크 쪽 그대로(upstream 안 바꿈); #214: upstream 변경 없음; #251: upstream 변경 없음 |
| `docs/architecture.md` | #74 | 문서 | 수정(+121/-231) | merge(R7 문서) | R7: upstream 쪽 + 포크 줄; #214: 자동 병합; #251: 자동 병합 |
| `docs/telemetry.md` | #131, #167, #226, #269 | 문서 | 수정(+228/-86) | 통합 | #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅 |
| `frontend/acp-runtime/package-lock.json` | #269 | 보안(audit) | 수정(+62/-1) | 통합 | #251: upstream 쪽을 받은 뒤 `node_modules/node-forge` 항목만 1.4.5 → 1.6.0 으로 바꿨다(version·resolved·integrity 세 줄, `@anthropic-ai/sandbox-runtime` 의 `^1.4.0` 범위 안). 2026-12-29 에 나온 GHSA-v27q-xm59-5w47·GHSA-j9p8-jr9h-jf4f·GHSA-9qhm-wq3j-j774·GHSA-q5xr-2c22-5qfr 로 `Security audit / npm audit`(`scripts/audit-shipped-deps.mjs`)가 실패했다. node 22 의 npm 으로 `npm update` 하면 `libc` 필드가 지워지므로 손으로 고치고 tarball 의 sha512 를 대조했다. 다음 동기화: upstream 이 1.5.0 이상을 받았으면 upstream 쪽을 받는다 |
| `frontend/design-lint-baseline.json` | #226, #269 | 포크 기능(§1.2 밖) | 수정(+115/-129) | 통합 | #214: 자동 병합, 병합 뒤 보정; #251: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정(8단계) |
| `frontend/e2e/support/fake-bridge.ts` | #3, #8, #11, #13, #14, #31, #45, #98, #183, #215, #217, #260, #284 | TDD §1.2 훅 | 수정(+48/-3) | 통합 | 자동 병합(포크 줄 + upstream 쪽); #196: `changeRoutineSettings` 자리 2곳; #214: 자동 병합; #260(#253): `ladoPresence` 의 `changeConnectorAccess`·`approveSlackDraft` stub 두 줄; #251: 자동 병합; #284(#282): `approveSendPermit` stub 두 줄 |
| `frontend/forge.config.ts` | #2 | 배포 기본값 | 수정(+48/-83) | 통합 | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: 통합; #214: upstream 변경 없음; #251: 자동 병합 |
| `frontend/release-workflows.test.ts` | #131, #269 | 포크 기능(§1.2 밖) (테스트) | 수정(+31/-5) | 통합 | #214: 자동 병합; #251: 충돌, upstream 쪽 + 포크 훅 |
| `frontend/scripts/mac-differential-v2.test.mjs` | #2 | 배포 기본값 (테스트) | 그대로 | merge | 포크 쪽 그대로(upstream 안 바꿈); #214: upstream 변경 없음; #251: upstream 변경 없음 |
| `frontend/scripts/sync-tray-catalog.mjs` | #8, #11, #13, #14, #31, #45, #57, #63, #70, #78, #98, #183, #195, #197, #200, #215, #217, #238, #260, #284 | TDD §1.2 훅·포크 버그 수정 | 수정(+4/-7) | 통합 | R5: upstream 쪽(포크 변경 남지 않음); 훅 확인·재적용: 통합; #196: `lado.presence.routineSettings.*` 7키; #214: upstream 변경 없음; #260(#253): KEYS 의 `lado.presence.connectorAccess.*`·`lado.presence.slackDraft.*` 줄; #251: 자동 병합; #284(#282): KEYS 의 `lado.presence.sendPermit.*` 10키 |
| `frontend/src/api/schema.ts` | #5, #6, #8, #11, #13, #14, #31, #37, #38, #43, #45, #47, #52, #55, #56, #57, #58, #62, #63, #70, #76, #77, #78, #81, #86, #88, #93, #94, #98, #108, #111, #112, #117, #205, #226, #269 | 포크 기능(§1.2 밖)·포크 버그 수정 | 수정(+3708/-2478) | merge(R2 재생성) | R2: upstream 쪽 받고 `npm run sqlc`·`npm run api` 로 다시 만듦; #214: 다시 생성; #251: 충돌, upstream 쪽 + 포크 훅 |
| `frontend/src/docs/content/configuration/projects.mdx` | #81, #269 | 문서 | 수정(+40/-15) | merge(R7 문서) | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 충돌, upstream 쪽 + 포크 훅 |
| `frontend/src/docs/content/dashboard.mdx` | #45 | 문서 | 수정(+145/-31) | merge(R7 문서) | R7: upstream 쪽 + 포크 절("Claude commands in Chat"); #214: upstream 변경 없음; #251: 자동 병합 |
| `frontend/src/main.ts` | #2, #3, #7, #8, #143, #244, #269 | TDD §1.2 훅·배포 기본값 | 수정(+282/-131) | fe | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: fe; #143 셸 세션 `webRequest.onBeforeRequest` 블록 바로 뒤 `installLadoDesktopOrigin({ webContents: shellWebContents, token: () => browserRuntimeToken, daemonPort })` 한 줄(셸 세션의 유일한 `onBeforeSendHeaders`, 80행); #214: 자동 병합; #244(#224): 유지 모드 시작의 `openSync(logPath, "a")` 앞 `ladoCapDaemonLog(logPath, …)` 한 줄과 spawn 의 `env: keep ? ladoPersistentDaemonEnv(daemonEnv(keep)) : daemonEnv(keep)`(본체 `main/lado-daemon-log.ts`); #251: 충돌, upstream 쪽 + 포크 훅 |
| `frontend/src/main/daemon-auto-restart.integration.test.ts` | #131, #244, #269 | 포크 기능(§1.2 밖) (테스트) | 수정(+8/-23) | 통합 | #214: upstream 변경 없음; #244(#224): vm 컨텍스트에 `ladoCapDaemonLog`(스파이)·`ladoPersistentDaemonEnv` 와 유지 모드 자르기·crash 환경 테스트 둘(upstream 이 컨텍스트 목록을 바꾸면 두 이름을 다시 넣는다); #251: 충돌, upstream 쪽 + 포크 훅 |
| `frontend/src/main/daemon-owner.ts` | #2 | 배포 기본값 | 그대로 | fe | 포크 쪽 그대로(upstream 안 바꿈); #214: upstream 변경 없음; #251: upstream 변경 없음 |
| `frontend/src/main/desktop-version-floor.ts` | #2 | 배포 기본값 | 그대로 | fe | 자동 병합(포크 줄 + upstream 쪽); #214: upstream 변경 없음; #251: upstream 변경 없음 |
| `frontend/src/main/feature-builds.ts` | #2 | 배포 기본값 | 수정(+9/-7) | fe | 포크 쪽 그대로(upstream 안 바꿈); #214: upstream 변경 없음; #251: 자동 병합 |
| `frontend/src/main/mac-differential-v2-protocol.ts` | #2 | 배포 기본값 | 수정(+0/-4) | fe | 포크 쪽 그대로(upstream 안 바꿈); #214: upstream 변경 없음; #251: 자동 병합 |
| `frontend/src/main/notification-signals.test.ts` | #47 | 포크 기능(§1.2 밖) (테스트) | 그대로 | fe | R5: upstream 쪽(포크 변경 남지 않음); 훅 확인·재적용: fe; #214: 자동 병합; #251: upstream 변경 없음 |
| `frontend/src/main/sentry-main.test.ts` | #131 | 포크 기능(§1.2 밖) (테스트) | 수정(+13/-7) | 통합 | #214: 자동 병합; #251: 자동 병합 |
| `frontend/src/main/tray-catalog.generated.ts` | #7, #8, #11, #13, #14, #31, #45, #57, #63, #70, #78, #98, #269 | 포크 기능(§1.2 밖)·포크 버그 수정·배포 기본값 | 수정(+33/-66) | 통합(R2 재생성) | R2: upstream 쪽 받고 `npm run sqlc`·`npm run api` 로 다시 만듦; #214: 다시 생성; #251: 충돌, upstream 쪽 + 포크 훅 |
| `frontend/src/main/ui-settings.test.ts` | #7 | 배포 기본값 (테스트) | 그대로 | fe | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: upstream 변경 없음 |
| `frontend/src/main/ui-settings.ts` | #7 | 배포 기본값 | 그대로 | fe | 포크 쪽 그대로(upstream 안 바꿈); #214: upstream 변경 없음; #251: upstream 변경 없음 |
| `frontend/src/preload.test.ts` | #200, #260, #284 | TDD §1.2 훅 (테스트) | 수정(+24/-1) | 통합 | 다음 동기화: 끝의 `preload LADO rule change bridge` describe(`changeRule` 의 ceiling·paths·operation 요청 모양)가 남았는지 84행으로 본다; #214: 자동 병합; #260(#253): 두 채널이 정한 필드만 넘기는지; #251: 자동 병합; #284(#282): `approveSendPermit` 가 permit id 와 sha256 만 넘기는지 본다 |
| `frontend/src/preload.ts` | #3, #8, #11, #13, #14, #31, #45, #98, #183, #200, #215, #217, #260, #284 | TDD §1.2 훅 | 수정(+108/-16) | fe | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: fe; #196: `lado.presence.changeRoutineSettings`; #214: 자동 병합; #260(#253): `ladoPresence.changeConnectorAccess`·`approveSlackDraft` 두 채널; #251: 자동 병합; #284(#282): `lado.presence.approveSendPermit` 과 그 채널 |
| `frontend/src/renderer/components/ArtifactPageFeedback.tsx` | #269 | lint 억제(§1.2 밖) | 추가(+89/-0) | 통합 | #251: 병합 뒤 보정(8단계): `react-hooks/exhaustive-deps` 억제 주석 한 줄(아래 lint:hooks 메모) |
| `frontend/src/renderer/components/AutomationsView.test.tsx` | #131, #160, #165, #269 | 포크 기능(§1.2 밖) (테스트) | 수정(+40/-4) | 통합 | #214: 자동 병합; #251: 충돌, upstream 쪽 + 포크 훅 |
| `frontend/src/renderer/components/AutomationsView.tsx` | #131, #160, #165, #226, #269 | 포크 기능(§1.2 밖) | 수정(+197/-158) | 통합 | #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅 |
| `frontend/src/renderer/components/CommandPalette.tsx` | #6, #287 | TDD §1.2 훅 | 수정(+190/-83) | feboard | R5: upstream 쪽(포크 변경 남지 않음); 훅 확인·재적용: feboard; #214: 이제 upstream 과 같다(훅 없음, 확인함); #251: 자동 병합, 이제 upstream 과 같다; #287(#280): 다시 포크 훅이 생겼다. `Hand` 아이콘·`useLadoMyTurnCount` import, `rootItems` 앞 `useLadoMyTurnCount(isOpen)` 한 줄, `global-notifications` 앞 `global-lado-my-turn` 항목(`kind: "run"`, `/my-turn` 으로 이동, 부제는 건수)과 deps 의 `myTurnCount, navigate` |
| `frontend/src/renderer/components/CreateProjectFlow.test.tsx` | #81 | 포크 기능(§1.2 밖) (테스트) | 수정(+89/-49) | feboard | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 자동 병합 |
| `frontend/src/renderer/components/CreateProjectFlow.tsx` | #6, #81, #226 | TDD §1.2 훅 | 수정(+5/-4) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard; #214: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정; #251: 자동 병합 |
| frontend/src/renderer/components/GlobalNewTaskDialog.test.tsx | #14 | 포크 기능(§1.2 밖) (테스트) | 없음(이미 지움) | feboard | 삭제 수용(R3); feboard 가 새 진입점 테스트로 옮김; #214: 이미 지운 파일 |
| frontend/src/renderer/components/GlobalNewTaskDialog.tsx | #6, #14 | TDD §1.2 훅 | 없음(이미 지움) | feboard | 삭제 수용(R3); `onIssueTasksCreated`·`initialPrompt` 훅은 feboard 가 새 진입점으로 옮김; #214: 이미 지운 파일 |
| `frontend/src/renderer/components/GlobalSettingsForm.test.tsx` | #2, #11, #13, #14, #112, #118 | TDD §1.2 훅·배포 기본값 (테스트) | 수정(+53/-3) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard; #214: 자동 병합; #251: 자동 병합 |
| frontend/src/renderer/components/HomePage.tsx | #2 | 배포 기본값 | 수정(+4/-4) | feboard | R5: upstream 쪽(포크 변경 남지 않음); 훅 확인·재적용: feboard; #214: 자동 병합; #251: upstream 이 지웠다(R3, 저장소 링크 자리 없음) |
| `frontend/src/renderer/components/MarkdownEditor.tsx` | #14 | TDD §1.2 훅 | 그대로 | feboard | 자동 병합(포크 줄 + upstream 쪽); #214: upstream 변경 없음; #251: upstream 변경 없음 |
| `frontend/src/renderer/components/NewChatPage.test.tsx` | #131 | 포크 기능(§1.2 밖) (테스트) | 수정(+152/-8) | 통합 | #214: 자동 병합; #251: 자동 병합 |
| `frontend/src/renderer/components/NewChatPage.tsx` | #131, #226, #269 | 포크 기능(§1.2 밖) | 수정(+242/-96) | 통합 | #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅 |
| `frontend/src/renderer/components/NewTaskDialog.tsx` | #6, #14, #226 | TDD §1.2 훅 | 그대로 | feboard | 자동 병합(포크 줄 + upstream 쪽); #214: 충돌, upstream 쪽 + 포크 훅; #251: upstream 변경 없음 |
| `frontend/src/renderer/components/NewTaskNavigator.tsx` | #131, #226, #269 | 포크 기능(§1.2 밖) | 수정(+69/-15) | 통합 | #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅 |
| `frontend/src/renderer/components/OrchestratorChildrenSection.test.tsx` | #131, #167, #269 | 포크 기능(§1.2 밖) (테스트) | 수정(+4/-2) | 통합 | #214: upstream 변경 없음; #251: 자동 병합, 병합 뒤 보정(8단계) |
| `frontend/src/renderer/components/OrchestratorChildrenSection.tsx` | #131, #167, #269 | 포크 기능(§1.2 밖) | 수정(+34/-222) | 통합 | #214: 자동 병합; #251: 충돌, upstream 쪽 + 포크 훅 |
| `frontend/src/renderer/components/PRPills.test.tsx` | #274 | TDD §1.2 훅 (테스트) | 그대로 | 통합 | #274(#267): 보류된 PR 의 점이 병합 준비 대신 상태·이유를 보인다 |
| `frontend/src/renderer/components/PRPills.tsx` | #274 | TDD §1.2 훅 | 그대로 | 통합 | #274(#267): `PRStatusDot` 의 `label` 갈래, `prStatusDotLabel`, `prStatusDot(pr, ladoHold?)` 와 `PRPills` 의 `ladoHold` prop |
| `frontend/src/renderer/components/PRTabPane.tsx` | #274 | TDD §1.2 훅 | 수정(+60/-18) | 통합 | #274(#267): 병합 줄이 `ladoMergeHold(session.ladoMerge, t)` 가 있으면 병합 준비 대신 그 문구를 보인다 |
| `frontend/src/renderer/components/ProjectScriptsSettings.tsx` | #81 | 포크 기능(§1.2 밖) | 수정(+30/-25) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard; #214: 자동 병합; #251: 자동 병합 |
| `frontend/src/renderer/components/SessionInspector.tsx` | #13, #226, #269, #274 | TDD §1.2 훅 | 수정(+935/-449) | feboard | R5: upstream 쪽(포크 변경 남지 않음); 훅 확인·재적용: feboard; #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정(8단계); #274(#267): `buildPRTab`·`PRPills`·`PRSummaryCard` 에 `ladoMergeHold(session.ladoMerge, t)` 를 넘기는 자리와 `PRSummaryCard` 의 `ladoHold` prop |
| `frontend/src/renderer/components/SessionLinkPreviewCard.tsx` | #274 | TDD §1.2 훅 | 수정(+9/-7) | 통합 | #274(#267): `compactPRStatus(pr, t, ladoHold?)` 가 병합 준비 대신 상태·이유를 보인다 |
| `frontend/src/renderer/components/SessionQuickDetails.tsx` | #274 | TDD §1.2 훅 | 수정(+303/-127) | 통합 | #274(#267): `prQuickStatus` 다섯째 인자 `ladoMergeHold(session.ladoMerge, t)` |
| `frontend/src/renderer/components/SessionsBoard.test.tsx` | #274 | TDD §1.2 훅 (테스트) | 수정(+9/-6) | 통합 | #274(#267): `Merge on hold` 카드의 `prMix` 가 `{lead, detail}` 이다 |
| `frontend/src/renderer/components/SessionsBoard.tsx` | #6, #8, #72 | TDD §1.2 훅 | 수정(+42/-16) | feboard | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 자동 병합 |
| `frontend/src/renderer/components/SessionsBoardAdapters.tsx` | #13, #274 | TDD §1.2 훅 | 수정(+23/-17) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard; #214: 자동 병합; #251: 자동 병합; #274(#267): `prMix: ladoBoardHold(session) ?? sessionPRMix(session)` 와 `ladoBoardHold`(`Merge on hold` 일 때 `{lead: 상태, detail: 이유}`) |
| `frontend/src/renderer/components/SettingsDialog.test.tsx` | #13, #14, #55, #112 | TDD §1.2 훅 (테스트) | 수정(+65/-4) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard; #214: 자동 병합; #251: 자동 병합 |
| `frontend/src/renderer/components/SettingsDialog.tsx` | #11, #13, #55, #226, #269 | TDD §1.2 훅 | 수정(+158/-62) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard; #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅 |
| `frontend/src/renderer/components/Sidebar.test.tsx` | #287 | TDD §1.2 훅 (테스트) | 수정(+127/-44) | 통합 | #287(#280): 파일 끝의 `mockLadoMyTurn` 과 내 차례 시험 둘(건수·이동, 접힌 레일 배지) |
| `frontend/src/renderer/components/Sidebar.tsx` | #131, #167, #287 | 포크 기능(§1.2 밖) | 수정(+270/-319) | 통합 | #214: 자동 병합; #251: 자동 병합; #287(#280): 선택의 `goMyTurn`·`isMyTurn`, `useLadoMyTurnCount()` 한 줄, 맨 위 `SidebarTopNavRow` 의 내 차례 항목(펼치면 건수, 접으면 `LadoMyTurnIcon` 배지) |
| `frontend/src/renderer/components/SidebarV2.test.tsx` | #274, #287 | TDD §1.2 훅 (테스트) | 수정(+541/-236) | 통합 | #274(#267): 보류된 세션의 PR 줄이 `#7 Validating · Base moved` 이다; #287(#280): 파일 끝의 `mockLadoMyTurn` 과 내 차례 시험 둘, 머리 줄 순서 시험의 첫 버튼 "My turn" |
| `frontend/src/renderer/components/SidebarV2.tsx` | #274, #287 | TDD §1.2 훅 | 수정(+2380/-3245) | 통합 | #274(#267): `sessionPRLine(session.prs ?? [], ladoMergeHold(session.ladoMerge, t))` 와 PR 줄의 `prLine.ladoHold.text`; #287(#280): 선택의 `goMyTurn`·`isMyTurn`·`myTurnLabel`, 머리 줄 맨 앞 `SidebarStripButton`, 접힌 레일 맨 위 항목(`LadoMyTurnIcon` 배지) |
| `frontend/src/renderer/components/TaskComposer.test.tsx` | #6 | 포크 기능(§1.2 밖) (테스트) | 수정(+1316/-55) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard; #214: 자동 병합; #251: 자동 병합 |
| `frontend/src/renderer/components/TaskComposer.tsx` | #6, #14, #269 | TDD §1.2 훅 | 수정(+525/-151) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard; #214: 자동 병합; #251: 충돌, upstream 쪽 + 포크 훅 |
| `frontend/src/renderer/components/WorkerListControls.tsx` | #269 | TDD §1.2 훅 | 추가(+311/-0) | 통합 | #251: 병합 때 보정: upstream 새 파일의 `WorkerRowActions` 에 `canMessage` 를 더함(#129, 닿지 않는 워커 목록에서 메시지·종료를 감춘다) |
| `frontend/src/renderer/components/app-icons.tsx` | #269 | 포크 기능(§1.2 밖) | 수정(+8/-2) | 통합 | #251: 병합 뒤 보정(8단계): LADO 화면이 쓰는 `ArchiveRestore`·`FileDown`·`FolderInput` 을 더함(디자인 lint: 아이콘은 app-icons 에서만) |
| `frontend/src/renderer/components/chat/ChatCompaction.test.tsx` | #45 | 포크 기능(§1.2 밖) (테스트) | 수정(+3/-7) | feboard | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 자동 병합 |
| `frontend/src/renderer/components/chat/ChatComposer.test.tsx` | #45, #55 | 포크 기능(§1.2 밖) (테스트) | 수정(+1413/-40) | feboard | R5: upstream 쪽(포크 변경 남지 않음); 훅 확인·재적용: feboard; #214: 이제 upstream 과 같다(훅 없음, 확인함); #251: 자동 병합, 이제 upstream 과 같다 |
| `frontend/src/renderer/components/chat/ChatComposer.tsx` | #45, #55, #206, #226, #269 | TDD §1.2 훅 | 수정(+1353/-289) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard; #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정(8단계) |
| `frontend/src/renderer/components/chat/ChatTimelineItems.test.tsx` | #207, #226, #269 | 포크 기능(§1.2 밖) (테스트) | 수정(+248/-40) | 통합 | 다음 동기화: 파일 끝의 `describe("ApprovalCard headline")` 묶음을 upstream 쪽에 다시 붙인다; #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅 |
| `frontend/src/renderer/components/chat/ChatTimelineItems.tsx` | #45, #58, #112, #206, #207, #226, #269 | TDD §1.2 훅 | 수정(+702/-385) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard; #192: `ApprovalCard` 맨 위 문장 표현식(`detail?.reason ?? 목적 ?? approvalPrompt`)·파생 요약 줄(`data-lado-approval-headline`)·`ResolvedApprovalRow` 목적 줄(`data-lado-approval-purpose`), 계산은 `lib/lado-approval-headline.ts`; #214: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정; #251: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정(8단계) |
| `frontend/src/renderer/components/chat/ChatWorkspace.test.tsx` | #55, #74, #111, #206 | 포크 버그 수정·포크 기능(§1.2 밖) (테스트) | 수정(+1832/-301) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard; #214: 자동 병합; #251: 자동 병합 |
| `frontend/src/renderer/components/chat/ChatWorkspace.tsx` | #45, #55, #74, #111, #112, #206, #226, #269 | TDD §1.2 훅·포크 버그 수정 | 수정(+1628/-727) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard; #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅 |
| `frontend/src/renderer/components/chat/ComposerEditor.tsx` | #45, #226, #269 | TDD §1.2 훅 | 수정(+589/-154) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard; #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅 |
| `frontend/src/renderer/components/chat/ComposerSuggestMenu.tsx` | #45, #226, #269 | TDD §1.2 훅 | 수정(+27/-2) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard; #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅 |
| `frontend/src/renderer/components/chat/ConnectorProposalDock.test.tsx` | #260 | 포크 기능(§1.2 밖) (테스트) | 그대로 | 통합 | #260(#253): 받지 않는 세션에 다시 시작 대신 이유를 보이는지; #251: upstream 변경 없음 |
| `frontend/src/renderer/components/chat/ConnectorProposalDock.tsx` | #260, #269 | 포크 기능(§1.2 밖) | 수정(+2/-2) | 통합 | #260(#253): `sessionKind` prop 과 `ready`(받는 세션이면 restart, 아니면 `data-connector-not-received` 안내); 다음 동기화: upstream 쪽 + 포크 훅; #251: 자동 병합, 병합 뒤 보정(8단계) |
| `frontend/src/renderer/components/chat/SessionChatSurface.test.tsx` | #45, #55, #111, #226, #260, #284 | 포크 버그 수정·포크 기능(§1.2 밖) (테스트) | 수정(+283/-8) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard; #214: 충돌, upstream 쪽 + 포크 훅; #260(#253): 슬랙 초안 dock 이 로컬·슬랙 커넥터를 받는 세션에만 붙는지; #251: 자동 병합; #284(#282): LADO 로컬 세션의 `composerDock` 에 허락 카드가 뜨는지 본다 |
| `frontend/src/renderer/components/chat/SessionChatSurface.tsx` | #45, #55, #111, #226, #260, #269, #284 | 포크 버그 수정·TDD §1.2 훅 | 수정(+506/-90) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard; #214: 충돌, upstream 쪽 + 포크 훅; #260(#253): `ConnectorProposalDock` 의 `sessionKind` 와 `useLadoSessionGetsSlack` 으로 `composerDock` 에 `LadoSlackDraftDock` 을 더하는 줄(#141 의 `LadoApprovalBundleDock` 과 같은 조각); #251: 충돌, upstream 쪽 + 포크 훅; #284(#282): `useLadoMode` 로 로컬 LADO 세션의 `composerDock` 맨 앞에 `LadoSendPermitDock` 을 더하는 줄 |
| `frontend/src/renderer/components/chat/composerSuggest.test.ts` | #45 | 포크 기능(§1.2 밖) (테스트) | 그대로 | feboard | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: upstream 변경 없음 |
| `frontend/src/renderer/components/chat/composerSuggest.ts` | #45, #226 | TDD §1.2 훅 | 그대로 | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard; #214: 충돌, upstream 쪽 + 포크 훅; #251: upstream 변경 없음 |
| `frontend/src/renderer/components/chat/useDictation.ts` | #269 | lint 억제(§1.2 밖) | 수정(+218/-40) | 통합 | #251: 병합 뒤 보정(8단계): 억제 주석 두 줄 |
| `frontend/src/renderer/components/profile/DeleteAccountDialog.tsx` | #269 | lint 억제(§1.2 밖) | 추가(+256/-0) | 통합 | #251: 병합 뒤 보정(8단계): 억제 주석 한 줄 |
| `frontend/src/renderer/components/settings/ConnectorDialog.tsx` | #260 | 포크 기능(§1.2 밖) | 그대로 | 통합 | #260(#253): 슬랙 주소일 때 `LadoSlackAppFields`, 저장 입력의 `app`, 새 커넥터의 `lado-orchestrator-only` 안내 한 줄; 다음 동기화: upstream 쪽 + 포크 훅; #251: upstream 변경 없음 |
| `frontend/src/renderer/components/settings/ConnectorsSection.test.tsx` | #260 | 포크 기능(§1.2 밖) (테스트) | 그대로 | 통합 | #260(#253): 행 상세(워크스페이스·받는 세션·redirect 경고)와 Access 메뉴; #251: upstream 변경 없음 |
| `frontend/src/renderer/components/settings/ConnectorsSection.tsx` | #260 | 포크 기능(§1.2 밖) | 그대로 | 통합 | #260(#253): 행의 `LadoConnectorRowDetail`, 메뉴의 Access 항목, `LadoConnectorAccessDialog`; 다음 동기화: upstream 쪽 + 포크 훅; #251: upstream 변경 없음 |
| `frontend/src/renderer/components/settings/GeneralSettingsSection.test.tsx` | #131, #226 | 포크 기능(§1.2 밖) (테스트) | 수정(+8/-1) | 통합 | #214: 자동 병합, 병합 뒤 보정; #251: 자동 병합 |
| `frontend/src/renderer/components/settings/GeneralSettingsSection.tsx` | #3, #45, #80, #118, #226, #269 | TDD §1.2 훅 | 수정(+40/-40) | fe | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: fe; #214: 자동 병합. 오케스트레이터 전환 행(`OrchestratorModeRow`)을 감춤; #251: 충돌, upstream 쪽 + 포크 훅 |
| `frontend/src/renderer/components/settings/HarnessSettingsSection.test.tsx` | #131, #226 | 포크 기능(§1.2 밖) (테스트) | 수정(+427/-21) | 통합 | #214: 자동 병합, 병합 뒤 보정; #251: 자동 병합 |
| `frontend/src/renderer/components/settings/ReportProblemContent.test.tsx` | #131 | 포크 기능(§1.2 밖) (테스트) | 수정(+1/-1) | 통합 | #214: upstream 변경 없음; #251: 자동 병합 |
| `frontend/src/renderer/components/settings/ReportProblemContent.tsx` | #2 | 배포 기본값 | 수정(+2/-2) | fe | R5: upstream 쪽(포크 변경 남지 않음); 훅 확인·재적용: fe; #214: upstream 변경 없음; #251: 자동 병합 |
| `frontend/src/renderer/components/settings/connectorCatalog.ts` | #260 | 포크 기능(§1.2 밖) | 그대로 | 통합 | #260(#253): `slack` 프리셋(`https://mcp.slack.com/mcp`, productivity 선반); 다음 동기화: upstream 쪽 + 포크 훅; #251: upstream 변경 없음 |
| `frontend/src/renderer/components/settings/harness/HarnessConnectorsPanel.test.tsx` | #229 | 포크 기능(§1.2 밖) (테스트) | 그대로 | 통합 | 다음 동기화: LADO 묶음 테스트 6건(`apiClient` mock·`routeDaemon` 의 inventory 경로·`useUiStore` 초기화, `mount(agentId, …)`)이 남았는지 103행으로 본다; #251: upstream 변경 없음 |
| `frontend/src/renderer/components/settings/harness/HarnessConnectorsPanel.tsx` | #229, #269 | 포크 기능(§1.2 밖) | 수정(+3/-10) | 통합 | 다음 동기화: import 두 줄(`useLadoSetupInventory`·`useUiStore`), 로딩·오류 분기와 목록 분기 앞의 `<LadoAdoptedServers agentId={agentId} hostId={hostId} />`, 파일 끝의 `LADO_TOOLS`·`LadoAdoptedServers`·`LadoAdoptedServersFor` 가 남았는지 103행으로 본다; #251: 충돌, upstream 쪽 + 포크 훅 |
| `frontend/src/renderer/components/settings/harness/LocalHarnessContent.tsx` | #131, #226, #269 | TDD §1.2 훅 | 수정(+169/-77) | 통합 | #214: 자동 병합. upstream Claude in Chrome 카드를 감춤(`hasAbilities = false`); #251: 충돌, upstream 쪽 + 포크 훅 |
| `frontend/src/renderer/components/settings/settingsCatalog.tsx` | #11, #13, #14, #112, #269 | TDD §1.2 훅 | 수정(+27/-2) | fe | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: fe; #214: 자동 병합; #251: 충돌, upstream 쪽 + 포크 훅 |
| `frontend/src/renderer/hooks/useBrowserView.ts` | #269 | lint 억제(§1.2 밖) | 수정(+100/-25) | 통합 | #251: 병합 뒤 보정(8단계): 억제 주석 한 줄 |
| `frontend/src/renderer/hooks/useCloudSubagents.ts` | #269 | lint 억제(§1.2 밖) | 추가(+144/-0) | 통합 | #251: 병합 뒤 보정(8단계): 억제 주석 한 줄 |
| `frontend/src/renderer/hooks/useConversation.test.tsx` | #45, #55, #74, #269 | 포크 버그 수정·포크 기능(§1.2 밖) (테스트) | 수정(+184/-3) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard; #214: 자동 병합; #251: 충돌, upstream 쪽 + 포크 훅 |
| `frontend/src/renderer/hooks/useConversation.ts` | #45, #55, #74, #269 | 포크 버그 수정·TDD §1.2 훅 | 수정(+1462/-243) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard; #214: 자동 병합; #251: 충돌, upstream 쪽 + 포크 훅 |
| `frontend/src/renderer/hooks/useConversationConnecting.test.tsx` | #74 | 포크 버그 수정 (테스트) | 수정(+1/-1) | feboard | 자동 병합(포크 줄 + upstream 쪽); #214: upstream 변경 없음; #251: 자동 병합 |
| `frontend/src/renderer/hooks/useOrchestratorNotifications.ts` | #269 | lint 억제(§1.2 밖) | 추가(+87/-0) | 통합 | #251: 병합 뒤 보정(8단계): 억제 주석 한 줄 |
| `frontend/src/renderer/hooks/useRememberProjectPermissions.ts` | #269 | lint 억제(§1.2 밖) | 수정(+12/-3) | 통합 | #251: 병합 뒤 보정(8단계): 억제 주석 한 줄 |
| `frontend/src/renderer/hooks/useWorkspaceQuery.test.tsx` | #111, #274 | 포크 버그 수정 (테스트) | 수정(+71/-22) | feboard | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 자동 병합; #274(#267): 두 매퍼가 `ladoMerge` 를 옮기는지 본다 |
| `frontend/src/renderer/hooks/useWorkspaceQuery.ts` | #111, #274 | 포크 버그 수정 | 수정(+279/-78) | feboard | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 자동 병합; #274(#267): 두 매퍼가 `ladoMerge` 를 옮긴다 |
| `frontend/src/renderer/i18n/de.json` | #3, #6, #8, #11, #13, #14, #31, #37, #38, #43, #45, #47, #55, #56, #57, #58, #62, #63, #66, #70, #72, #76, #77, #78, #80, #81, #82, #86, #88, #93, #94, #98, #108, #111, #112, #117, #118, #182, #183, #195, #197, #199, #200, #202, #204, #205, #206, #207, #208, #209, #215, #217, #226, #229, #238, #240, #241, #256, #259, #260, #266, #269, #274, #284, #287 | 포크 기능(§1.2 밖)·포크 버그 수정 | 수정(+974/-632) | fe | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: fe; #214: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정; #251: 충돌, upstream 쪽 + 포크 훅; #274(#267): `lado.reason.db_change_pending`·`lado.reason.merge_state_unreadable` 두 키; #284(#282): 카드 `chat.ladoSendPermit.*` 16키와 확인 창 `lado.presence.sendPermit.*` 10키; #287(#280): `lado.turn.*` 33키·`lado.myTurn.*` 16키·`lado.ask.recommendation`·`lado.ask.acceptRecommendation` |
| `frontend/src/renderer/i18n/en.json` | #3, #6, #8, #11, #13, #14, #31, #37, #38, #43, #45, #47, #55, #56, #57, #58, #62, #63, #66, #70, #72, #76, #77, #78, #80, #81, #82, #86, #88, #93, #94, #98, #108, #111, #112, #117, #118, #182, #183, #195, #197, #199, #200, #202, #204, #205, #206, #207, #208, #209, #215, #217, #226, #229, #238, #240, #241, #256, #259, #260, #266, #269, #274, #284, #287 | 포크 기능(§1.2 밖)·포크 버그 수정 | 수정(+1030/-688) | fe | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: fe; #214: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정; #251: 충돌, upstream 쪽 + 포크 훅; #274(#267): `lado.reason.db_change_pending`·`lado.reason.merge_state_unreadable` 두 키; #284(#282): 카드 `chat.ladoSendPermit.*` 16키와 확인 창 `lado.presence.sendPermit.*` 10키; #287(#280): `lado.turn.*` 33키·`lado.myTurn.*` 16키·`lado.ask.recommendation`·`lado.ask.acceptRecommendation` |
| `frontend/src/renderer/i18n/es.json` | #3, #6, #8, #11, #13, #14, #31, #37, #38, #43, #45, #47, #55, #56, #57, #58, #62, #63, #66, #70, #72, #76, #77, #78, #80, #81, #82, #86, #88, #93, #94, #98, #108, #111, #112, #117, #118, #182, #183, #195, #197, #199, #200, #202, #204, #205, #206, #207, #208, #209, #215, #217, #226, #229, #238, #240, #241, #256, #259, #260, #266, #269, #274, #284, #287 | 포크 기능(§1.2 밖)·포크 버그 수정 | 수정(+1010/-638) | fe | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: fe; #214: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정; #251: 충돌, upstream 쪽 + 포크 훅; #274(#267): `lado.reason.db_change_pending`·`lado.reason.merge_state_unreadable` 두 키; #284(#282): 카드 `chat.ladoSendPermit.*` 16키와 확인 창 `lado.presence.sendPermit.*` 10키; #287(#280): `lado.turn.*` 33키·`lado.myTurn.*` 16키·`lado.ask.recommendation`·`lado.ask.acceptRecommendation` |
| `frontend/src/renderer/i18n/fr.json` | #3, #6, #8, #11, #13, #14, #31, #37, #38, #43, #45, #47, #55, #56, #57, #58, #62, #63, #66, #70, #72, #76, #77, #78, #80, #81, #82, #86, #88, #93, #94, #98, #108, #111, #112, #117, #118, #182, #183, #195, #197, #199, #200, #202, #204, #205, #206, #207, #208, #209, #215, #217, #226, #229, #238, #240, #241, #256, #259, #260, #266, #269, #274, #284, #287 | 포크 기능(§1.2 밖)·포크 버그 수정 | 수정(+1010/-638) | fe | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: fe; #214: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정; #251: 충돌, upstream 쪽 + 포크 훅; #274(#267): `lado.reason.db_change_pending`·`lado.reason.merge_state_unreadable` 두 키; #284(#282): 카드 `chat.ladoSendPermit.*` 16키와 확인 창 `lado.presence.sendPermit.*` 10키; #287(#280): `lado.turn.*` 33키·`lado.myTurn.*` 16키·`lado.ask.recommendation`·`lado.ask.acceptRecommendation` |
| `frontend/src/renderer/i18n/ja.json` | #3, #6, #8, #11, #13, #14, #31, #37, #38, #43, #45, #47, #55, #56, #57, #58, #62, #63, #66, #70, #72, #76, #77, #78, #80, #81, #82, #86, #88, #93, #94, #98, #108, #111, #112, #117, #118, #182, #183, #195, #197, #199, #200, #202, #204, #205, #206, #207, #208, #209, #215, #217, #226, #229, #238, #240, #241, #256, #259, #260, #266, #269, #274, #284, #287 | 포크 기능(§1.2 밖)·포크 버그 수정 | 수정(+974/-632) | fe | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: fe; #214: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정; #251: 충돌, upstream 쪽 + 포크 훅; #274(#267): `lado.reason.db_change_pending`·`lado.reason.merge_state_unreadable` 두 키; #284(#282): 카드 `chat.ladoSendPermit.*` 16키와 확인 창 `lado.presence.sendPermit.*` 10키; #287(#280): `lado.turn.*` 33키·`lado.myTurn.*` 16키·`lado.ask.recommendation`·`lado.ask.acceptRecommendation` |
| `frontend/src/renderer/i18n/ko.json` | #3, #6, #7, #8, #11, #13, #14, #31, #37, #38, #43, #45, #47, #55, #56, #57, #58, #62, #63, #66, #70, #72, #76, #77, #78, #80, #81, #82, #86, #88, #93, #94, #98, #108, #111, #112, #117, #118, #182, #183, #195, #197, #199, #200, #202, #204, #205, #206, #207, #208, #209, #215, #217, #226, #229, #238, #240, #241, #256, #259, #260, #266, #269, #274, #284, #287 | TDD §1.2 훅·포크 버그 수정·배포 기본값 | 수정(+974/-632) | fe | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: fe; #214: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정; #251: 충돌, upstream 쪽 + 포크 훅; #274(#267): `lado.reason.db_change_pending`·`lado.reason.merge_state_unreadable` 두 키; #284(#282): 카드 `chat.ladoSendPermit.*` 16키와 확인 창 `lado.presence.sendPermit.*` 10키; #287(#280): `lado.turn.*` 33키·`lado.myTurn.*` 16키·`lado.ask.recommendation`·`lado.ask.acceptRecommendation` |
| `frontend/src/renderer/i18n/pt-BR.json` | #3, #6, #8, #11, #13, #14, #31, #37, #38, #43, #45, #47, #55, #56, #57, #58, #62, #63, #66, #70, #72, #76, #77, #78, #80, #81, #82, #86, #88, #93, #94, #98, #108, #111, #112, #117, #118, #182, #183, #195, #197, #199, #200, #202, #204, #205, #206, #207, #208, #209, #215, #217, #226, #229, #238, #240, #241, #256, #259, #260, #266, #269, #274, #284, #287 | 포크 기능(§1.2 밖)·포크 버그 수정 | 수정(+1010/-638) | fe | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: fe; #214: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정; #251: 충돌, upstream 쪽 + 포크 훅; #274(#267): `lado.reason.db_change_pending`·`lado.reason.merge_state_unreadable` 두 키; #284(#282): 카드 `chat.ladoSendPermit.*` 16키와 확인 창 `lado.presence.sendPermit.*` 10키; #287(#280): `lado.turn.*` 33키·`lado.myTurn.*` 16키·`lado.ask.recommendation`·`lado.ask.acceptRecommendation` |
| `frontend/src/renderer/i18n/ru.json` | #131, #147, #150, #152, #153, #158, #160, #165, #166, #167, #169, #172, #174, #181, #182, #183, #195, #197, #199, #200, #202, #204, #205, #206, #207, #208, #209, #215, #217, #226, #229, #238, #240, #241, #256, #259, #260, #266, #269, #274, #284, #287 | 포크 기능(§1.2 밖) | 수정(+1048/-646) | 통합 | 다음 동기화: upstream 쪽 + 포크 LADO 키 유지; #214: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정; #251: 충돌, upstream 쪽 + 포크 훅; #274(#267): `lado.reason.db_change_pending`·`lado.reason.merge_state_unreadable` 두 키; #284(#282): 카드 `chat.ladoSendPermit.*` 16키와 확인 창 `lado.presence.sendPermit.*` 10키; #287(#280): `lado.turn.*` 33키·`lado.myTurn.*` 16키·`lado.ask.recommendation`·`lado.ask.acceptRecommendation` |
| `frontend/src/renderer/i18n/tr.json` | #131, #147, #150, #152, #153, #158, #160, #165, #166, #167, #169, #172, #174, #181, #182, #183, #195, #197, #199, #200, #202, #204, #205, #206, #207, #208, #209, #215, #217, #226, #229, #238, #240, #241, #256, #259, #260, #266, #269, #274, #284, #287 | 포크 기능(§1.2 밖) | 수정(+974/-632) | 통합 | 다음 동기화: upstream 쪽 + 포크 LADO 키 유지; #214: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정; #251: 충돌, upstream 쪽 + 포크 훅; #274(#267): `lado.reason.db_change_pending`·`lado.reason.merge_state_unreadable` 두 키; #284(#282): 카드 `chat.ladoSendPermit.*` 16키와 확인 창 `lado.presence.sendPermit.*` 10키; #287(#280): `lado.turn.*` 33키·`lado.myTurn.*` 16키·`lado.ask.recommendation`·`lado.ask.acceptRecommendation` |
| `frontend/src/renderer/i18n/zh-CN.json` | #3, #6, #8, #11, #13, #14, #31, #37, #38, #43, #45, #47, #55, #56, #57, #58, #62, #63, #66, #70, #72, #76, #77, #78, #80, #81, #82, #86, #88, #93, #94, #98, #108, #111, #112, #117, #118, #182, #183, #195, #197, #199, #200, #202, #204, #205, #206, #207, #208, #209, #215, #217, #226, #229, #238, #240, #241, #256, #259, #260, #266, #269, #274, #284, #287 | 포크 기능(§1.2 밖)·포크 버그 수정 | 수정(+974/-632) | fe | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: fe; #214: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정; #251: 충돌, upstream 쪽 + 포크 훅; #274(#267): `lado.reason.db_change_pending`·`lado.reason.merge_state_unreadable` 두 키; #284(#282): 카드 `chat.ladoSendPermit.*` 16키와 확인 창 `lado.presence.sendPermit.*` 10키; #287(#280): `lado.turn.*` 33키·`lado.myTurn.*` 16키·`lado.ask.recommendation`·`lado.ask.acceptRecommendation` |
| `frontend/src/renderer/lib/bridge.ts` | #3, #8, #11, #13, #14, #31, #45, #98, #183, #215, #217, #260, #284 | TDD §1.2 훅 | 수정(+37/-6) | fe | 자동 병합(포크 줄 + upstream 쪽); #196: `changeRoutineSettings` 자리; #214: 자동 병합; #260(#253): stub 두 줄; #251: 자동 병합; #284(#282): `approveSendPermit` 자리 |
| `frontend/src/renderer/lib/event-transport.test.ts` | #6, #8, #11, #13, #47, #74, #274 | 포크 버그 수정·포크 기능(§1.2 밖) (테스트) | 수정(+274/-9) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard; #214: 자동 병합; #251: 자동 병합; #274(#267): `lado_execution` 이 세션 목록을 한 번으로 모아 무효화하는지 본다 |
| `frontend/src/renderer/lib/event-transport.ts` | #6, #8, #11, #13, #47, #226, #269, #274 | TDD §1.2 훅 | 수정(+208/-24) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard; #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅, 병합 뒤 보정(8단계); #274(#267): `refreshWorkspaces` 의 `ladoOnly` 조건을 `ladoEventMovesSessionList`(`lado_execution`·`lado_db_change`)에 한해 풀어 `workspaceInvalidationPending` 을 세운다 |
| `frontend/src/renderer/lib/pr-display.test.ts` | #274 | TDD §1.2 훅 (테스트) | 수정(+27/-9) | 통합 | #274(#267): 보류일 때 primary·readiness 문구와 `prQuickStatus`, `prCanMerge` 는 그대로 |
| `frontend/src/renderer/lib/pr-display.ts` | #274 | TDD §1.2 훅 | 수정(+143/-177) | 통합 | #274(#267): `prCardPresentation`·`cardPresentation` 의 `ladoHold` 선택 인자와 `prQuickStatus` 다섯째 인자. 병합 가능을 말하는 자리만 바꾸고 `prCanMerge` 는 건드리지 않는다. `lado-merge-hold` 는 `import type` 으로만 읽는다(값 import 는 node 환경 테스트를 깬다) |
| `frontend/src/renderer/lib/report-problem.test.ts` | #2 | 배포 기본값 (테스트) | 그대로 | feboard | R5: upstream 쪽(포크 변경 남지 않음); 훅 확인·재적용: feboard; #214: upstream 변경 없음; #251: upstream 변경 없음 |
| `frontend/src/renderer/lib/report-problem.ts` | #2 | 배포 기본값 | 그대로 | feboard | R5: upstream 쪽(포크 변경 남지 않음); 훅 확인·재적용: feboard; #214: upstream 변경 없음; #251: upstream 변경 없음 |
| `frontend/src/renderer/lib/session-pr-line.test.ts` | #274 | TDD §1.2 훅 (테스트) | 그대로 | 통합 | #274(#267): 보류는 `shell.prLine.ready` 일 때만 붙는다 |
| `frontend/src/renderer/lib/session-pr-line.ts` | #274 | TDD §1.2 훅 | 그대로 | 통합 | #274(#267): `sessionPRLine(prs, ladoHold?)` 와 결과의 `ladoHold` |
| `frontend/src/renderer/lib/telemetry.init.test.ts` | #2 | 배포 기본값 (테스트) | 수정(+11/-0) | feboard | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 자동 병합 |
| `frontend/src/renderer/lib/ui-surfaces.ts` | #131, #167, #226 | 포크 기능(§1.2 밖) | 수정(+5/-0) | 통합 | #214: 충돌, upstream 쪽 + 포크 훅; #251: 자동 병합 |
| `frontend/src/renderer/lib/ui-usage-registry.ts` | #131, #167 | 포크 기능(§1.2 밖) | 수정(+3/-0) | 통합 | #214: 자동 병합; #251: 자동 병합 |
| `frontend/src/renderer/routeTree.gen.ts` | #287 | 생성 파일 | 수정(+42/-21) | 통합 | #287(#280): `/my-turn` 라우트 한 줄씩. 손으로 고치지 않고 TanStack 라우터 생성기로 다시 만든다 |
| `frontend/src/renderer/stores/ui-store.test.ts` | #112 | 포크 기능(§1.2 밖) (테스트) | 수정(+2/-142) | fe | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 자동 병합 |
| `frontend/src/renderer/stores/ui-store.ts` | #11, #13, #14, #55, #112, #226, #269 | TDD §1.2 훅 | 수정(+145/-149) | fe | R5: upstream 쪽(포크 변경 남지 않음); 훅 확인·재적용: fe; #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅 |
| `frontend/src/renderer/test/setup.ts` | #3, #8, #11, #13, #14, #31, #45, #98, #183, #215, #217, #260, #284 | TDD §1.2 훅 | 수정(+62/-5) | feboard | 자동 병합(포크 줄 + upstream 쪽); #196: `changeRoutineSettings` 자리; #214: 자동 병합; #260(#253): stub 두 줄; #251: 자동 병합; #284(#282): `approveSendPermit` stub |
| `frontend/src/renderer/types/conversation.ts` | #45, #112, #206 | TDD §1.2 훅 | 수정(+97/-27) | feboard | R5: 충돌 덩어리는 upstream 쪽, 자동 병합된 포크 줄 유지; 훅 확인·재적용: feboard; #214: 자동 병합; #251: 자동 병합 |
| `frontend/src/renderer/types/workspace.ts` | #111, #274 | 포크 버그 수정 | 수정(+66/-15) | feboard | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 자동 병합; #274(#267): `WorkspaceSession.ladoMerge?` |
| `frontend/src/shared/bare-error-ratchet.test.ts` | #131, #226 | 포크 기능(§1.2 밖) (테스트) | 그대로 | 통합 | #214: 충돌, upstream 쪽 + 포크 훅; #251: upstream 변경 없음 |
| `frontend/src/shared/posthog-config.ts` | #2 | 배포 기본값 | 그대로 | fe | R5: upstream 쪽(포크 변경 남지 않음); 훅 확인·재적용: fe; #214: upstream 변경 없음; #251: upstream 변경 없음 |
| `frontend/src/shared/sentry-config.test.ts` | #131 | 포크 기능(§1.2 밖) (테스트) | 그대로 | 통합 | #214: upstream 변경 없음; #251: upstream 변경 없음 |
| `frontend/src/shared/sentry-config.ts` | #2, #269 | 배포 기본값 | 수정(+1/-2) | fe | R5: upstream 쪽(포크 변경 남지 않음); 훅 확인·재적용: fe; #214: 자동 병합; #251: 충돌, upstream 쪽 + 포크 훅 |
| `packages/mobile/app/notifications/index.tsx` | #269 | lint 억제(§1.2 밖) | 수정(+83/-40) | 통합 | #251: 병합 뒤 보정(8단계): 억제 주석 두 줄 |
| `packages/mobile/app/review/[sessionId].tsx` | #269 | lint 억제(§1.2 밖) | 수정(+376/-166) | 통합 | #251: 병합 뒤 보정(8단계): 억제 주석 한 줄 |
| `packages/mobile/lib/api.ts` | #274 | 포크 기능(§1.2 밖) | 수정(+388/-42) | 통합 | #274(#267): `LadoMergeVerdict`, `WireSession`·`DashboardSession` 의 `ladoMerge`, `DashboardPR.ladoHeld`, `mapSession` 이 보류 세션의 PR 에 `ladoHeld` 를 붙인다 |
| `packages/mobile/lib/chat/ChatTimeline.tsx` | #269 | lint 억제(§1.2 밖) | 수정(+1078/-205) | 통합 | #251: 병합 뒤 보정(8단계): 억제 주석 한 줄 |
| `packages/mobile/lib/orchestratorView.test.ts` | #274 | 포크 기능(§1.2 밖) (테스트) | 수정(+6/-0) | 통합 | #274(#267): 보류 PR 을 준비됨으로 세지 않는다 |
| `packages/mobile/lib/orchestratorView.ts` | #274 | 포크 기능(§1.2 밖) | 수정(+3/-1) | 통합 | #274(#267): `readyPullRequests` 의 `!pr.ladoHeld` |
| `packages/mobile/lib/prView.test.ts` | #274 | 포크 기능(§1.2 밖) (테스트) | 그대로 | 통합 | #274(#267): 보류 PR 이 `ready` 구역에 들지 않고 `Merge on hold` 를 보인다 |
| `packages/mobile/lib/prView.ts` | #274 | 포크 기능(§1.2 밖) | 그대로 | 통합 | #274(#267): `prListSectionKey`·`prRowStatus`·`prStatusAtoms`(`RichPR.ladoHeld`)·`prReviewPromptHeadline`(`PRPromptFacts.ladoHeld`)이 보류 PR 을 병합 가능으로 말하지 않는다. `prMerge.ts` 는 그대로 |
| `packages/mobile/lib/sessionStatus.test.ts` | #274 | 포크 기능(§1.2 밖) (테스트) | 그대로 | 통합 | #274(#267): 보류 세션이 `merge` 로 가지 않는다 |
| `packages/mobile/lib/sessionStatus.ts` | #274 | 포크 기능(§1.2 밖) | 그대로 | 통합 | #274(#267): `attentionOf` 가 `ladoMerge.ready === false` 인 세션을 `merge` 로 두지 않는다 |
| `packages/mobile/lib/useFocusedRequest.ts` | #269 | lint 억제(§1.2 밖) | 추가(+19/-0) | 통합 | #251: 병합 뒤 보정(8단계): 억제 주석 한 줄 |
| `packages/product-ui/src/SessionInspectorView.test.tsx` | #131, #167, #226 | 포크 기능(§1.2 밖) (테스트) | 수정(+4/-19) | 통합 | #214: 충돌, upstream 쪽 + 포크 훅; #251: 자동 병합 |
| `packages/product-ui/src/SessionInspectorView.tsx` | #131, #167, #226, #269 | 포크 기능(§1.2 밖) | 수정(+62/-187) | 통합 | #214: 충돌, upstream 쪽 + 포크 훅; #251: 충돌, upstream 쪽 + 포크 훅 |
| `packages/product-ui/src/SessionsBoardView.test.tsx` | #6, #8, #72 | 포크 기능(§1.2 밖) (테스트) | 그대로 | feboard | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: upstream 변경 없음 |
| `packages/product-ui/src/SessionsBoardView.tsx` | #6, #8, #72 | TDD §1.2 훅 | 수정(+1/-1) | feboard | 자동 병합(포크 줄 + upstream 쪽); #214: 자동 병합; #251: 자동 병합 |
| `scripts/check-doc-links.mjs` | #269 | CI | 추가(+114/-0) | 통합 | #251: 병합 뒤 보정(9단계): `HISTORY` 에 `docs/work-history/`·`docs/LJY-PRD/adr/` 를 더함. 다음 동기화도 유지한다(빠지면 doc-links 가 포크 이력 문서의 낡은 경로로 막힌다) |
| `scripts/ci-lanes.test.mjs` | #223 | CI (테스트) | 수정(+40/-1) | merge | 다음 동기화: 파일 끝의 `a backend PR of the LADO fork runs the Windows jobs` 테스트를 upstream 쪽에 다시 붙인다; #214: 자동 병합; #251: 자동 병합 |
| `scripts/ci-sharding.test.mjs` | #272 | CI (테스트) | 수정(+8/-5) | 통합 | #272(#271): `historical migrations run each !race test once in its own timed process` 테스트를 더했다. 다음 동기화: 이 테스트를 upstream 쪽에 다시 붙이고, upstream 이 `go.yml` 의 그 단계를 바꿨으면 테스트를 새 단계에 맞춘다 |
| `translations/README.ko.md` | #9 | 문서 | 수정(+1/-0) | merge(R7 문서) | 자동 병합(포크 줄 + upstream 쪽); #214: upstream 변경 없음; #251: 자동 병합 |

### 포크가 더한 lado 접두어 없는 파일 (128)

| 파일 | 포크 커밋(PR) | 종류 | upstream 쪽 | 맡을 파트 | 처리(3단계) |
|---|---|---|---|---|---|
| `.agents/skills/verify/SKILL.md` | #213 | 문서(스킬) | 없음(포크만) | 통합 | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `.claude/skills/verify/SKILL.md` | #213 | 문서(스킬) | 없음(포크만) | 통합 | 포크 파일 그대로; #251: 포크 파일 그대로 |
| .github/scripts/sqlite-race-shard.sh | #100 | CI | 없음(포크만) | merge | 삭제(5단계): upstream storage-race 로 대체 |
| .github/sqlite-race-weights.tsv | #100 | CI | 없음(포크만) | merge | 삭제(5단계): upstream storage-race 로 대체 |
| `backend/internal/adapters/agent/binaryutil/cached.go` | #47 | 포크 기능(§1.2 밖) | 없음(포크만) | adapters | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/adapters/agent/claudecode/binary_cache_test.go` | #47 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | adapters | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/adapters/chatdriver/acp/resume_fresh_preamble_test.go` | #68 | 포크 버그 수정 (테스트) | 없음(포크만) | adapters | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/adapters/chatdriver/claudeacp/fork_session_lado_test.go` | #146 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | 통합 | #214: 표에 빠져 있던 행을 더함; #251: 포크 파일 그대로 |
| `backend/internal/adapters/scm/gitlab/ci_observe_test.go` | #78, #84 | 포크 버그 수정·포크 기능(§1.2 밖) (테스트) | 없음(포크만) | adapters | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/adapters/scm/gitlab/observer_provider_ssh_test.go` | #52 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | adapters | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/adapters/scm/gitlab/provider_hosts_test.go` | #80 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | adapters | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/adapters/scm/gitlab/review_post.go` | #52 | 포크 기능(§1.2 밖) | 없음(포크만) | adapters | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/adapters/scm/gitlab/review_post_test.go` | #52 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | adapters | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/adapters/scm/multi/review_post_test.go` | #52 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | adapters | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/adapters/tracker/gitlab/tracker_hosts_test.go` | #80 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | adapters | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/adapters/workspace/gitworktree/workspace_reuse_branch_test.go` | #66 | 포크 버그 수정 (테스트) | 없음(포크만) | adapters | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/cli/doctor_lado_test.go` | #52 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | api | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/cli/report_lado_question.go` | #205 | 포크 기능(§1.2 밖) | 없음(포크만) | api | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/cli/report_lado_question_test.go` | #205 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | api | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/cli/review_gitlab_test.go` | #52 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | api | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/domain/pr_test.go` | #78 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | api | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/domain/repository_identity_ssh_test.go` | #52 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | api | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/domain/session_owner_test.go` | #68 | 포크 버그 수정 (테스트) | 없음(포크만) | api | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/gitlfs/gitlfs.go` | #81 | 포크 기능(§1.2 밖) | 없음(포크만) | 통합(파트 경로 밖, upstream 에 없음) | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/gitlfs/gitlfs_test.go` | #81 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | 통합(파트 경로 밖, upstream 에 없음) | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/httpd/controllers/conversation_clear_test.go` | #45, #55 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | api | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/httpd/controllers/conversations_retention_test.go` | #112 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | api | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/httpd/controllers/project_memo.go` | #55 | 포크 기능(§1.2 밖) | 없음(포크만) | api | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/httpd/controllers/project_memo_test.go` | #55 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | api | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/httpd/controllers/prs_lado_test.go` | #31, #78 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | api | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/httpd/controllers/reports_lado_question_test.go` | #205 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | api | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/httpd/project_memo_service.go` | #55 | 포크 기능(§1.2 밖) | 없음(포크만) | api | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/httpd/project_memo_test.go` | #55 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | api | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/lifecycle/review_comment_batch_test.go` | #90 | 포크 버그 수정 (테스트) | 없음(포크만) | adapters | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/lifecycle/review_reply_filter.go` | #67 | 포크 버그 수정 | 없음(포크만) | adapters | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/lifecycle/review_reply_filter_test.go` | #67, #90 | 포크 버그 수정 (테스트) | 없음(포크만) | adapters | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/lifecycle/review_resolve_message_test.go` | #86, #90, #207 | 포크 버그 수정 (테스트) | 없음(포크만) | adapters | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/observe/scm/observer_gitlab_ssh_test.go` | #52 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | adapters | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/observe/scm/observer_retained_test.go` | #57 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | adapters | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/ports/scm_review_post.go` | #52 | 포크 기능(§1.2 밖) | 없음(포크만) | session | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/projectmemo/clear_outcome.go` | #55 | 포크 기능(§1.2 밖) | 없음(포크만) | 통합(파트 경로 밖, upstream 에 없음) | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/projectmemo/projectmemo.go` | #55 | 포크 기능(§1.2 밖) | 없음(포크만) | 통합(파트 경로 밖, upstream 에 없음) | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/projectmemo/projectmemo_test.go` | #55 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | 통합(파트 경로 밖, upstream 에 없음) | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/review/prompt_gitlab_test.go` | #52 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | api | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/review/trigger_gitlab_test.go` | #52 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | api | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/service/agent/launch_preflight.go` | #47 | 포크 기능(§1.2 밖) | 없음(포크만) | session | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/service/agent/launch_preflight_test.go` | #47 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | session | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/service/agentaccounts/fingerprint.go` | #94 | 포크 기능(§1.2 밖) | 없음(포크만) | session | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/service/agentaccounts/fingerprint_test.go` | #94 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | session | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/service/chat/auto_clear.go` | #206 | 포크 기능(§1.2 밖) | 없음(포크만) | session | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/service/chat/auto_clear_test.go` | #206 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | session | 포크 파일 그대로; #251: 포크 파일 그대로, 병합 뒤 보정(4단계) |
| `backend/internal/service/chat/clear.go` | #45, #55, #68, #206 | 포크 버그 수정·TDD §1.2 훅 | 없음(포크만) | session | 포크 파일 + 컴파일 수정(4단계); upstream `newController` 새 서명에 맞춤; #251: 포크 파일 그대로 |
| `backend/internal/service/chat/clear_memo.go` | #55, #206 | TDD §1.2 훅 | 없음(포크만) | session | 포크 파일 + 컴파일 수정(4단계); `sendLocked(..., nil, nil)`; #251: 포크 파일 그대로, 병합 뒤 보정(4단계) |
| `backend/internal/service/chat/clear_memo_test.go` | #55 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | session | 포크 파일 그대로; #251: 포크 파일 그대로, 병합 뒤 보정(4단계) |
| `backend/internal/service/chat/clear_repeat_test.go` | #68 | 포크 버그 수정 (테스트) | 없음(포크만) | session | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/service/chat/clear_test.go` | #45 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | session | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/service/chat/fresh_if_missing_cleared_branch_test.go` | #68 | 포크 버그 수정 (테스트) | 없음(포크만) | session | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/service/chat/project_memo.go` | #55 | TDD §1.2 훅 | 없음(포크만) | session | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/service/report/coordinator_lado_brief_test.go` | #167 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | 통합 | #214: 표에 빠져 있던 행을 더함; #251: 포크 파일 그대로 |
| `backend/internal/service/report/service_lado_check_test.go` | #207 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | 통합 | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/service/report/service_lado_questions.go` | #205 | TDD §1.2 훅 | 없음(포크만) | session | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/service/report/service_lado_questions_test.go` | #205 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | session | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/service/review/gitlab_post.go` | #52 | 포크 기능(§1.2 밖) | 없음(포크만) | session | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/service/review/gitlab_post_test.go` | #52 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | session | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/service/session/claim_ssh_port_test.go` | #52 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | adapters | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/service/session/pr_files_ssh_port_test.go` | #52 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | adapters | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/session_manager/chat_cleared_branch.go` | #68 | 포크 버그 수정 | 없음(포크만) | session | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/session_manager/chat_resume_cleared_branch_test.go` | #68 | 포크 버그 수정 (테스트) | 없음(포크만) | session | 포크 파일 그대로; #251: 포크 파일 그대로 |
| backend/internal/session_manager/startup_reconnect_retry.go | #111 | 포크 버그 수정 | 없음(포크만) | session | 포크 파일 그대로 → session 이 지움: upstream `retryStartupChatChecks`(#9188, #9524)로 대체, 이유·대기 시각은 `setStatusRetry` 가 readiness 에 남긴다 |
| backend/internal/session_manager/startup_reconnect_retry_test.go | #111 | 포크 버그 수정 (테스트) | 없음(포크만) | session | 포크 파일 그대로 → session 이 지움(위와 같은 이유) |
| `backend/internal/storage/sqlite/migrate_conversation_turn_indexes_test.go` | #111 | 포크 버그 수정 (테스트) | 없음(포크만) | storage | storage 가 고침: 옛 0216 이 적용된 DB 를 열면 `_turn_sequence` 색인과 216 행이 지워지고 `_turn_lineage` 색인이 남는지 본다; #251: 포크 파일 그대로 |
| backend/internal/storage/sqlite/migrations/0216_conversation_turn_lookup_indexes.sql | #111 | 포크 버그 수정 | 없음(포크만) | storage | storage 가 지움(216 은 upstream 금지 번호): `20261208081618535_drop_fork_turn_sequence_indexes.sql`(`shippedMigrations` 에 등록)이 포크 색인과 216 행을 지운다 |
| `backend/internal/storage/sqlite/migrations/20261208081618535_drop_fork_turn_sequence_indexes.sql` | #131 | 포크 기능(§1.2 밖) | 없음(포크만) | 통합 | #214: 표에 빠져 있던 행을 더함; #251: 포크 파일 그대로 |
| `backend/internal/storage/sqlite/store/branch_owner_sync_test.go` | #68 | 포크 버그 수정 (테스트) | 없음(포크만) | storage | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/storage/sqlite/store/cleared_branch_provider_test.go` | #68 | 포크 버그 수정 (테스트) | 없음(포크만) | storage | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/storage/sqlite/store/conversation_query_plan_norace_test.go` | #111 | 포크 버그 수정 (테스트) | 없음(포크만) | storage | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/storage/sqlite/store/conversation_query_plan_race_test.go` | #111 | 포크 버그 수정 (테스트) | 없음(포크만) | storage | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `backend/internal/storage/sqlite/store/conversation_query_plan_test.go` | #111 | 포크 버그 수정 (테스트) | 없음(포크만) | storage | 포크 파일 그대로; #251: 포크 파일 그대로, 병합 뒤 보정(4단계) |
| `docs/work-history/2026-1*-lado-*.md` (86개, 묶음) | #11, #13, #14, #31, #37, #38, #47, #56, #81, #117, #209, #259, #266, #273 | 문서(체인·작업 기록) | 없음(포크만, upstream 같은 경로 0개) | merge(R1 에 준해 포크 쪽) | 포크 파일 그대로(upstream 에 같은 경로 없음) |
| `docs/work-history/2026-12-08-claude-2-1-339-account-dialog.md` | #149 | 문서 | 없음(포크만) | 통합 | #214: 표에 빠져 있던 행을 더함; #251: 포크 파일 그대로 |
| `frontend/src/renderer/components/SessionInspector.lado-ask.test.tsx` | #167 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | 통합 | #214: 표에 빠져 있던 행을 더함; #251: 포크 파일 그대로, 병합 뒤 보정(8단계) |
| `frontend/src/renderer/components/WorkspaceAssetsSettings.test.tsx` | #81 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | feboard | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/components/WorkspaceAssetsSettings.tsx` | #81 | 포크 기능(§1.2 밖) | 없음(포크만) | feboard | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/components/chat/ChatTimelineItemsPruned.test.tsx` | #112 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | feboard | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/components/chat/ChatWorkspaceClearFold.test.tsx` | #112 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | feboard | 포크 파일 그대로; #251: 포크 파일 그대로, 병합 뒤 보정(8단계) |
| `frontend/src/renderer/components/chat/ContextClearButton.test.tsx` | #206 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | feboard | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/components/chat/ContextClearButton.tsx` | #206 | 포크 기능(§1.2 밖) | 없음(포크만) | feboard | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/components/chat/OriginMessage.lado.test.tsx` | #58 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | feboard | 포크 파일 그대로; #251: 포크 파일 그대로, 병합 뒤 보정(8단계) |
| `frontend/src/renderer/components/chat/browserMention.test.ts` | #45 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | feboard | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/components/chat/browserMention.ts` | #45 | TDD §1.2 훅 | 없음(포크만) | feboard | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/components/chat/chatCommands.test.ts` | #45 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | feboard | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/components/chat/chatCommands.ts` | #45 | TDD §1.2 훅 | 없음(포크만) | feboard | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/components/chat/useContextClearAction.test.tsx` | #206 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | feboard | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/components/chat/useContextClearAction.ts` | #206 | 포크 기능(§1.2 밖) | 없음(포크만) | feboard | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/components/settings/DaemonRestartRow.test.tsx` | #80 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | fe | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/components/settings/DaemonRestartRow.tsx` | #80 | 포크 기능(§1.2 밖) | 없음(포크만) | fe | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/components/settings/LocalSetupSection.test.tsx` | #14, #82, #209 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | fe | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/components/settings/LocalSetupSection.tsx` | #14, #82 | 포크 기능(§1.2 밖) | 없음(포크만) | fe | 포크 파일 그대로; #251: 포크 파일 그대로, 병합 뒤 보정(8단계) |
| `frontend/src/renderer/components/settings/ProjectMemoSection.test.tsx` | #55 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | fe | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/components/settings/ProjectMemoSection.tsx` | #55 | 포크 기능(§1.2 밖) | 없음(포크만) | fe | 포크 파일 그대로; #251: 포크 파일 그대로, 병합 뒤 보정(8단계) |
| `frontend/src/renderer/components/settings/RulesSection.test.tsx` | #11, #31, #37, #200 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | fe | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/components/settings/RulesSection.tsx` | #11, #31, #37, #200 | 포크 기능(§1.2 밖) | 없음(포크만) | fe | 포크 파일 그대로; #251: 포크 파일 그대로, 병합 뒤 보정(8단계) |
| `frontend/src/renderer/components/settings/RunsSection.test.tsx` | #13, #37, #38, #47, #108, #183, #259, #266 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | fe | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/components/settings/RunsSection.tsx` | #13, #37, #38, #47, #108, #183, #259, #266 | 포크 기능(§1.2 밖) | 없음(포크만) | fe | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/hooks/useConversationLadoRefusal.test.tsx` | #158 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | 통합 | #214: 표에 빠져 있던 행을 더함; #251: 포크 파일 그대로 |
| `frontend/src/renderer/hooks/useLado.test.tsx` | #147 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | 통합 | #214: 표에 빠져 있던 행을 더함; #251: 포크 파일 그대로 |
| `frontend/src/renderer/hooks/useLado.ts` | #6, #8, #11, #13, #31, #38, #47, #56, #58, #70, #88, #94, #98, #108, #117, #183, #206, #217, #287 | 포크 기능(§1.2 밖) | 없음(포크만) | feboard | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/hooks/useLadoChatRetention.test.tsx` | #112 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | feboard | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/hooks/useLadoChatRetention.ts` | #112 | 포크 기능(§1.2 밖) | 없음(포크만) | feboard | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/hooks/useLadoClaudeChrome.test.tsx` | #45 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | feboard | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/hooks/useLadoClaudeChrome.ts` | #45 | TDD §1.2 훅 | 없음(포크만) | feboard | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/hooks/useLadoConnectors.ts` | #260 | 포크 기능(§1.2 밖) | 없음(포크만) | 통합 | #260(#253): 접근 설정·redirect·슬랙 초안 쿼리와 `ladoConnectorReaches`·`useLadoSessionGetsSlack`; #251: 포크 파일 그대로 |
| `frontend/src/renderer/hooks/useLadoModelRefusal.ts` | #158 | 포크 기능(§1.2 밖) | 없음(포크만) | 통합 | #214: 표에 빠져 있던 행을 더함; #251: 포크 파일 그대로 |
| `frontend/src/renderer/hooks/useLadoMyTurn.ts` | #287 | 포크 기능(§1.2 밖) | 없음(포크만) | 통합 | #287(#280): 내 차례 목록·처리 기록 쿼리와 건수 |
| `frontend/src/renderer/hooks/useLadoReviewMetrics.test.tsx` | #182 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | feboard | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/hooks/useLadoReviewMetrics.ts` | #182 | 포크 기능(§1.2 밖) | 없음(포크만) | feboard | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/hooks/useLadoRuleProposals.ts` | #172 | 포크 기능(§1.2 밖) | 없음(포크만) | 통합 | #214: 표에 빠져 있던 행을 더함; #251: 포크 파일 그대로 |
| `frontend/src/renderer/hooks/useLadoSendPermits.ts` | #284 | 포크 기능(§1.2 밖) | 없음(포크만) | 통합 | #284(#282): 전송·환불 허락 목록·거절 쿼리와 데스크톱 확인 창을 거치는 허락 |
| `frontend/src/renderer/hooks/useLadoSetup.ts` | #14 | 포크 기능(§1.2 밖) | 없음(포크만) | feboard | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/hooks/useLadoSkillNotes.ts` | #238, #241 | 포크 기능(§1.2 밖) | 없음(포크만) | 통합 | #238(#236): 스킬 사용·정리 카드 훅; #241(#239): workspace 저장소별 카드·정리 작업; #251: 포크 파일 그대로 |
| `frontend/src/renderer/hooks/useLadoSkillProposals.ts` | #240 | 포크 기능(§1.2 밖) | 없음(포크만) | 통합 | #240(#237): 스킬 제안 카드 훅; #251: 포크 파일 그대로 |
| `frontend/src/renderer/hooks/useLadoSkillUse.ts` | #238 | 포크 기능(§1.2 밖) | 없음(포크만) | 통합 | #238(#236): 스킬 사용·정리 카드 훅; #251: 포크 파일 그대로 |
| `frontend/src/renderer/hooks/useLadoUpstreamSync.ts` | #152 | 포크 기능(§1.2 밖) | 없음(포크만) | 통합 | #214: 표에 빠져 있던 행을 더함; #251: 포크 파일 그대로 |
| `frontend/src/renderer/hooks/useProjectMemo.ts` | #55 | 포크 기능(§1.2 밖) | 없음(포크만) | feboard | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/lib/chat-clear-fold.test.ts` | #112 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | feboard | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/lib/chat-clear-fold.ts` | #112 | TDD §1.2 훅 | 없음(포크만) | feboard | 포크 파일 그대로; #251: 포크 파일 그대로 |
| `frontend/src/renderer/routes/_shell.my-turn.tsx` | #287 | 포크 기능(§1.2 밖) | 없음(포크만) | 통합 | #287(#280): `/my-turn` 라우트, `LadoMyTurn` 을 띄운다 |
| `frontend/src/renderer/types/conversation.test.ts` | #206 | 포크 기능(§1.2 밖) (테스트) | 없음(포크만) | feboard | 포크 파일 그대로; #251: 포크 파일 그대로 |

### 첫 동기화(#130)의 병합 처리 요약 (merge 파트, 3·4단계)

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
- **#22 작업 공간 자산 복사**: upstream #8701 이 자산 복사를 지웠다. 포크 기능이라 `ladoCopyWorkspaceAssets` 와 `WorkspaceProjectConfig.Assets` 는 남겼다. 수집 루프에는 TODO 가 있었다(아래 표, 통합이 결정 B 로 풀었고 새 워크스페이스는 #137 이 풀었다).
- **#109 시작 재연결 재시도**: upstream 의 시작 채팅 재시도(#9188, #9524)와 겹친다. 컴파일을 위해 둘 다 남겼다(TODO session → session 이 포크 쪽을 지웠다).
- **세션 사용량 요약**: upstream #8097 이 세션별 사용량 요약(usagesvc)을 지웠다. 그래서 LADO 작업 사용량(#42)이 쓰는 `domain.SessionUsageSummary`·`UsageMetricTotals` 를 `domain/lado_usage_summary.go` 로 다시 두었다. 읽는 쪽은 오류를 돌려주는 임시 구현이었다(TODO api → api 가 `newLadoSessionUsageReader` 로 바꿨다).
- **#58 relay 보낸 이 이름**: upstream 의 `SenderName` 으로 옮겼다(`firstNonEmpty(SenderName, SenderDisplayName)`).
- **#68 `ActivatedChatBranch`**: upstream 의 AgentSessionID 수정과 뜻이 같다. 포크 쪽을 남겼다.
- **cue**: upstream 이 cues 패키지와 `ao cue` 를 지웠다. 그래서 daemon·cli 의 Cues 연결도 뺐다.
- **`safeNativeTranscriptPath`**: upstream 이 `agent_switching.go` 와 함께 지웠다. LADO 가 쓰므로 `lado_setup_home.go` 에 사본을 두었다(TODO session → 새 전환 경로는 원본 대화 파일을 읽지 않아 session 이 사본을 지웠다).
- **린트 예외**: `backend/.golangci.yml` 에 경로 조각이 `lado` 로 시작하는 패키지·파일을 depguard `stack-errors`·forbidigo `fmt.Errorf` 에서 빼는 규칙을 더했다(`path: (^|/)lado[\w.-]*(/|$)`, 문구 `use internal/errors`). 확인: `golangci-lint run --tests=false --enable-only depguard,forbidigo ./...` 의 남은 38건은 모두 lado 접두어 없는 포크 파일과 훅 줄이다. 아래 "internal/errors 로 바꿀 곳" 표에 있다. #139 가 이 예외를 지웠다: 규칙 경로 안 LADO 비테스트 파일도 `internal/errors` 로 옮겨, 예외 없이 `golangci-lint run ./...` 가 0건이다.

### 첫 동기화(#130)의 미완 훅 (`TODO(upstream-sync)`) — 모두 풀림

merge 파트가 남긴 표시는 각 파트가 풀었고, 통합 때 `grep -rn 'TODO(upstream-sync)' backend frontend packages` 는 0건이다. 표는 무엇이 어떻게 풀렸는지의 기록이다.

| 자리 | 파트 | 푼 방법 |
|---|---|---|
| `session_manager/lado_setup_home.go` `safeNativeTranscriptPath` 사본 | session | 지웠다. upstream 의 새 전환 경로(`provider_switch_tui.go`, `chat_cold_switch.go`)는 원본 대화 파일을 읽지 않고, `chat_handoff.go`·`legacy_switch_handoff.go` 는 세션을 시작하지 않는다. 점검표 14행의 `TestSafeNativeTranscriptPathFollowsProjectsLink` 는 함께 빠졌다 |
| `session_manager/manager.go` 시작 재연결(`scheduleStartupReconnect`) | session | 포크 `startup_reconnect_retry.go` 를 지우고 upstream `retryStartupChatChecks` 를 남겼다. 재연결 이유·다음 시도 시각은 `setStatusRetry` 로 readiness 에 남는다(점검표 42행 "대체") |
| `session_manager/manager.go` 작업 공간 자산 수집 루프 | adapters → 통합 | adapters 는 upstream #8701 을 받아 `needs_init` 행을 건너뛰고 복사를 멈췄다. 통합이 개발자 결정 B 로 수집을 `ladoApplyWorkspaceAssets`(`lado_workspace_assets.go`)에 되살렸다. manager.go 루프는 upstream 대로 `needs_init` 를 저장소 목록에서 뺀다("통합 검수" 6번). #137 이 수집을 `ladoworkspaceassets.Folders` 로 옮겨 등록 행이 없는 워크스페이스에도 루트가 무시하는 폴더를 복사한다 |
| `lifecycle/reactions.go` #89 묶음 전송 | adapters | 묶음이 보내기 직전 upstream 의 해결된 스레드 재확인을 거치고, 채팅 세션은 `review_comment_batch_chat.go` 로 upstream 의 대기 중 채팅 전달 규칙을 따른다 |
| `daemon/lado_watch_wiring.go` `ladoSessionUsageUnavailable` | api | `newLadoSessionUsageReader`(`daemon/lado_session_usage.go`)로 바꿨다. 토큰은 `SumLadoSessionUsage`, 비용은 `usagesvc.SummaryReader.ListCompact` 에서 읽는다 |
| `storage/sqlite/migrate_burned_versions_test.go` | storage | 0216 을 지우고 시각 번호 마이그레이션 `20261208081618535_drop_fork_turn_sequence_indexes.sql` 로 바꾼 뒤 표시를 지웠다 |
| 사라진 `session_manager/agent_switching.go`, `agent_switching_chat.go` 의 훅 | session | `authorizeLadoProviderSwitch`·`withLadoPromptHarness`·`ladoChatDirectories`·`markLadoReadOnlyEnv`·`withLadoChatServers`·`applyLadoSetupHome` 를 `SwitchTUIProvider`·`LaunchColdChatSwitch` 에 걸었다. 채팅 전환(`service/chat/provider_switch.go`)은 `authorizeLadoExecutionChange`·`clampLadoTurnSettings`·`ladoChatSwitchTarget` 을 쓴다(TDD §1.2) |
| 사라진 `GlobalNewTaskDialog.tsx`(+test) 의 훅 | feboard | `useTaskLaunch`(`TaskComposer.tsx`)의 `ladoMode`·`ladoModeKnown`·`createLadoIssue` 와 `NewChatPage.tsx` 로 옮겼다 |

### internal/errors 로 바꿀 곳 (lado 접두어 없는 포크 파일·훅 줄) — 모두 바꿈

각 파트가 바꿨다. 통합 때 `golangci-lint run ./...`(v2.14.0)은 0건이다. `startup_reconnect_retry.go` 는 바꾸는 대신 지웠다.

#214 에서는 upstream 이 `.golangci.yml` 의 규칙 범위를 `storage/sqlite/store`, `adapters/**`, `process` 등으로 넓혔다. 그 범위의 LADO 파일 47개(`storage/sqlite/store/lado_*_store.go`, `adapters/tracker/{github,gitlab}/lado_*.go`, `adapters/workspace/gitworktree/lado_*.go`, `adapters/scm/gitlab/{review_post,observer_provider}.go` 등)를 `errors.Errorf` 와 `internal/errors` 로 옮겼다. 예외 규칙은 두지 않았고 `npm run lint` 는 0건이다.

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

upstream 은 PR CI 를 `ci.yml` 하나로 모았다. `ci.yml` 의 `changes` 작업이 `scripts/ci-lanes.mjs` 로 레인을 고르고, `go.yml`·`cli-e2e.yml`·`frontend.yml`·`mobile.yml` 을 `workflow_call` 로 부른다. 마지막 `ci-ok` 가 레인 결과를 모은다. 포크 PR 도 같은 저장소 브랜치라 이 흐름을 그대로 탄다. LADO 의 required_checks 이름도 그래서 바뀐다(예: 옛 `Go / sqlite-race (n)` 대신 `CI / ci-ok`). #251 부터 `storage-race` 는 패키지 묶음 행렬이라 검사 이름이 `CI / go / storage-race (<패키지>)` 다. 포크 main 에는 지금 branch ruleset 이 없어(`gh api repos/LJY981008/agent-orchestrator-fork/rules/branches/main` 이 빈 목록) LADO 는 보고된 검사를 모두 센다. ruleset 을 둔다면 이름이 바뀌지 않는 `CI / ci-ok` 를 요구한다. 포크 저장소 조건은 #114 와 같이 `github.repository == 'LJY981008/agent-orchestrator-fork'` 로 건다. upstream 에서는 조건이 거짓이라 그대로 돈다.

**#214 에서 바뀐 것**: 새 워크플로 파일은 없다. `scripts/ci-go-affected.mjs` 가 PR 이 바꾼 Go 패키지와 그것을 쓰는 패키지만 골라 `go.yml` 에 넘기고(`core_packages`·`core_shards`·`storage_packages`), 워크플로나 레인 스크립트를 바꾼 PR 은 전부 돈다. `renderer-smoke` 는 샤드 둘에서 작업 하나로 합쳐졌다. 포크 조건은 모두 남았고 `scripts/ci-lanes.test.mjs` 끝의 포크 테스트가 지킨다.

**#251 에서 바뀐 것**: `ci.yml` 에 `hooks-lint`(`npm run lint:hooks`, 프런트엔드·모바일 레인일 때)와 `doc-links`(`node scripts/check-doc-links.mjs`, 늘) 작업이 새로 생겨 `ci-ok` 의 `needs` 가 `[changes, go, cli-e2e, frontend, mobile, hooks-lint, config, doc-links]` 가 됐다. 둘 다 이 포크에서 처음 `ci-ok` 를 막는다. `hooks-lint` 는 PR 에서 `HEAD^1`(병합 커밋이면 첫 부모, 곧 포크 main)과 비교하므로, upstream 이 가져온 `react-hooks/exhaustive-deps` 발견 13줄(파일 11개)에 `oxlint-disable-next-line ... -- upstream code as merged in the #251 sync` 를 달았다(억제는 진단의 마지막 label 줄에 걸린다). `doc-links` 가 LADO 문서의 낡은 경로를 막아 문서를 고쳤고, `docs/work-history/`·`docs/LJY-PRD/adr/` 는 `scripts/check-doc-links.mjs` 의 `HISTORY` 에 더한 포크 차이다. 디자인 lint 는 upstream 에서 막는 단계(`npm run lint:design`)가 됐고 포크의 경고 모드는 없앴다(LADO 화면을 고쳐 맞췄다). 새 워크플로 셋 가운데 `security-audit.yml` 은 받았고, `ci-main-broken.yml`·`launch-benchmark.yml` 은 upstream 것 그대로 둔다. .github/dependabot.yml 은 포크에서 지웠다.

| 워크플로 | 포크에서 남김/건너뜀 | 이유 |
|---|---|---|
| `ci.yml` | 남김 + 포크 차이 | PR CI 의 입구다. `changes`·`config`·`ci-ok` 는 ubuntu 에서 `github.token` 만 쓴다. `ci-ok` 가 LADO 수락 기준의 CI 결과다. #222 부터 `go` 의 `windows` 와 `cli-e2e` 의 `native` 입력을 이 저장소에서는 늘 켠다. `full` 은 그대로라 프런트엔드 전체 테스트와 macOS 레인은 켜지지 않는다. #214: upstream 의 `changes` 새 출력 셋(`go_core`·`go_core_shards`·`go_storage`)을 받고 두 입력의 포크 조건을 지켰다 |
| `go.yml` | 남김 + 포크 차이 | Windows `windows-workspace` 에 LADO 검사 명령 단계(`TestRunCommandPassesQuotedArguments`)를 다시 넣었다. #99·#100 의 sqlite-race 6샤드(.github/scripts/sqlite-race-shard.sh, .github/sqlite-race-weights.tsv)는 upstream `storage-race` 로 대체하고 지웠다(지식 노트 `sqlite-race-shard-shift` 는 이 병합 뒤 낡았다). upstream 에서는 Windows 작업이 `full` 일 때만 돌지만, 이 포크에서는 #222 부터 `go` 레인이 도는 PR 마다 돈다(조건은 `ci.yml` 에 있다). #214: 바뀐 패키지만 도는 입력을 받았다. #271(PR #272): `storage-race` 의 `!race` 마이그레이션 단계가 테스트를 4묶음으로 나누지 않고 테스트마다 따로 돌려, `-test.timeout=5m` 이 테스트 하나의 제한이 됐다 |
| `cli-e2e.yml` | 남김 + macOS 제외 | upstream 은 `full` 일 때 ubuntu·macOS·Windows 행렬을 쓴다. #114 의 macOS exclude 를 다시 넣었다. 이 포크에서는 #222 부터 `cli-e2e` 레인이 도는 PR 마다 ubuntu·Windows 가 돈다(조건은 `ci.yml` 에 있다) |
| `frontend.yml` | 남김 + macOS 작업 건너뜀 | `mac-update-helper`(macos-26-intel)와 새 `mac-dmg-layout`(macos-latest)의 `if` 에 저장소 조건을 더했다(#114). 나머지 ubuntu 작업은 남김. #214: 디자인 lint 단계(경고 모드), vitest 캐시, 문서 참조 테스트(`cmd/docsref`)가 들어왔다. #251: 디자인 lint 가 막는 단계가 됐다 |
| `mobile.yml` | 남김 | ubuntu 에서 Expo 앱 타입 검사만 한다. `mobile` 레인일 때만 돈다 |
| `host-packages.yml` | 남김 + macOS 행 제외 | #214 부터 포장·설치 방식을 바꾸는 PR 에서만 돈다(`backend/**` 경로가 빠졌다). macOS 두 행(macos-latest, macos-15-intel)은 포크에서 빼고 Linux 행만 남겼다. exclude 로는 안 되어(include 가 exclude 뒤에 행을 되살린다) include 목록을 저장소 조건으로 고른다 |
| `linux-arm64-host.yml` | 남김 | 위와 같이 #214 부터 포장·설치 방식을 바꾸는 PR 에서만 돈다. `ubuntu-22.04-arm` 은 공개 저장소에서 GitHub 호스트 러너로 쓸 수 있다. 오래 queued 로 남으면 저장소 조건을 단다 |
| `gitleaks.yml` | 남김 + 허용 목록 | `.github/.gitleaks.toml` 의 LADO 합성 토큰 줄(`ghp_[Ll]ado…`)은 자동 병합으로 남았다 |
| `public-boundary.yml` | 남김 | `scripts/check-public-boundary.sh` 를 로컬에서 돌려 `public boundary: ok` 를 확인했다. upstream 이 `cloud/` 를 지워 포크에도 없다 |
| `version-floor-guard.yml` | 남김 | `desktop-version-floor.json` 을 바꿀 때만 돈다. 비밀값이 필요 없다 |
| `security-audit.yml`(#251 새로) | 남김 | PR(의존성·Go 경로)과 주간 일정에서 govulncheck·npm audit 를 돌린다. 비밀값이 없고 `ci-ok` 에 묶이지 않아 LADO 수락을 막지 않는다 |
| `ci-main-broken.yml`·`launch-benchmark.yml`(#251 새로) | 남김(upstream 그대로) | 계획 결정대로 손대지 않는다. `ci-main-broken.yml` 은 main 의 CI 실행이 끝난 뒤(`workflow_run`), `launch-benchmark.yml` 은 수동으로만 돌아 PR 검사에 나타나지 않는다 |
| .github/dependabot.yml | 지움(#251) | 포크에서 의존성 PR 을 만들지 않는다. upstream 동기화로 의존성을 받는다 |
| `pr-review-leaderboard.yml` | 남김 | 병합 전에도 있었고 포크에서 막힌 적이 없다. `pull_request_target`(opened)에서 `github.token` 으로 코멘트를 단다. 검사 결과로 PR 을 막지 않는다 |
| `ci-retarget.yml` | 남김 | PR base 를 바꿀 때만 돌고 `github.token` 만 쓴다 |
| `contributor-project.yml` | 남김(조건 이미 있음) | `owners`·`sync` 는 upstream 이 이미 `github.repository == 'OrchestratorInc/agent-orchestrator'` 와 비밀값으로 막아 두었다. `test` 는 자기 스크립트를 바꾸는 PR 에서만 돈다 |
| `tau-conformance.yml`·`open-interpreter-conformance.yml` | 남김 | 해당 어댑터 경로를 바꿀 때만 돈다. 공개 릴리스를 해시로 고정해 받는다 |
| `cloud-contract-compat.yml` | 남김 | `contracts/cloud/openapi.yaml` 을 바꿀 때만 돈다 |
| `e2e-gate-tests.yml`, `optional-private-submodule.yml`, `pricing-catalog-validate.yml` | 남김 | 병합 전과 같다. 경로 필터로만 돈다 |
| `harness-release-feeds.yml` | 남김 + 포크 차이(#269) | 일정 실행은 upstream 이 이미 `!github.event.repository.fork` 로 막는다. #269 부터 `live-feeds` 의 `if` 에 `pull_request` 도 더해 포크에서는 PR 에서도 건너뛴다. 이 검사는 외부 릴리스 피드를 그대로 부르므로, 피드 하나가 사라지면(#251 때 `memcode-ai/memcode` 404) 다시 돌려도 통과하지 않고, LADO 가 통합 승인을 checks_failed 로 막는다. 포크에서도 `workflow_dispatch` 로는 돌릴 수 있다 |
| `deploy-docs.yml`, `release-latest-guard.yml` | 건너뜀(조건 이미 있음) | upstream 이 `!github.event.repository.fork` 로 막는다. 포크는 GitHub 상 fork 다. #214: `deploy-docs.yml` 의 경로에 에이전트 어댑터가 늘었지만 조건은 그대로다 |
| `build-artifacts.yml`, `harness-proof-build.yml`, `mac-update-e2e.yml` | 남김(수동 실행만) | `workflow_dispatch` 로만 돈다. PR 검사에 나타나지 않는다. #214: `build-artifacts.yml` 이 포장 영수증(packaging receipt)을 남긴다 |
| `lado-upstream-sync-check.yml`(포크) | 남김 | upstream 에 없는 포크 전용 워크플로(#184). 다음 동기화에서 충돌하지 않는다. 동기화 PR 은 스스로 면제된다. 필수 검사 이름을 걸게 되면 `upstream-sync-doc` 도 넣는다 |

## 기능 점검표

포크가 공통 조상 뒤 더한 기능마다 "병합 전에 되던 것이 병합 뒤에도 되는가"를 같은 방법으로 두 번 잰다. 결과 열은 가장 최근 동기화(#251)의 값이고, 앞 동기화의 값은 git 이력(#130 은 `c517a60b4a`, #214 는 `83a3dfe598` 의 이 파일)에 있다. 병합 전 결과는 2026-12-29 에 origin/main `25105b1cc8` 그대로인 복제본에서, 병합 뒤 결과는 같은 날 병합 브랜치에서 쟀다.

**요약(병합 전)**: 행 118개 — 통과 102, 확인함 1, 해당 없음 15(디스크가 모자라 병합 전 격리를 건너뛴 7행, 격리 밖 카나리 5행, #251 에서 더한 3행), 실패 0. 자동 명령이 있는 101행의 명령 468개가 모두 통과했다(116~118행은 시험이 아직 없어 "no tests to run").

**요약(병합 뒤)**: 행 118개 — 통과 104, 확인함 8, 대체 1, 병합 뒤 카나리 확인 5, 빈칸 0, 실패 0. 나빠진 행 0. 자동 명령이 있는 101행의 명령 468개가 모두 통과했다. 대체는 98행(upstream 이 지운 `botrepos` 대신 같은 Windows 작업의 정리 시험)이다. 카나리 행은 17(C4)·21(C2)·47(C3)·53(C5)·64(C6)이다. CI 행 65~67 은 이 PR 의 CI 결과다(run 52463637105). 102행은 이번에 처음 단독으로 돌려 시험 이름의 `#` 이 임시 DB 경로를 자르는 것을 찾아 고쳤다(전체 패키지 실행에서는 캐시 덕에 보이지 않았다).

68행(GitLab MR AO 리뷰 제출)은 #130 뒤 #142 가 더했고, #130 병합 빌드에서는 GitLab AO 리뷰가 모두 Review failed 였다(읽기 전용 리뷰어 정책이 `--reviews -` 묶음 제출을 거부).

69·70행(이슈 쓰기 가드, 이슈 변경 무시하고 승인)은 #134 가 더했다([adr/0017](adr/0017-issue-writes-after-plan.md)). 다음 동기화에서 `cli/hooks.go` 의 `answerLadoIssueGuard` 훅 줄, `preload.ts` 의 `approvePlan(revisionId, options?)`, `sync-tray-catalog.mjs` 의 `lado.presence.ignoreIssueChanges` 등 다섯 키가 남았는지 이 두 행으로 본다.

71행(upstream 동기화 PR 다루기)은 #136 이 더했다([adr/0018](adr/0018-upstream-sync.md)). 다음 동기화에서 `service/pr/action_service.go` `Merge` 의 `defaultMethod` 훅 줄, `httpd/api.go` 의 `APIDeps.LadoUpstreamSync`, `daemon/daemon.go` 의 `wireLadoUpstreamSync`·`Start`·`Wait` 가 남았는지 이 행으로 본다.

72행은 #156 이 더했다(사이드 대화 정리 백오프·세션 없음 완료). upstream 이 같은 문제를 `138733505c`(#10674)에서 더 단순하게 고쳐, #214 에서 그 방식을 받았다: 실패해도 한 번만 지우고 기록을 버린다. 포크의 `lado_side_cleanup.go` 와 `sideManager.ladoCleanup` 배선은 지웠다. 남은 훅은 `adapters/chatdriver/acp/fork.go` `DeleteFork` 의 `isLadoForkSessionMissing` 줄(본문 `lado_fork_delete.go`)과 `driver_test.go` `fakeAgent` 의 `deleteErr` 필드다. Claude 가 세션이 없다고 답하면 완료로 봐서 경고를 남기지 않는다.

73행(LADO 모드 읽기 전용 자동화)은 #135 가 더했다(TDD §6.7). 포크가 더 고친 upstream 파일과 다음 동기화에서 남았는지 볼 훅 줄:

- `backend/internal/service/automation/scheduler.go`: `dispatch` 의 Spawn 설정을 변수 `cfg` 로 올리고 `lastRunSession` 앞에 `ladoPreflight`, `continuable` 첫머리의 `ladoContinuable`, `permanent` 끝의 `|| ladoRefusal(spawnErr)` — `// LADO fork (#135)` 세 줄. 본문은 `lado_gate.go`.
- `backend/internal/service/automation/service.go`: `Service` 의 `ladoGate LadoGate` 필드 한 줄.
- `backend/internal/service/session/auto_spawn_breaker.go`: `settleAutoSpawn` 의 `code == domain.LadoAutomationRefusedCode` 조건 한 줄.
- `backend/internal/daemon/automation_wiring.go`: `startAutomations` 의 `wireLadoAutomationGate(service, manager)` 한 줄(본문 `lado_automation_gate_wiring.go`).
- `backend/internal/daemon/daemon.go`·`backend/internal/httpd/api.go`: `APIDeps.LadoAutomations` 와 `wireLadoAutomations`·컨트롤러 등록 한 줄씩.
- `backend/internal/session_manager/chat_cold_switch.go`: `markLadoReadOnlyEnv` 뒤 `m.markLadoAutomationEnv(ctx, rec, env)` 한 줄.
- `frontend/src/renderer/components/AutomationsView.tsx`: `AutomationFormDialog` 의 `LadoAutomationAccessField` 마운트와 값 상태, `onSubmit` 둘째 인자 `lado?.access`(AO 자동화 body 에서 뗌), `AutomationDetails` 의 `LadoAutomationAllowancesSection` 마운트. 화면 본체는 `components/lado/LadoAutomation*.tsx`.
- `frontend/src/preload.ts`·`frontend/src/renderer/lib/bridge.ts`·`frontend/src/renderer/test/setup.ts`·`frontend/e2e/support/fake-bridge.ts`: `lado.presence.changeAutomationAllowances` 한 줄씩(기존 LADO presence 함수 옆).

77행은 #175 가 더했다. 다음 동기화에서 action_service.go `lookupResolvePR` 의 `ladoNarrowResolvePR` 줄과 prs.go `writePRError` 의 `ladoPRPreconditions` 줄이 남았는지 이 행으로 본다.

78~80행은 #125(PR #172)·#171(PR #176)·#143(PR #180)이 더한 기능인데 그 PR 들에서 빠져 #119(PR #181)에서 채웠다(2026-12-16, 세 행의 명령을 그 브랜치에서 돌려 모두 통과). 다음 동기화에서 이 행들로 본다:

- 78행: `session_manager/chat_spawn.go` `runRecordBackgroundTask` 의 `backgroundTaskUsage.RecordBackgroundTask` 조건 끝 `&& !isLadoBackgroundTaskID(rec.ID)`(본문 `lado_background_task.go`). 빠지면 규칙 초안 호출마다 `ErrUsageSessionNotFound` 가 로그에 남는다.
- 79행: `service/chat/service.go` `startLocked` 의 `owner.Kind == domain.ConversationOwnerReview || s.ladoStartsReadOnly(ctx, cfg)` 조건(본문 `lado_gate.go`). 게이트가 답하지 못해도 시작 env 표시로 읽기 전용이 된다.
- 80행: `httpd/router.go` 의 `r.Use(ladoDesktopMiddleware(deps.LadoPresence))`, chat `service.go` `Resolve`·`ResolveInput`, `history.go` `EditMessage`, `queue.go` `EditQueuedTurn` 의 첫 줄 게이트, `frontend/src/main.ts` 의 `installLadoDesktopOrigin(...)` 한 줄. main.ts 의 셸 세션에 다른 `onBeforeSendHeaders` 리스너가 생기면 이 리스너를 대신해 앱의 사람 입력이 거절된다.

81·82행은 #126(PR #182)·#122(PR #183)이 더한 기능인데 그 PR 들에서 공유 파일 표의 PR 번호와 점검표 행이 빠져 #184 에서 채웠다(2026-12-17, 두 행의 명령을 이 브랜치에서 돌려 모두 통과). #184 부터는 같은 누락을 PR 마다 CI 가 짚는다(아래 'PR 마다 CI 가 검사한다'). 다음 동기화에서 이 행들로 본다:

- 81행: `daemon/daemon.go` 의 `ladoReviewMetrics := wireLadoReviewMetrics(store, ladoVerify, log)` 한 줄과 `APIDeps` 의 `LadoReviewMetrics: ladoReviewMetrics,`(본문 `lado_review_metrics_wiring.go`), `httpd/api.go` 의 `APIDeps.LadoReviewMetrics` 필드와 `LadoController{... ReviewMetrics: deps.LadoReviewMetrics, ...}` 의 한 항목. i18n 10개 로케일 끝의 `lado.reviewMetrics.*` 키.
- 82행: `frontend/src/preload.ts` 의 `lado.presence.acceptCompletion`·`changeCompletionSettings` 두 함수(채널 상수·타입 import 포함), `frontend/src/renderer/lib/bridge.ts`·`frontend/src/renderer/test/setup.ts`·`frontend/e2e/support/fake-bridge.ts` 의 같은 두 함수 스텁, `frontend/scripts/sync-tray-catalog.mjs` 의 `lado.presence.completionSettings.*`·`lado.presence.completionAccept.*` 키, `components/settings/RunsSection.tsx` 의 `<LadoCompletionSettingsCard />` 마운트, `hooks/useLado.ts` 의 `lado-completion` import 와 완료 판정 훅 다섯 개, `DESIGN.md` 의 2026-12-16 완료 판정 줄. 화면 본체는 `components/lado/LadoCompletion*.tsx`.

83행은 #170(PR #199)이 더했다. 다음 동기화에서 `daemon/daemon.go` 를 upstream 쪽으로 고르면 `newDaemonLogger` 바로 뒤의 Tap·기본 로거 설치(`installLadoSelfWatchDefault`)와 `log` 감싸기가 빠져, 자가 개선이 켜져도 데몬 로그를 하나도 세지 못한다(오류도 나지 않는다). 기본 로거 설치는 `log` 를 감싸기 전에 와야 한 레코드가 Tap 을 한 번만 지난다. `wireLado` 는 게이트도 돌려주는 `wireLadoGate` 가 됐다. 이 행으로 본다.

85·86행은 #177(PR #195)·#106(PR #197)이 더한 기능인데 #184 검사가 생기기 전 병합돼 공유 파일 표의 PR 번호와 점검표 행이 빠져 #201 에서 채웠다(2026-12-17, 두 행의 명령을 이 브랜치에서 돌려 모두 통과). 다음 동기화에서 이 행들로 본다:

- 85행: `frontend/scripts/sync-tray-catalog.mjs` 의 `lado.presence.bundle.*` 키 — #177 이 `item`·`waits`·`noWaits`·`issueChanged` 를 빼고 `stage`·`stagePacked`·`issuePrefix`·`waitsOutside`·`waitsLeftOut`·`waitsItem`·`issuesChanged`·`risks`·`more`·`rulesMain`·`rulesOther`·`rulesBlocking` 을 넣었다(주석 `#177`). i18n 10개 로케일의 같은 키와 `lado.bundle.sha`, 바뀐 `footer` 문구. upstream 쪽을 받으며 옛 키가 되살아나면 확인창 본문이 다시 길어진다.
- 86행: `daemon/daemon.go` `APIDeps` 의 `LadoPartReviewSubmitter: ladoQueue,`·`LadoPartReviews: store,`(주석 `LADO fork: ... (issue #106)`), `httpd/api.go` 의 `APIDeps.LadoPartReviewSubmitter`·`LadoPartReviews` 필드와 `LadoController{...}` 끝의 `PartReviewSubmitter: deps.LadoPartReviewSubmitter`·`PartReviews: deps.LadoPartReviews`, `sync-tray-catalog.mjs` 의 `lado.presence.integration.partReviewUnapproved`·`lado.partReview.state.handedOff`·`lado.partReview.state.failed`, i18n 의 `lado.partReview.*` 키. upstream 테스트 `service/session/kept_artifacts_test.go` 의 실제 시각 시계 한 줄(공유 파일 표 그 행)도 이 행의 마지막 Go 명령으로 본다.

87행은 #190(PR #202)이 더했다. 공유 파일은 i18n 10개 로케일의 `lado.task.slotReleased` 키 하나뿐이다(`lado.task.state.integrating` 바로 뒤). 다음 동기화에서 i18n 충돌 덩어리를 upstream 쪽으로 고를 때 이 키가 남았는지 본다. 칸 놓기 판정 자체(`domain/lado_queue.go`·`lado_parts.go`, `store/lado_parts_store.go`, `queries/lado_parts.sql`)는 모두 LADO 전용 파일이다.

88행은 #185(PR #204)가 더했다. 공유 파일은 세 가지다. `daemon/daemon.go` 의 한 줄 `ladoSetupDeps{...}` 리터럴 끝 `keepHomePaths: ladoNativeHostKeepPaths(cfg)` 한 필드, i18n 10개 로케일의 `lado.settings.claudeChrome.hostBroken`·`hostBrokenHint`·`desktopHost`·`desktopHostHint` 키(`lado.settings.claudeChrome.ladoWorkersHint` 바로 뒤), AGENTS.md 하드 규칙과 CLAUDE.md 'App state lives under ~/.ao only' 의 두 Anthropic native host 매니페스트 읽기 예외 문장이다. 다음 동기화에서 `daemon.go` 를 upstream 쪽으로 고르면 그 필드가 빠져, 세션 홈 정리가 매니페스트가 가리키는 홈을 다시 지우고 `@browser` 연결이 끊긴다(테스트는 nil 을 '보호 없음' 으로 받아 실패하지 않는다). 진단·보호 코드 자체(`service/ladochrome/nativehost*.go`, `service/ladosetup/home.go`, `daemon/lado_setup_wiring.go`·`lado_chrome_wiring.go`, `controllers/lado_chrome*.go`)는 모두 LADO 전용 파일이다.

89행은 #186(PR #206)이 더했다. 다음 동기화에서 `service/chat/service.go` `Send` 의 두 훅 줄 — `!restarting` 아래 `wakeForAutoClear`(계정 이동 확인 앞)와 라이브 컨트롤러 분기의 `tryAutoClearSend` — 이 빠지면 자동 정리가 조용히 꺼진다(테스트 TestAutoClear* 가 실패로 잡는다). 프런트 공유 파일은 `ChatWorkspace.tsx` 의 `useContextClearAction`·`ContextClearButton` 두 자리(미터 옆·composer 설정 칸)와 비활성 이유, `ChatComposer.tsx` 의 `clearMemo`·`clearError`·`onClearNoticeReset` props 와 `clear-error` 알림, `ChatTimelineItems.tsx` `ContextClearedMarker` 의 `auto`, `types/conversation.ts` 의 `isAutoContextClear`, 10개 로케일의 `chat.clear.*` 6개·`lado.project.autoClear*` 11개 키다. `ContextMeter.tsx` 는 고치지 않았다.

90행은 #191(PR #205)이 더했다. 다음 동기화에서 이 공유 파일들을 upstream 쪽으로 고르면 아래 훅 줄이 남았는지 본다. `service/report/service.go`·`cli/report.go`·`dto.go` 의 필드가 빠지면 LADO 파일(`service_lado_questions.go`, `report_lado_question.go`)이나 daemon 이 컴파일되지 않아 바로 드러난다. 그러나 `daemon/daemon.go` 의 `reportsvc.Deps` 에서 `Questions: ladoAsk` 만 빠지면 빌드는 되고 질문을 붙인 done 보고가 모두 `INVALID_REPORT_QUESTIONS` 로 거절된다. `TestLadoAskReportQuestionWiring` 은 `wireLadoAsk` 의 결과가 `Deps.Questions` 로 동작하는지만 보고 `Run` 의 이 줄은 보지 않으므로, 이 줄은 diff 로 본다(`wireLadoAsk` 는 `reportsvc.New` 앞에 있어야 컴파일된다).

- `service/report/service.go`: `CreateInput.Questions`, `Deps.Questions`, 필드 `questions`, `New` 의 `questions: d.Questions`, `Create` 의 `s.createReport(ctx, session, rec, input.Questions)`.
- `storage/sqlite/store/report_store.go`: `CreateReport` 가 `insertReportTx` 를 부른다. upstream 이 보고 insert 를 바꾸면 그 몸통을 `insertReportTx` 에 옮긴다.
- `cli/report.go`: `--question` 플래그, `validateReportQuestions` 한 줄, 요청의 `Questions`.
- `httpd/controllers/dto.go`·`reports.go`: `CreateReportRequest.Questions` 와 `Questions: req.Questions`.
- `skillassets/using-ao/commands/report.md`: 사용법 줄의 `[--question <text>]...` 와 `--question` 단락.
- i18n 10개 로케일: `lado.ask.openCount` 바로 뒤의 `nonBlockingTitle`·`nonBlockingCount`·`openSession`·`openTask`·`answerOrchestratorLabel`·`answerOrchestrator`·`close`·`closedAnsweredOrchestrator`.

91행은 #187(PR #209)이 더했다. 다음 동기화에서 아래 공유 파일을 upstream 쪽으로 고르면 훅이 남았는지 본다. manager.go 두 줄이 빠지면 LADO 워커가 오케스트레이터·사람 세션과 같은 AO 프롬프트를 다시 받고(테스트 `TestLadoWorkerPromptKeepsWhatEachRoleUses` 가 잡는다), i18n 키가 빠지면 흡수 화면에 키 이름이 보인다.

- `session_manager/manager.go`: `buildSystemPrompt` 끝의 `ladoRole := m.ladoWorkerPromptRole(ctx, kind, sessionID)` 와 반환 `ladoTrimWorkerPrompt(buildSystemPromptText(cfg), ladoRole)`(본문 `lado_worker_prompt.go`).
- i18n 10개 로케일: `lado.setup.reason.autoMemory`·`lado.setup.reason.notAdoptedStaysOut` 키와 `lado.setup.reason.pluginsStay` 끝 문장.

92행은 #192(PR #207)가 더했다. 다음 동기화에서 이 공유 파일들을 upstream 쪽으로 고르면 아래 훅 줄이 남았는지 본다. `service/report/service.go` 의 `Deps.CheckNote` 가 빠지면 daemon 이 컴파일되지 않아 바로 드러난다. 그러나 `daemon/daemon.go` 의 `reportsvc.Deps` 에서 `CheckNote: ladoAsk.CheckReport` 만 빠지면 빌드는 되고 질문 형식 검사가 조용히 꺼진다. `TestLadoAskQuestionCheckWiring` 은 `wireLadoAsk` 의 결과가 `Deps.CheckNote` 로 동작하는지만 보고 `Run` 의 이 줄은 보지 않으므로, 이 줄은 diff 로 본다.

- `service/report/service.go`: `Deps.CheckNote`, 필드 `checkNote`, `New` 의 `checkNote: d.CheckNote`, `Create` 에서 worker·bot 거절 뒤·`createReport` 앞의 `if s.checkNote != nil` 덩어리(오류는 감싸지 않고 그대로 돌려준다).
- `daemon/daemon.go`: `reportsvc.Deps` 의 `CheckNote: ladoAsk.CheckReport` 한 줄.
- `lifecycle/reactions.go`: `reviewThreadResolveInstructions` 의 resolve-comments 실패 안내 `ao report --stuck --note "<PR URL> <thread id...>: <error>"`(upstream 이 이 문구를 바꾸면 `review_resolve_message_test.go` 가 잡는다).
- `ChatTimelineItems.tsx`: `ApprovalCard` 맨 위 문장 `detail?.reason ?? (headline.source === "purpose" ? headline.purpose : undefined) ?? approvalPrompt(subjectKind)`, 그 아래 `data-lado-approval-headline` 줄, `ResolvedApprovalRow` 아래 `data-lado-approval-purpose` 줄. 계산과 문구는 `lib/lado-approval-headline.ts`.
- i18n 10개 로케일: `lado.approvalHeadline.command`·`edit`·`read`·`fetch`·`mcp`, `lado.ask.risky`·`background`·`fullText`·`copyFullText`·`copied`.

93행은 #188(PR #208)이 더했다. 공유 파일은 i18n 10개 로케일의 키뿐이다. `lado.stageAgents.judgeNote` 바로 뒤의 `lado.stageAgents.stage.garden`·`inherit.garden`·`gardenTitle`·`gardenNote` 4개와, `lado.knowledge.garden.hours_other` 바로 뒤의 `staleRatio`·`staleRatioHint`·`percentOfNotes`·`cooldown`·`cooldownHint`·`hold.title`·`hold.hint`·`hold.until`·`hold.reason.*` 4개·`days_one`·`days_other` 14개다. 다음 동기화에서 i18n 충돌 덩어리를 upstream 쪽으로 고를 때 이 키들이 남았는지 본다. 보류·목차 축약·garden 단계 코드(`domain/lado_knowledge*.go`·`lado_stage_agent.go`, `service/ladoknowledge/garden*.go`, `service/ladotask/garden.go`, `service/ladostage/service.go`, LADO 마이그레이션 `0040_lado_garden_stage.sql`, `controllers/lado_knowledge_garden*.go`·`lado_stage_agents_dto.go`)는 모두 LADO 전용 파일이다.

94행은 #189(PR #210)가 더했다. 공유 파일은 `daemon/daemon.go` 의 세 줄이다. `wireLadoGate(...)` 호출의 `cfg.DataDir` 인자가 빠지면 `lado_wiring.go` 와 맞지 않아 daemon 이 컴파일되지 않아 바로 드러난다. 그러나 `ladoBrowserDone := startLadoBrowser(ctx, cfg, store, log)` 시작 줄과 `<-ladoBrowserDone` 대기 줄이 함께 빠지면 빌드는 되고, 내장 스킬 `<data>/lado/skills/lado-browser/SKILL.md` 가 쓰이지 않으며 끝난 세션의 브라우저 폴더 정리가 조용히 멈춘다(워커 지시문의 스킬 경로가 빈 파일을 가리킨다). 다음 동기화에서 daemon.go 충돌 덩어리를 upstream 쪽으로 고를 때 이 줄들이 남았는지 본다. 격리 실행 계획·정리기·CLI·지시문 코드(`domain/lado_browser.go`, `service/ladobrowser/`, `cli/lado_browser.go`, `session_manager/lado_worker_env.go`, `ladotask/plan_text_browser.go`, `ladoqueue/verify_skill.go`, `daemon/lado_browser_wiring.go`)는 모두 LADO 전용 파일이다.

95행은 #196(PR #215)이 더했다(TDD §5.17). 판정·설정·기록 코드(`internal/ladoroutine/`, `domain/lado_routine.go`, `store/lado_routine_store.go`, LADO 마이그레이션 `0041_lado_routine.sql`, `controllers/lado_routine.go`, `claudeacp/lado_routine.go`, `codexappserver/lado_routine.go`, `session_manager/lado_worker_env.go`, `daemon/lado_routine_wiring.go`, `lib/lado-routine.ts`, `LadoRoutineSection.tsx`)는 모두 LADO 전용 파일이고, 공유 파일에는 선택 필드와 한두 줄 훅만 있다. **아래 줄은 빠져도 빌드되고 오류도 없다.** 자동 허용이 조용히 꺼져 전부 사람에게 갈 뿐이다. 다음 동기화에서 충돌 덩어리를 upstream 쪽으로 고를 때 하나씩 남았는지 본다:
- `claudeacp/driver.go`: `New` 의 `SessionPermissionHook: ladoRoutinePermissionHook`. 빠지면 Claude 워커가 모두 묻는다.
- `acp/driver.go`: 대화를 만드는 세 곳의 `conv.setPermissionHook(d.sessionPermissionHook(launchCfg))`. 하나가 빠지면 그 길(새 세션·이어 붙이기·재개)로 연 워커만 묻는다. `acp/client.go` 의 훅 호출은 반드시 읽기 전용 정책과 `PermissionPolicy` 뒤에 둔다. 앞으로 가면 차단보다 앞서 허용한다.
- `registry/registry.go`: `codexDriver.SetLadoRoutine(ladoroutine.ForLaunch)`. 빠지면 Codex 워커가 모두 묻는다. `codexappserver/driver.go` 의 `routine.observe`·`routine.wrap`·`conv.ladoRoutine.set` 도 같다.
- `daemon/daemon.go`: `wireLadoRoutine(store, cfg.Port)`(빠지면 자동 허용 기록이 남지 않고, 데몬 포트를 몰라 `ao lado browser` 의 주소가 모두 묻는다. 드라이버를 만들기 전에 둔다), `setLadoRoutineBoundPort(srv.Addr())`(빠지면 설정 포트를 다른 프로세스가 쥐었을 때 데몬의 실제 포트가 열린다), `wireLadoRoutineSettings(wiredSessMgr, store, log)`(빠지면 어떤 워커도 자동 허용을 받지 못한다), `startLadoRoutinePrune(...)` 과 `<-ladoRoutineDone`(빠지면 30일 지난 기록이 지워지지 않는다).

`registry_test.go`·`daemon/lado_routine_wiring_test.go` 가 함수의 동작은 고정하지만 `daemon.go` 에서 부르는 줄은 눈으로 본다. `acp/conversation.go` 의 `applyTurnSettings` 와 `ladosetup/home.go` 는 고치지 않았다([lado-routine-bypass.md](lado-routine-bypass.md)).

96행은 #193(PR #217)이 더했다. 공유 파일은 다음과 같다. `session_manager/manager.go` 의 `ladoBrowserSettings` 필드가 빠지면 `lado_launch_env.go` 가 컴파일되지 않아 바로 드러난다. `preload.ts` 의 `lado.presence.changeBrowserRoles`(채널 상수·타입 import 포함)와 `bridge.ts`·`src/renderer/test/setup.ts`·`e2e/support/fake-bridge.ts` 스텁 한 줄씩, `useLado.ts` 의 `useUpdateLadoBrowserRoles` 는 빠지면 타입 검사에서 드러난다. `scripts/sync-tray-catalog.mjs` 의 `KEYS` 에서 `lado.presence.browserRoles.*` 7개가 빠지면 다시 만든 `tray-catalog.generated.ts` 에 확인 창 문구가 없어 `main/lado-presence.ts` 타입 검사가 실패한다. i18n 10개 로케일은 파일 끝의 `lado.presence.browserRoles.*` 7개와 `lado.project.browser.*` 6개다. 다음 동기화에서 i18n 충돌 덩어리를 upstream 쪽으로 고를 때 이 키들이 남았는지 본다. `lado_migrate_orchestrator_auto_clear_test.go` 는 자동 정리 열 세 개가 표의 맨 끝이 아니라 이어서 있는지를 본다. 뒤 마이그레이션이 같은 표에 열을 더해도 되게 하려는 것이다. 역할 설정 코드(`domain/lado_browser.go`, `session_manager/lado_launch_env.go`·`lado_worker_env.go`, `ladotask/plan_text_browser.go`, `ladoqueue/verify_skill.go`, `daemon/lado_browser_wiring.go`·`lado_wiring.go`, `main/lado-presence.ts`)는 모두 LADO 전용 파일이다. 그중 `lado_wiring.go` 의 `wireLadoBrowserSettings(sessions, store)` 줄이 빠지면 빌드는 되고 세션의 `AO_LADO_BROWSER` 가 설정을 조용히 무시한다. `TestWireLadoInstallsTheBrowserRoleSettings` 가 이것을 잡는다.

97행은 #216(PR #221)이 더했다(TDD §5.3). 공유 파일은 `session_manager/manager.go` 하나다. `KillResult` 의 `FailedStage KillStage` 필드가 빠지면 `lado_kill_stage.go` 와 `ladoqueue/finished.go` 가 컴파일되지 않아 바로 드러난다. `kill` 의 오류 반환 20줄(#214 에서 upstream 이 더한 `EndSubagents`·`reposWithCleanup` 두 줄 포함)은 **하나씩 빠져도 빌드되고 오류도 없다.** `return killFailed(<단계>, <오류>)` 가 upstream 의 `return KillResult{}, <오류>` 로 돌아가면 닫기는 그대로 되고 그 단계의 로그가 `stage=unknown` 이 될 뿐이다. 다음 동기화에서 `kill` 의 충돌 덩어리를 upstream 쪽으로 고르거나 upstream 이 `kill` 에 오류 반환을 더하면 `grep -c 'return killFailed(' backend/internal/session_manager/manager.go` 가 20(더한 만큼 더)인지 본다. 다시 닫는 코드(`ladoqueue/finished.go`, `domain/lado_finished.go`, `store/lado_parts_store.go`)는 모두 LADO 전용 파일이다.

98행은 #222(PR #223)가 더했다(TDD §10). upstream 동기화 뒤로 main 의 Windows CI 가 계속 실패했는데 PR 에서는 Windows 작업이 돌지 않아 보이지 않았다. 다음 동기화에서 볼 자리는 두 곳이다. `ci.yml` 의 `windows`·`native` 입력에 붙은 저장소 조건은 충돌 덩어리를 upstream 쪽으로 고르면 사라지고, 그러면 `config` 작업의 `scripts/ci-lanes.test.mjs` 가 실패한다. 그 테스트까지 upstream 쪽으로 덮으면 조용히 옛 동작으로 돌아가므로 두 파일을 함께 본다. `cli/serve.go`·`bot_test.go`·`dto_drift_e2e_test.go`·`botrepos/workspace_test.go` 는 `b42a38e0ad` 를 그대로 가져온 것이라 upstream 쪽을 받으면 된다. `botrepos` 는 #251 에서 upstream 이 봇을 없애며(#10732) 지웠으므로 98행은 같은 `windows-workspace` 작업이 시험하는 `internal/adapters/workspace/...` 의 정리 시험으로 바꿨다. 보호의 Git Bash 경로 해석(`cli/lado_push_guard.go`)은 LADO 전용 파일이다.

103행은 #162(PR #229)가 더했다. 공유 파일은 `settings/harness/HarnessConnectorsPanel.tsx` 와 그 테스트다. upstream 이 이 패널을 고쳐 충돌하면 upstream 쪽을 고른 뒤 import 두 줄, 두 분기 앞의 `<LadoAdoptedServers …/>`, 파일 끝의 LADO 컴포넌트를 다시 붙이고 이 행의 명령으로 본다. 원격 MCP 로그인 공유는 CI 가 재지 않는다(`ladosetup/mcp_login_probe_test.go` 는 `AO_LADO_SETUP_PROBE=1` 일 때만 돎). Claude CLI 를 올린 뒤 손으로 다시 잰다([upstream-overlap.md](upstream-overlap.md) 3.1절).

104행은 #161(PR #228)이 더했다([upstream-overlap.md](upstream-overlap.md) §1.4). 공유 파일은 두 가지다. `service/agentaccounts/service.go` 의 `LaunchTarget` 이 빠지면 `daemon/lado_watch_wiring.go` 의 컴파일 단언(`_ ladowatch.LaunchTargets = (*agentaccounts.Service)(nil)`)이 실패해 바로 드러난다. 그러나 upstream 이 `HandoffTarget` 의 고르기를 바꾸고 충돌 덩어리를 upstream 쪽으로 고르면, `HandoffTarget` 이 `handoffRoom`·`mostRoom` 을 더는 부르지 않아도 빌드는 되고 두 이동이 다른 규칙으로 계정을 고른다. 그래서 `s.handoffRoom(ctx` 호출이 두 개인지 grep 으로 본다. `daemon/daemon.go` 의 `handoff: settingsSvc` 한 항목은 **빠져도 빌드되고 오류도 없다.** 설정이 켜져 있어도 새 워커가 한도 리셋까지 기다릴 뿐이라 `TestDaemonGivesLadoTheAccountMoveSetting` 이 그 줄을 본다.

105행은 #232(PR #233)가 더했다. 공유 파일은 `acp/client.go`·`acp/permissions_test.go`·`claudeacp/driver_test.go` 다. upstream `5d9f2e5d09` 를 미리 가져온 것이라 다음 동기화 때 그 커밋이 범위에 들어오면 upstream 쪽을 받고 포크 훅 블록만 다시 넣는다("미리 가져온 upstream 커밋" 절). #251 에서 그 커밋이 범위에 들어와 그렇게 했다. 포크 회귀 테스트는 `acp/lado_permission_merge_test.go` 와 `claudeacp/lado_permission_wire_test.go`(가짜 어댑터가 0.118.0 모양의 축약 요청을 보냄)다. 실제 어댑터 확인 `TestLiveLadoClaudeRoutineAutoAllow`·`TestLiveLadoClaudeReviewerSubmitsGitLabBatch` 는 `AO_LIVE_CLAUDE_ACP=1` 일 때만 돌아 CI 가 재지 않는다. Claude 어댑터를 올린 뒤 손으로 다시 돌린다. 위 두 요약의 행 수에는 들지 않는다.

106행은 #236(PR #238)가 더했다([adr/0027](adr/0027-skill-use-and-upkeep.md)). 공유 파일은 `daemon/daemon.go`(APIDeps 의 `LadoSkills: lado.skills` 한 줄), `httpd/api.go`(`LadoSkills` 필드, 컨트롤러 필드와 그 생성, `Register` 한 줄), `frontend/scripts/sync-tray-catalog.mjs` 의 KEYS 다섯 줄, i18n JSON 10개, 훅 `useLadoSkillUse.ts`·`useLadoSkillNotes.ts` 다. upstream 이 `api.go` 의 deps·컨트롤러 목록을 고쳐 충돌하면 upstream 쪽을 받고 세 줄을 다시 넣는다. 등록이 빠지면 `TestLadoSkillWiring`(`daemon/lado_skill_wiring_test.go`, 참조 목록·증거 보고·주기 훅·API 네 연결)이 실패한다. 대화 기록 형식은 Claude·Codex 가 바꾸면 읽음을 놓칠 수 있는데 CI 가 실제 기록으로 재지 않는다: 동기화 뒤 스킬을 지정한 작업 하나를 돌려 스킬 사용 블록에 read 가 나오는지 본다. 위 두 요약의 행 수에는 들지 않는다.

107행은 #237(PR #240)이 더했다([adr/0028](adr/0028-skill-proposals.md)). 공유 파일은 `daemon/daemon.go`(`wireLadoSkillProposals` 한 줄, `ladoSkillProposals.Start(ctx)`, APIDeps 의 `LadoSkillProposals` 한 항목, 종료 때 `ladoSkillProposals.Wait()`), `httpd/api.go`(`LadoSkillProposals` 필드, 컨트롤러 필드 `ladoSkillProp` 와 그 생성, `Register` 한 줄), i18n JSON 10개, 훅 `useLadoSkillProposals.ts` 다. upstream 이 `api.go` 의 deps·컨트롤러 목록이나 `daemon.go` 의 시작·종료 순서를 고쳐 충돌하면 upstream 쪽을 받고 이 줄들을 다시 넣는다. 등록이 빠지면 `TestLadoSkillProposalWiring`(GitHub·GitLab 에서 실행 → 승인이 이슈 하나·계획 요청 하나, 두 번째 승인 409)과 `TestLadoSkillProposalDaemonWiring` 이 실패한다. 모델 호출은 기본으로 꺼져 있어 CI 가 실제 모델 응답으로 재지 않는다: 동기화 뒤 켜려면 ADR 0028 의 "Test before turning it on" 절차를 따른다. 위 두 요약의 행 수에는 들지 않는다.

108행은 #239(PR #241)가 더했다([adr/0029](adr/0029-workspace-skills.md)). 공유 파일은 i18n JSON 10개(저장소별 스킬 카드·저장소 미정·모호한 이름 경고의 문구)와 훅 `useLadoSkillNotes.ts`(정리 작업 요청의 `repo`)다. upstream 이 이 파일을 고쳐 충돌하면 upstream 쪽을 받고 LADO 키와 `repo` 인자를 다시 넣는다. 배선이 빠지면 `TestLadoSkillWorkspaceWiring`(`daemon/lado_skill_workspace_wiring_test.go`: 보고의 저장소 배치, 저장소별 PR 정산, 저장소를 고른 정리 작업 이슈, 파트 리뷰어 지시문의 저장소 범위)이 실패한다. 루트 폴더에서 띄운 Claude Code 가 자식 저장소 스킬을 어떤 꼴로 부르는지는 CI 가 실제 기록으로 재지 않는다(2.1.353 은 이름만 불렀고 `back:verify` 꼴은 없었다): Claude Code 를 올린 뒤 workspace 작업 하나를 돌려 스킬 사용 블록에 read 가 나오는지 본다. 위 두 요약의 행 수에는 들지 않는다.

109행은 #224(PR #244)가 더했다. 공유 파일은 `queries/sessions.sql`(끝난 세션 본문을 비우는 CASE 두 줄, `ListLiveSessions`·`GetSessionPrompts`), `queries/usage.sql`, `store/session_store.go`·`usage_store.go`, `controllers/sessions.go`(`withOmittedPrompts` 한 줄), `session_manager/manager.go`(`restoreAllSession` 앞 다시 읽기), `daemon/daemon.go`·`lifecycle_wiring.go`(`ladoLiveSessions(...)` 인자 다섯 곳과 newDaemonLogger 두 줄), observe/usage 의 `coordinator.go`·`ingestor.go`·`sqlite_source.go`, `service/usage/collector.go`(`ReconcileSources` 끝 한 줄), `frontend/src/main.ts`(유지 모드 시작 두 줄)다. upstream 이 세션 쿼리의 열 목록을 바꾸면 upstream 쪽을 받은 뒤 CASE 두 줄을 다시 넣고 `npm run sqlc` 로 다시 만든다. 관찰자 생성자 이름이 바뀌어 배선을 찾지 못하면 `TestLadoLiveSessionsWiring` 이 실패한다. 부하 숫자(쉬는 10분 CPU·rchar, `/api/v1/sessions` 중앙값)는 CI 가 재지 않는다. 격리 랩의 합성 DB(세션 약 4,000·살아 있는 세션 14)로 잰 전후 값은 PR 본문에 있다. 유지 모드 데몬의 panic 이 stderr 로 가는지(SIGABRT 덤프)도 손으로 확인했다.

110행은 #249(PR #254)가 더했다(TDD §5.19). 판정·정리·루프는 LADO 파일(`service/ladoreap/`, `domain/lado_worker_env.go`, `session_manager/lado_reap_guard.go`·`lado_worker_env.go`·`lado_setup_home.go`, `lifecycle/lado_session_ended.go`, `daemon/lado_reap_wiring.go`)에 있다. 공유 파일은 네 가지다. `session_manager/manager.go` 의 `ladoOwnerKey` 필드가 빠지면 `lado_worker_env.go` 가 컴파일되지 않고, `lifecycle/manager.go` 의 `ladoSessionEnded` 필드가 빠지면 `lado_session_ended.go` 가 컴파일되지 않아 바로 드러난다. 그러나 `lifecycle/manager.go` `reapSessionContainers` 첫 줄의 `m.notifyLadoSessionEnded(id)`(컨테이너 리퍼가 없을 때의 return 보다 앞)가 빠지면 종료 알림이 오지 않아 남은 프로세스가 10분 주기에서야 정리되고 `TestMarkTerminatedNotifiesLadoSessionEnded` 만 실패한다. `daemon/daemon.go` 의 세 자리 — `caller.ShellTerminalEnv` 옆의 `os.Unsetenv(domain.LadoOwnerEnv)`, `wireLadoRoutineSettings` 뒤(`ReconcileStartupSafety`·API 앞)의 `wireLadoReap(...)`, `startLadoBrowser` 뒤의 `ladoReap.Start(ctx)` 와 종료 때 `<-ladoReapDone` — 가 빠지면 표식도 정리도 없이 조용히 꺼진다(주석 `LADO fork ... (issue #249)`). `sessionenv.go` `SessionVars` 의 `"AO_LADO_OWNER"` 가 빠지면 `TestScrubForDaemonDropsLadoOwnerMark` 가 실패한다. upstream 이 `persistenthost` 나 tmux `Destroy` 에서 자손을 스스로 끝내게 되더라도 이 정리는 그대로 둔다(데몬이 꺼진 동안 끝난 세션을 다룬다). 격리 데몬 확인(setsid 서버가 kill 요청 9.1초 뒤 SIGTERM 으로 끝나고 무관한 서버·다른 설치 키 서버는 남음, 유휴 CPU)은 PR 본문에 있다.

111행은 #246(PR #252)가 더했다. 공유 파일은 `controllers/sessions.go`(`latestMessageLine` 본문 한 줄)뿐이고, 규칙은 `lado_latest_message.go` 의 `ladoLatestMessageLine` 이 줄 단위로, 긴 줄은 1KiB 부터 두 배로 늘리는 창으로 읽어 한 줄이 정해지는 만큼만 처리한다. `lado_latest_message_test.go` 의 `oldLatestMessageLine` 은 #244 때의 규칙을 그대로 옮긴 기준이라 upstream 이 규칙을 바꾸면 그 기준도 함께 바꾼다. 같은 값을 내는지는 `TestLadoLatestMessageLineMatchesOldRule`(창 경계에 걸친 여러 바이트 글자·강조·제어 문자·잘못된 UTF-8·159~163자 줄·고정 시드 무작위 입력)과 `FuzzLadoLatestMessageLine` 이, 1MiB 한 줄의 할당이 64KiB 아래인지는 `TestLadoMessageLineAllocationBound` 가 본다. 목록 속도(`/api/v1/sessions` 중앙값)는 CI 가 재지 않는다. #224 랩(세션 4,000·살아 있는 세션 14)으로 잰 전후 값, 응답 4,000행의 latestMessage 비교와 pprof 로 잰 남은 원인별 시간은 PR 본문에 있다.

112행은 #255(PR #256)가 더했다([adr/0029](adr/0029-workspace-skills.md), TDD §5.4·§7.5). 판정과 표시는 LADO 파일(`controllers/lado_queue_dto.go`·`lado_queue.go` 의 `guessedPrRepo`, `components/lado/lado-task-status.ts` 의 `ladoRunRepository`, `LadoTaskDialog.tsx`)에 있다. 규칙은 저장소 스킬 `.agents/skills/lado-workspace-runs/SKILL.md` 에 있다. 공유 파일은 i18n JSON 10개(`lado.view.guessedRepo`·`lado.view.guessedRepoHint`)와 `.gitignore` 의 허용 두 줄이다. upstream 이 i18n 을 고쳐 충돌하면 upstream 쪽을 받고 두 키를 다시 넣는다. 키가 빠지면 `renderer-coverage.test.ts` 와 `LadoTaskDialog.test.tsx` 가 실패한다. `.gitignore` 의 두 줄이 빠지면 시험은 실패하지 않고 스킬 본문만 추적되지 않는다. `git ls-files .agents/skills/lado-workspace-runs/SKILL.md` 로 확인한다. 짐작이 판단으로 새지 않는지는 명령의 고정 시험 네 개가 본다. 격리 데몬·dev-web 의 세 화면(짐작만, PR 이 다른 저장소, 단일 저장소)은 PR 본문에 있다. 위 두 요약의 행 수에는 들지 않는다.

113행은 #248(PR #259)이 더했다([adr/0030](adr/0030-lado-worker-cpu-priority.md)). 공유 파일의 훅은 세 줄이다: `persistenthost/command.go` `RunCommand` 의 `applyLadoLowPriority(ctx, cfg)`(`cfg.Env` 를 만들기 전), `cli/agent_process.go` supervise 명령의 `ladopriority.ApplyFromEnv` 블록(자식을 만들기 전), `daemon/daemon.go` 의 `wireLadoLowPriority(wiredSessMgr, store, log)`. 그 밖에 `session_manager/manager.go` 의 필드 한 줄, i18n JSON 10개의 `lado.runs.lowerWorkerPriority`·`lowerWorkerPriorityHint` 두 키, `RunsSection.tsx` 의 스위치 행이다. **훅 줄이 빠져도 빌드는 되고 기능만 조용히 꺼진다**(워커가 보통 우선순위로 돈다). 다음 동기화에서 upstream 이 `RunCommand` 나 supervise 명령을 바꾸면 두 호출을 같은 자리(에이전트를 시작하기 전)에 다시 넣고 이 행의 명령으로 본다. daemon.go 의 줄이 빠지면 `TestDaemonWiresTheLadoWorkerPriority` 가, 두 호출이 빠지면 `TestMarkedHostLowersTheProviderAndLogsIt`·`TestAgentProcessSuperviseLowersALadoWorker` 가 실패한다. `ladopriority` 의 테스트는 busctl 을 바꿔 끼워 사용자 systemd 없이 돈다. persistenthost·cli 의 두 테스트는 실제 `ApplyFromEnv` 를 불러, Linux 에서 사용자 버스가 있으면 실제 `ao_lado_workers.slice` 와 scope 를 만들고(프로세스가 끝나면 scope 는 사라진다), 버스가 없어 옮기지 못해도 nice 만 본다.

114행은 #253(PR #260)이 더했다([adr/0031](adr/0031-slack-connector.md), TDD §5.21, [slack-connector.md](slack-connector.md)). 받는 세션·슬랙 로그인·중계 정책·초안은 LADO 파일(`service/connectors/lado_*.go`, `controllers/lado_connectors*.go`, `store/lado_connector_store.go`, `components/lado/LadoConnectorAccessDialog.tsx`·`LadoSlackAppFields.tsx`, `components/chat/LadoSlackDraftCard.tsx`, `hooks/useLadoConnectors.ts`)에 있고, upstream 공유 파일에는 호출 한 줄씩만 있다: `service/connectors` 의 `proxy.go`(`ForSession`·`admit`·`ServeProxy` 네 줄)·`oauth.go`·`probe.go`·`service.go`·`store.go`(`record.Lado` 한 필드)·`types.go`·`proposals.go`·`sources.go`, `daemon/connectors_wiring.go`(`wireLadoConnectorSessionKind`)·`daemon.go`(`SetLadoRecorder`), `httpd/api.go`·`controllers/connectors.go`·`dto.go`, `mcpserver/connectors.go`, `connector.md`, 화면의 `ConnectorDialog.tsx`·`ConnectorsSection.tsx`·`connectorCatalog.ts`·`ConnectorProposalDock.tsx`·`SessionChatSurface.tsx`, `preload.ts`·`bridge.ts`·`src/renderer/test/setup.ts`·`fake-bridge.ts`·`sync-tray-catalog.mjs`. upstream 이 이 파일들을 고쳐 충돌하면 upstream 쪽을 받고 그 줄들을 다시 넣는다. `record.Lado` 나 `ForSession`·`admit` 의 줄이 빠지면 빌드는 되지만 오케스트레이터만 받는 커넥터가 워커에게 가거나(admit) 아무에게도 가지 않는다(`SetLadoSessionKind`): `TestAnOrchestratorConnectorReachesOnlyOrchestrators`·`TestWireConnectorsGivesOrchestratorConnectorsOnlyToOrchestrators` 가 잡는다. `ServeProxy` 의 `ladoSlackRelay` 가 빠지면 슬랙 호출이 검사 없이 나가므로 `TestSlackRefusesWhatThePolicyDoesNotPassWithoutReachingSlack`·`TestASendBecomesADraftAndGoesOutOnceWithItsArgumentsAfterApproval` 이 실패한다. 슬랙 도구 이름·인자 이름·scope 는 `lado_slack_tools.go` 의 데이터뿐이고 ADR 0031 의 표에 미확인 항목이 있다. 실제 슬랙으로 표를 맞추는 일은 CI 가 하지 않는다(개발자 확인 절차는 slack-connector.md).

115행은 #257(PR #266)이 더했다([adr/0032](adr/0032-lado-heavy-runs.md), TDD §5.22). CPU 상한·차례·훅 가드는 LADO 파일(`ladoheavy/`, `ladopriority/cpulimit_*.go`·`slice_linux.go`, `cli/lado_heavy*.go`, `session_manager/lado_cpu_limit.go`·`lado_worker_env.go`, `daemon/lado_heavy_wiring.go`, `ladoqueue/prompt_heavy.go`·`deadline.go`, `ladowatch/watch.go`, `RunsSection.tsx`)에 있다. upstream 공유 파일에는 다음만 있다: `daemon/daemon.go` 의 `wireLadoHeavy(cfg, wiredSessMgr, store, log)` 한 줄(#251 부터 `NoteInterruptedWork` 바로 뒤), `session_manager/manager.go` 의 필드 `ladoCPULimit`·`ladoHeavy`(주석과 함께 6줄), `cli/hooks.go` 의 push 가드 줄 주석(#257 를 더했을 뿐 줄은 그대로다. 차례 검사는 `answerLadoPushGuard` 안에서 돈다), i18n JSON 10개의 `lado.runs.workerCpuLimit`·`workerCpuLimitHint`·`maxHeavyRuns`·`maxHeavyRunsHint`·`heavyAuto`·`heavyOff` 여섯 키. **daemon.go 의 줄이나 manager.go 의 필드가 빠져도 빌드는 되고, 워커가 상한도 차례도 없이 돈다.** `TestLadoDaemonWiresTheHeavyRuns` 가 daemon.go 의 줄과 두 setter, watch·queue 의 `HeavyRuns` 를 본다. upstream 이 `runHook` 의 push 가드 블록을 옮기면 `answerLadoPushGuard` 호출을 같은 자리에 다시 두고 `TestLadoHeavyHookRefusesOnlyAnExecutionWorker` 로 본다. 키가 빠지면 `renderer-coverage.test.ts` 와 `RunsSection.test.tsx` 가 실패한다. `TestLadoCPULimitBindsARealScope` 는 Linux 에서 사용자 버스가 있을 때만 실제 scope 의 `cpu.max` 를 보고, 없으면 건너뛴다. Windows 테스트(`cpulimit_windows_test.go`, `osproc_windows_test.go`)는 Windows 러너에서만 돈다. #264 는 LADO 파일만 바꿨다: `ladoheavy/scripts.go`·`gradle.go`, `cli/lado_heavy_scripts.go`, `session_manager/lado_gradle_daemon.go` 와 `lado_setup_home.go` 의 `applyLadoGradleDaemonEnv` 한 줄, `daemon/lado_gradle_sweep.go` 와 `lado_watch_wiring.go` 의 `gradle` 필드·`w.gradle.sweep(ctx)` 두 줄. 이 줄들이 빠져도 빌드는 된다. 그러면 워커의 Gradle 빌드가 scope 밖 데몬에 다시 붙거나 등록부 폴더가 쌓인다. `TestLadoDaemonWiresTheHeavyRuns`·`TestLadoGradleSweepRunsWithTheWatch`·`TestLadoCPULimitReachesChatAndTerminalSpawns` 가 이를 본다. cli 의 `^TestLadoHeavy` 는 `TestLadoHeavyScripts*` 를, ladoqueue 의 `TestLadoHeavyParagraph*` 는 #264 의 지시문 문장을 함께 본다.

116~118행은 #251(PR #269)이 더했다. upstream 이 충돌 없이 바꿔 LADO 가 꺼질 수 있던 자리다. 116행: `claudecode/hooks.go` `GetAgentHooks` 의 `ladoChatHooks` 한 줄이 빠지면 채팅 LADO 세션의 가드 다섯(계획 워커 읽기 전용, push 차단, 자동화 워커, 이슈 쓰기, compact 재확인)이 빌드와 단위 테스트를 통과한 채 모두 꺼진다. 테스트는 함수 반환값이 아니라 설치된 설정 파일을 읽는다. 117행: 새 라우트·서비스 입구 첫 줄의 `authorizeLado*` 가 빠지면 LADO 워커가 승인 밖에서 다시 돈다. 118행: `session_manager/lado_gate.go` `ladoMadeSpawn` 조건과 `lado_orchestrator_mode.go` 의 `LoadOrchestratorMode` 가 빠지면 LADO 워커가 앱 기본 권한·모델로 시작하거나 저장값이 v2 인 설치가 V2 로 돈다.

119행은 #267(PR #274)이 더했다(TDD §3.2·§3.3). 판정·읽기·알림은 LADO 파일(`domain/lado_merge_verdict.go`, `service/ladomergeverdict/`, `store/lado_merge_verdict_store.go`, `service/session/lado_merge_verdict.go`, `lifecycle/lado_merge_verdict.go`, `daemon/lado_merge_verdict_wiring.go`, `components/lado/lado-merge-hold.ts`)에 있다. upstream 공유 파일에는 다음만 있다: `daemon/daemon.go` 의 setter 두 줄과 CDC 구독·시작·종료 줄, `lifecycle/manager.go` 의 필드 한 줄, `lifecycle/reactions.go` `ApplySCMObservation` 의 세 줄, `service/session/service.go` 의 `buildSession` 낮추기와 읽기, `domain/session.go` 의 필드·enum 값, 렌더러 표시 파일의 선택 인자 `ladoHold`, 모바일 네 파일, i18n JSON 10개의 `lado.reason.db_change_pending`·`merge_state_unreadable` 두 키. **daemon.go 의 setter 나 구독 줄, reactions.go 의 세 줄이 빠져도 빌드는 되고, 병합할 수 없는 LADO 세션이 다시 병합 가능으로 보이거나 알림을 받는다.** `TestDaemonKeepsLadoSyncWiring` 이 daemon.go 의 세 줄을, `TestReadyToMergeFollowsLadoVerdict` 가 reactions.go 를, `TestListLowersMergeableLadoSessionsThatAreNotReady` 가 service.go 를 본다. upstream 이 `DeriveKanbanPresentation` 의 열이나 문구를 바꾸면 `ladoMergeHeld` 의 낮추기 대상(`ready`, `mergeable`·`approved`, `Mergeable`·`Approved`)을 맞춘다. 판정 읽기의 SQL 왕복은 세션 수와 무관하다(`TestLadoMergeVerdictReadsAreBatched`, `BenchmarkLadoMergeVerdicts` 200세션 약 3.3ms).

120행은 #282(PR #284)이 더했다(TDD §1.2, [adr/0034](adr/0034-send-refund-gate.md)). 판정·허락·확인 창·카드는 LADO 파일(`backend/internal/ladosend/`, `service/ladosendpermit/`, `httpd/controllers/lado_send_permit*.go`, `specgen/lado_send_permit_operations.go`, `daemon/lado_send_permit_wiring.go`, `cli/lado_send_gate.go`·`lado_send_permit.go`, `main/lado-presence.ts`, `components/chat/LadoSendPermitCard.tsx`, `components/lado/LadoAskPanel.tsx`)에 있다. upstream 공유 파일에는 다음만 있다: `cli/hooks.go` `runHook` 의 출력 보류 두 줄(`emitLadoCompactRecheck` 뒤)과 게이트 블록(LADO 블록 뒤, `emitArtifactNudge` 앞), `daemon/daemon.go` 의 `LadoSendPermits` 한 줄, `httpd/api.go` 의 필드·컨트롤러·`Register`, preload·bridge·테스트 가짜의 `approveSendPermit`, `sync-tray-catalog.mjs` 의 10키, `SessionChatSurface.tsx` 의 `composerDock` 한 조각, i18n JSON 10개의 26키, 새 훅 파일 `useLadoSendPermits.ts`. **hooks.go 의 게이트 블록이 빠지거나 upstream 이 `runHook` 의 블록 순서를 바꿔 게이트가 LADO 블록보다 앞에 오면 빌드는 되고, 전송·환불이 묻지 않고 실행되거나 앞 블록이 막은 호출에 JSON 이 둘 나간다.** `TestLadoSendGateReplay` 가 훅 전체 경로를, `TestLadoSendGateLeavesAnEarlierRefusal` 이 순서를, `TestLadoChatLaunchInstallsTheSendGate` 가 채팅 launch 의 matcher 없는 PreToolUse 를 본다. upstream 이 Claude Code 브라우저 도구(`mcp__claude-in-chrome__*`)나 앱 안 브라우저(`mcp__ao__browser`)의 입력·결과 모양을 바꾸면 `ladosend` 의 판독기 테스트(`TestObserveChromeShapes`·`TestObserveAppShapes`)를 그 모양으로 다시 맞춘다. 위 두 요약의 행 수에는 들지 않는다.

121행은 #280(PR #287)이 더했다(TDD §5.23, [adr/0035](adr/0035-my-turn.md)). 판정·목록·측정·화면은 LADO 파일(`domain/lado_turn.go`·`lado_ask_question.go`, `service/ladoturn/`, `service/ladodecision/`, `queries/lado_my_turn.sql`·`lado_decision_metrics.sql`, `httpd/controllers/lado_my_turn*.go`·`lado_decision_metrics*.go`, `specgen/lado_my_turn_operations.go`, `daemon/lado_my_turn_wiring.go`·`lado_decision_metrics_wiring.go`, `components/lado/LadoMyTurn*.tsx`, `lib/lado-turn.ts`·`lado-my-turn.ts`, `hooks/useLadoMyTurn.ts`, `routes/_shell.my-turn.tsx`)에 있다. upstream 공유 파일에는 다음만 있다: `daemon/daemon.go` 의 `LadoTurns`·`LadoDecisionMetrics` 두 줄, `httpd/api.go` 의 두 필드와 `LadoController` 리터럴의 `Turns`·`DecisionMetrics`, `CommandPalette.tsx` 의 `global-lado-my-turn` 항목과 건수 한 줄, `Sidebar.tsx`·`SidebarV2.tsx` 의 내 차례 항목, i18n JSON 10개의 51키. `specgen/build.go` 는 고치지 않았다: 작업 목록은 `specgen/lado_operations.go` 의 `slices.Concat` 에 `ladoMyTurnOperations()` 한 줄을 더했다. 생성된 `routeTree.gen.ts` 는 라우터 도구로 다시 만든다. **daemon.go 나 api.go 의 줄이 빠지면 빌드와 단위 테스트는 통과하고, 내 차례·측정 라우트가 501, 작업 카드와 세션 줄의 차례가 비고, 사이드바 건수가 0 으로 보인다.** 동기화 뒤 격리 데몬에서 `curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:$PORT/api/v1/lado/my-turn` 이 200 인지 본다. 사이드바 항목이 빠지면 `Sidebar.test.tsx`·`SidebarV2.test.tsx` 의 내 차례 시험이 실패한다. upstream 이 새 작업 상태나 이유 코드를 더하지는 않지만, LADO 쪽에서 더하면 `TestLadoTaskTurnCoversEveryCode` 가 TDD §5.23 의 고칠 곳을 가리킨다. 위 두 요약의 행 수에는 들지 않는다.

### 결과 값과 나빠짐

- 결과 값: `통과`, `실패(환경: <원인>)`, `실패`, `확인함(<캡처 파일>)`, `대체(<이전 동작 → 새 동작, 확인 값>)`, `병합 뒤 카나리 확인(C<n>)`, `해당 없음(<이유>)`.
- 나빠짐: 병합 전 `통과`·`확인함` 이던 행이 병합 뒤 `실패`·빈칸·`실패(환경)` 이 된 것. `실패(환경)` 은 원인이 병합 전과 같을 때만 나빠짐이 아니다. 나빠진 행이 하나라도 있으면 PR 을 열지 않는다.
- 캡처: `/var/tmp/ao-sync-lab/captures/before/<행 번호>*.png`, 병합 뒤는 같은 이름으로 `captures/after/` 에 둔다. 저장소에는 넣지 않는다.

### 확인 방법 규칙

- **Go 명령**: 행의 테스트 파일이 그 파일에만 있는 포크 파일이면 그 파일의 모든 `Test*` 를, upstream 공유 테스트 파일이면 포크가 더한 `Test*` 만 `-run '^(…)$'` 으로 적었다. 행이 `service/lado*` 패키지 전체를 가리키면 `-run` 없이 패키지를 돈다. 모두 `-count=1`, `-race` 없이 돈다. 표 안의 `\|` 는 Markdown 표 이스케이프이고, 복사용 원문은 아래 "행별 명령"에 있다.
- **프런트 명령**: `npm --prefix frontend test -- <파일>`(vitest, `vite.renderer.config.ts`), product-ui 는 `npm --prefix packages/product-ui test -- <파일>`.
- **병합으로 테스트가 지워지거나 옮겨지면** 그 파트가 커밋 본문에 `점검표: <기능> | 확인 방법 <옛 것> → <새 것>` 을 남기고, 통합이 확인 방법 열에 `병합 뒤: <새 명령>` 을 더한다.
- **측정 환경(#214)**: 병합 전·후 모두 Go 1.27.4, Node 24.21.0(`~/.nvm/versions/node/v24.21.0/bin`), `npm ci --ignore-scripts`(루트·frontend·packages/product-ui), `umask 022`, `TZ=UTC`(프런트), 따로 만든 `TMPDIR`. Orchestrator 세션의 환경 변수가 새는 테스트는 테스트 안에서 비운다. #130 때는 병합 전을 Go 1.27.1 로 쟀다.

### 점검표

| 행 | 묶음 | 기능 | PR | 확인 방법 | 병합 전 결과(origin/main 25105b1cc8) | 병합 뒤 결과(ba67de7) | 담당 파트 |
|---|---|---|---|---|---|---|---|
| 1 | 기반 | 포크 기본값 | #2 | `npm --prefix frontend test -- src/main/lado-fork-defaults.test.ts` | 통과 | 통과 | fe |
| 2 | 기반 | 로그인 시 시작 | #3 | `npm --prefix frontend test -- src/main/lado-autostart.test.ts` | 통과 | 통과 | fe |
| 3 | 기반 | 한국어 기본 | #7 | `npm --prefix frontend test -- src/main/lado-ui-locale.test.ts src/main/ui-settings.test.ts` | 통과 | 통과 | fe |
| 4 | 기반 | 한국어 기본 — 격리 앱 첫 화면 | #7 | 격리 앱(격리 절차 기록 › 격리 앱) 첫 화면을 연다 (캡처 `/var/tmp/ao-sync-lab/run-251/captures/r04*.png`, 실제 데이터라 저장소·PR 에 올리지 않는다) | 해당 없음(디스크가 모자라 병합 전 빌드의 격리는 건너뜀: 스냅숏은 병합 전 앱이 쓰던 실제 DB 그대로이고, 병합 전 동작은 #214 병합 뒤 값과 실사용으로 본다) | 확인함(r04-first.png: upstream 의 새 홈 화면에서 사이드바·버튼이 한국어. 첫 기동에 upstream 의 "병합 시 워커 세션 자동 보관" 안내 창이 떠 `확인` 으로 닫는다) | 통합 |
| 5 | 기반 | LADO 저장소 트랙·감사 로그 | #4 | `cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^(TestOpenAppliesLadoTrackInItsOwnVersionTable\|TestMigrateAppliesLadoTrackAfterUpstreamOnUpgrade\|TestReopenLeavesLadoTrackUnchanged\|TestReopenKeepsTheAuditLogAppendOnly\|TestOpenRecreatesLadoChangeTriggersAfterUpstream\|TestMigrateDropsLadoChangeTriggersBeforeUpstreamRebuilds\|TestLadoMigrateCreatesRuleTables\|TestLadoMigrateCreatesQueueTables\|TestLadoQueueMigrationRoundTrip\|TestLadoMigrateCreatesSetupTables\|TestLadoMigrateCreatesVerifyTables\|TestLadoVerifyTablesPublishExecutionEvents\|TestLadoMigrate0008DownRemovesWhatItAdded\|TestLadoMigrate0008SettlesEarlierExecutions)$'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestAppendLadoAuditEventChainsEachEntryToThePreviousOne\|TestAppendLadoAuditEventDefaultsAnEmptyPayloadToAnObject\|TestAppendLadoAuditEventRejectsIncompleteEvents\|TestLadoAuditEventsRefuseUpdatesAndDeletes\|TestVerifyLadoAuditChainFindsTheEntryAfterAnEdit\|TestAppendLadoAuditEventKeepsOneChainUnderConcurrentWriters)$'` | 통과 | 통과 | storage |
| 6 | 기반 | LADO 저장소 트랙 — 격리 데몬(lado_goose_db_version·감사 체인) | #4 | 격리 데몬(격리 절차 기록 › 격리 데몬)을 띄웠다 멈춘 뒤 사본에서 `lado_goose_db_version`·`goose_db_version` 을 읽고 "도구"의 감사 체인 임시 테스트로 `VerifyLadoAuditChain` 을 부른다 | 확인함(스냅숏: goose_db_version 333행·최고 20261216135312664, lado_goose_db_version 48행·최대 47, 감사 이벤트 17,806행) | 확인함(goose_db_version 368행·최고 20261227111242049 = 원본 새 35개 적용·빠진 것 0, lado_goose_db_version 49행·최대 48(#266 의 0048: 실제 앱이 #266 전 빌드라 생긴 차이), 작업 773·계획 리비전 931·실행 2,347·감사 이벤트 17,806 은 병합 전과 같음, lado 덤프 89표의 차이는 시간·격리 탓 값과 0048 의 새 열 둘뿐, VerifyLadoAuditChain=0) | 통합 |
| 7 | 기반 | 워커 게이트 | #5 | `cd backend && go test ./internal/service/ladogate/ -count=1`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestLadoSendOriginReadsTheDeliveryFacts\|TestSpawnRefusedByTheWorkGateCreatesNothing\|TestSpawnAllowedByTheWorkGateProceeds\|TestSendRefusedByTheWorkGateDeliversNothing\|TestSendRefusedByTheWorkGateStagesNoAttachment\|TestSendTellsTheWorkGateWhoSent\|TestLadoRelayLabelPassesTheGateOnlyWithoutASenderSession\|TestLadoRelayLabelReachesAChatWorker\|TestLadoPromptSectionComesFromTheSource\|TestWorkerSystemPromptAsksForTheLadoSection\|TestOrchestratorSystemPromptKeepsTheLadoRole\|TestTUIProviderSwitchOfALadoExecutionIsRefused\|TestColdChatSwitchOfALadoExecutionIsRefused\|TestPrepareTransferAsksTheLadoGateFirst\|TestStartInterfaceTransitionAsksTheLadoGate\|TestResolveDefaultBranchAsksTheWorkspace\|TestRestoreAsksTheLadoGate)$'`<br>`cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestLadoGateRefusesAnotherSessionsMessageBeforeDelivery\|TestLadoGateLeavesSteerRecoveryAlone\|TestLadoGateLetsAPersonsMessageThrough\|TestSetTurnSettingsUsesTheLadoCap\|TestSetConfigOptionAsksTheLadoGate\|TestLadoReadOnlySessionStartsReadOnly)$'` | 통과 | 통과 | api·session |
| 8 | 기반 | 이슈 작업 | #6 | `cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestCreateMakesOneIssueAndLinksIt\|TestCreateNeedsALadoProject\|TestCreateChecksTheText\|TestCreateKeepsNothingWhenTheTrackerRefuses\|TestCreateFindsAnIssueWhoseAnswerWasLost\|TestCreateKeepsNothingWhenNoIssueWasCreated\|TestCreateLeavesAnUnconfirmedTaskForTheNextPass\|TestRestartResolvesTasksWithoutAnIssue\|TestStartStopsWithItsContext\|TestImportWritesNothingToTheTracker\|TestImportableIssuesLeaveOutIssuesWithALiveTask\|TestRefreshAllRecordsIssueChanges\|TestGetFallsBackToTheLastObservation\|TestCancelAndPreferences\|TestSelfManagedGitLabRefsKeepTheHost\|TestCreateWithoutAToken\|TestRepositoriesListAWorkspacesChildrenWithAnOrigin\|TestWorkspaceTaskGoesToTheChosenRepository\|TestWorkspaceImportsFromEveryRepository\|TestWorkspaceReportsARepositoryItCannotRead\|TestWorkspacePendingTaskResolvesInItsRepository\|TestWorkspaceWithoutARepositoryOrigin)$'`<br>`cd backend && go test ./internal/adapters/tracker/github/ -count=1 -run '^(TestLadoCreateIssuePostsTitleAndBody\|TestLadoCreateIssueAnswersWithoutAnIssueAreNotCreated\|TestLadoCreateIssueUnknownOutcomes\|TestLadoCreateIssueSendsNothingWithoutAToken\|TestLadoCreateIssueRefusesOtherRepositories\|TestLadoCheckAccess\|TestLadoCheckAccessRejectedToken\|TestLadoLogin\|TestLadoIssueCommentsFollowsPagesInOrder\|TestLadoIssueCommentsTrustsOwnersMembersAndCollaborators\|TestLadoIssueCommentsDeletedAccountIsAnUntrustedGhost\|TestLadoIssueCommentsReadsTheNewestPages\|TestLadoIssueCommentsStopsAfterTenPages\|TestLadoIssueCommentsFailedAnswers\|TestLadoIssueCommentsUnreadablePageFailsTheCall\|TestLadoIssueCommentsRefusesOtherIssues)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoImportIssuesDialog.test.tsx` | 통과 | 통과 | api·adapters·feboard |
| 9 | 기반 | 계획 승인·presence | #8 | `cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestWatchPlansPinsEachVersionOfARequestMadeBeforePlanWorkers\|TestWatchPlansRecordsProblemsAndSkipsTamperedVersions\|TestApprovePlanBindsTheExactRevision\|TestApprovePlanStoresTheRuleSnapshot\|TestApprovePlanRefusesChangedRules\|TestApprovePlanMapsADeletedRuleToRulesChanged\|TestApprovePlanNeedsThePolicySHA\|TestTaskStateFollowsRuleChanges\|TestApprovePlanQueuesTheTask\|TestApprovalAgainFollowsTheTaskState\|TestApprovalRefusedWhileThePRIsVerifiedOrIntegrated\|TestListResolvesTheRulesOfApprovedTasksAtOnce\|TestReviewRequiredTaskCanBeApprovedAgain\|TestRequestsMadeBeforePlanWorkersAreStillDelivered\|TestViewShowsIssueChangesSinceThePlan\|TestPlansNeedAnOpenTaskInALadoProject\|TestPromptSourceAddsTheSectionOnlyInLadoMode\|TestRenderIssueFileFencesEveryText\|TestPlanViewCountsThePartsFiles\|TestPlanViewKeepsAFailedFileCount\|TestPlanViewWithoutPartsListsNoFiles)$'`<br>`cd backend && go test ./internal/service/ladopresence/ -count=1`<br>`npm --prefix frontend test -- src/main/lado-presence.test.ts` | 통과 | 통과 | api·fe |
| 10 | 기반 | 계획 승인 — 격리 앱 계획 보기·승인 확인 창 | #8 | 격리 앱에서 계획 검토 카드(이번에는 다른 프로젝트의 것) 본문을 눌러 계획 보기를 열고, `계획 승인` 을 눌러 확인 창이 뜨는 것까지 본다(승인하지 않는다) (캡처 `/var/tmp/ao-sync-lab/run-251/captures/r10*.png`, 실제 데이터라 저장소·PR 에 올리지 않는다) | 해당 없음(디스크가 모자라 병합 전 빌드의 격리는 건너뜀: 스냅숏은 병합 전 앱이 쓰던 실제 DB 그대로이고, 병합 전 동작은 #214 병합 뒤 값과 실사용으로 본다) | 확인함(r10-plan.png: 계획 보기의 리비전 1·단계·`수정 요청`·`계획 승인`; r10-dialog.png: `계획 승인` 의 네이티브 확인 창 "이 계획을 승인할까요?" 에 리비전·sha256·켜진 규칙 8개·규칙 sha. 승인하지 않음) | 통합 |
| 11 | 기반 | 규칙 코어 | #11 | `cd backend && go test ./internal/service/ladopolicy/ -count=1`<br>`npm --prefix frontend test -- src/renderer/components/settings/RulesSection.test.tsx src/renderer/components/lado/LadoProjectRulesSection.test.tsx` | 통과 | 통과 | api·fe·feboard |
| 12 | 기반 | 큐·디스패처 | #13 | `cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestDispatchSpawnsAnApprovedTask\|TestDispatchStopsAtTheFirstFailingCheck\|TestIssueEditedAfterApprovalNeedsReview\|TestUnsupportedAgentBlocksWithoutSpawning\|TestDispatchRetriesThenFails\|TestDispatchKeepsTokensOut\|TestTickClaimsWithinTheGlobalCap\|TestTickHandsBackClaimsWhenStopping\|TestDispatchStopsAWorkerItsTaskNoLongerWants\|TestDispatchLeavesALostClaimToRecovery\|TestBaseCheckFindsTheBranchAOStartsFrom\|TestStartDispatchesAtOnceAndStops\|TestOneWorkerPerTask\|TestUnreadableIssueBacksOff\|TestDeletedIssueFailsTheEntry\|TestDisplayNameFitsAO\|TestIssueBackoffSurvivesAnEarlierWait\|TestAdmissionHoldsAtTheCaps\|TestMemoryTightHoldsWhenEnabled\|TestMemoryTightThresholds\|TestModeOffProjectsWait\|TestFullProjectsAreNotClaimed\|TestLeaseStartsAtTheClaim)$'` | 통과 | 통과 | api |
| 13 | 기반 | 큐·디스패처 — 격리 앱 대기열 | #13 | 격리 앱 보드의 #161 작업 카드 본문을 눌러 작업 대화상자를 연다 (캡처 `/var/tmp/ao-sync-lab/run-251/captures/r13*.png`, 실제 데이터라 저장소·PR 에 올리지 않는다) | 해당 없음(디스크가 모자라 병합 전 빌드의 격리는 건너뜀: 스냅숏은 병합 전 앱이 쓰던 실제 DB 그대로이고, 병합 전 동작은 #214 병합 뒤 값과 실사용으로 본다) | 확인함(r13-task-dialog.png: 계획 카드 본문으로 연 작업 대화상자의 탭 6개와 `계획 요청`. 보드의 `작업` 버튼은 upstream 의 새 작업 화면(`#/new?project=`)으로 가고, 거기 LADO 의 이슈 만들기·가져오기 줄이 있다) | 통합 |
| 14 | 기반 | 로컬 설정 채택 | #14 | `cd backend && go test ./internal/service/ladosetup/ -count=1`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestPrepareWorkspaceBuildsTheLadoHomeFirst\|TestChatResumeBuildsTheLadoHome\|TestApplyLadoSetupHomeMarksPlanWorkers\|TestLadoReadOnlySessionsAreMarked\|TestChatMCPListsCarryAdoptedCodexServers\|TestLadoPromptSectionKnowsTheHarness)$'`<br>`cd backend && go test ./internal/adapters/agent/codex/ -count=1 -run '^(TestCodexAdapterAppendsLadoOverrides\|TestCodexAdapterAppendsTheLadoCompactLimit)$'`<br>`cd backend && go test ./pkg/agentcreds/ -count=1 -run '^(TestCredentialsFileFollowsSecureStorageDir)$'`<br>`npm --prefix frontend test -- src/renderer/components/settings/LocalSetupSection.test.tsx` | 통과 | 통과 | api·session·adapters·fe |
| 15 | 기반 | 검증·통합 승인 | #31 (#15) | `cd backend && go test ./internal/service/ladoverify/ -count=1`<br>`cd backend && go test ./internal/service/pr/ -count=1 -run '^(TestMergeAsksTheGate\|TestMergeWaivesAMissingPipelineOnlyThroughTheGate\|TestMergeBlockers)$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^(TestWireLadoWorkStartsTheVerifier\|TestLadoReviewsAskAOAndReturnTheCreatedRuns)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoVerificationSection.test.tsx` | 통과 | 통과 | api·adapters·feboard |
| 16 | 기반 | 검증·통합 승인 — 격리 앱 검증 보기·통합 승인 확인 창 | #31 | 격리 앱에서 `#/projects/agent-orchestrator-fork/sessions/agent-orchestrator-fork-301`(#116 통합 실행)을 열고 `인스펙터 패널 열기` 로 LADO 실행 패널과 검증 섹션을 본다 (캡처 `/var/tmp/ao-sync-lab/run-251/captures/r16*.png`, 실제 데이터라 저장소·PR 에 올리지 않는다) | 해당 없음(디스크가 모자라 병합 전 빌드의 격리는 건너뜀: 스냅숏은 병합 전 앱이 쓰던 실제 DB 그대로이고, 병합 전 동작은 #214 병합 뒤 값과 실사용으로 본다) | 확인함(r16-run-panel.png: 이번에는 동기화 워커 세션에서 `인스펙터 패널 열기` → LADO 실행 패널의 에이전트·워커 모델·이 세션 실제값·모드·권한 상한·계획 리비전 1·규칙 8개·로컬 설정 14개·기준 브랜치). 통합 승인 확인 창은 이번에 열지 않음 | 통합 |
| 17 | 기반 | 검증·통합 승인 — 실제 상태 게시·병합 | #31 | 병합 뒤 카나리 C4(본문 "병합 뒤 카나리 확인") | 해당 없음(격리 밖: lado/integration 상태 게시·실제 병합. 병합 전에는 실사용으로 동작) | 병합 뒤 카나리 확인(C4) | 통합 |
| 18 | 기반 | LADO 설정 카드 — 격리 앱 설정(일반의 LADO 행·규칙·로컬 설정·실행) | #11, #13, #14, #118 | 격리 앱 사이드바 `설정` → 일반(응답 언어·Claude in Chrome·백그라운드·데몬 다시 시작 행)·규칙·로컬 설정·실행을 차례로 연다 (캡처 `/var/tmp/ao-sync-lab/run-251/captures/r18*.png`, 실제 데이터라 저장소·PR 에 올리지 않는다) | 해당 없음(디스크가 모자라 병합 전 빌드의 격리는 건너뜀: 스냅숏은 병합 전 앱이 쓰던 실제 DB 그대로이고, 병합 전 동작은 #214 병합 뒤 값과 실사용으로 본다) | 확인함(r18-general·r18-규칙·r18-로컬설정·r18-실행.png: 일반의 응답 언어·백그라운드·Claude in Chrome·데몬 다시 시작 행, 규칙의 규칙 제안 14건, 로컬 설정의 `gh pr merge` 충돌 경고, 실행의 동시 작업 8·워커 12·디스크·워커 우선순위·CPU 코어 자동(4)·동시 무거운 실행 자동(2)) | 통합 |
| 19 | 문서 | 명세·README·릴리스 단계, 체인 하네스와 그 제거 | #1, #9, #10, #12, 14e06e750d | `git ls-files docs/LJY-PRD` 에 명세 문서가 남았는지만 본다(체인 하네스 #10 은 14e06e750d 로 제거됨) | 통과(docs/LJY-PRD 파일 42개) | 통과(docs/LJY-PRD 파일 43개: ADR 0033 을 더함) | baseline |
| 20 | 계획·실행 | 계획 워커 | #37 (#27) | `cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestRequestPlanStartsAPlanWorkerWithoutTheOrchestrator\|TestPlanWorkerSkipsTheReviewOfASmallPlanAndPinsTheFinal\|TestPlanWorkerReviewsALargePlanWithACritic\|TestPlanWorkerCritiqueFailsTwiceThenTheDesignerSaysSo\|TestCriticRemindersAreForgottenOnceTheReviewEnds\|TestChangeRequestStartsANewPlanWorkerWithThePreviousRevision\|TestPlanWorkersWaitForASlotAndMemory\|TestPlanWorkerFailures\|TestPlanWorkerRemindsOnceThenGivesUp\|TestSubmitPlanAndCritiqueRefuseWhatTheRequestDoesNotTake\|TestSubmitPlanReportsAPlanFileItCannotWrite\|TestAnUnreadableDraftIsReviewed\|TestSubmitCritiqueValidatesTheFindings\|TestRequestPlanNamingACommentAsThePlan\|TestPlanWorkerSectionsUseTheRoleRules)$'`<br>`cd backend && go test ./internal/adapters/chatdriver/claudeacp/ -count=1 -run '^(TestClaudeSessionMetaGivesPlanWorkersTheirToolLists)$'`<br>`cd backend && go test ./internal/service/ladogate/ -count=1 -run '^(TestAuthorizeSpawnGrantsPlanWorkersOnlyToLADO\|TestPlanWorkersStayAtTheRulesCeilingAndReadOnly)$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestLadoAPI_SubmitPlanAndCritique\|TestLadoAPI_TaskAndPlanShowThePlanWorker)$'` | 통과 | 통과 | api·adapters |
| 21 | 계획·실행 | 계획 워커 — 실제 실행 | #37 | 병합 뒤 카나리 C2(본문 "병합 뒤 카나리 확인") | 해당 없음(격리 밖: 실제 계획 워커가 모델을 부른다. 병합 전에는 실사용으로 동작) | 병합 뒤 카나리 확인(C2) | 통합 |
| 22 | 계획·실행 | 병렬 파트 | #38 (#32) | `cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestAPartsRunMergesItsPartsAndStartsTheIntegrationWorker\|TestAPartThatEndsWithoutDoneIsRetriedThenFailsTheTask\|TestCancellingATaskStopsItsPartWorkers\|TestPartsWaitForAWorkerSlot\|TestAMergeIsNotAppliedTwiceAfterARestart\|TestTwoTasksRunTheirPartsAtOnce\|TestTheTaskCapCountsTasksNotWorkers\|TestAPartWhoseWorkerDoesNotStartWaitsBeforeItTriesAgain\|TestAMergeWorkersBranchIsMergedOntoAMovedIntegrationBranch\|TestATaskApprovedAgainRunsItsPartsOnNewBranches\|TestAMergeWorkersMoveIsRecordedAfterARestart\|TestAnIntegrationWorkerThatDoesNotStartWaitsBeforeItTriesAgain)$'`<br>`cd backend && go test ./internal/domain/ -count=1 -run '^(TestParseLadoPlanReadsParts\|TestParseLadoPlanWithoutPartsStaysAsItWas\|TestParseLadoPlanRefusesBadParts\|TestLadoPathsOverlap\|TestLadoRunClientRequestIDsRoundTrip\|TestLadoPartBranches\|TestATaskRunningPartsIsRunning\|TestParseLadoPlanReadsAllowEmpty\|TestLadoPlanOutsideRepo\|TestLadoPlanWarnsOfASmallPlanSplit\|TestLadoPlanPartWarnings\|TestParseLadoPlanKeepsSizeOutOfProblems)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoParts.test.tsx` | 통과 | 통과 | api·feboard |
| 23 | 계획·실행 | 단계별 타이밍 | #43 (#34) | `cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestRefreshMetricsStoresThePlanSessionsWithoutARevision\|TestTaskAndProjectTimings)$'`<br>`cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoTimingsTaskTable\|TestLadoTimingsProjectTable\|TestLadoTimingsJSON\|TestLadoTimingsUsageErrors\|TestLadoTimingsSurfacesDaemonError\|TestLadoHelpCoversEveryLadoCommand)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoTaskTimings.test.tsx` | 통과 | 통과 | api·feboard |
| 24 | 계획·실행 | 워커 관리(컨텍스트 상한·사용량·재개) | #47 (#42) | `cd backend && go test ./internal/service/ladowatch/ -count=1`<br>`cd backend && go test ./internal/service/ladousage/ -count=1`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestChatResumeGetsClaudeChromeWithoutASetupHome\|TestClaudeChromeOverridesTheProjectEnvForLadoWorkers\|TestApplyLadoSetupHomeGivesClaudeChromeToTheStartingAgent\|TestChatSpawnGetsTheCompactWindowAndThePlanFolder\|TestChatResumeGetsTheCompactWindowWithoutASetupHome\|TestChatResumeOfAProjectWithoutLadoModeGetsNoCompactWindow\|TestApplyLadoSetupHomePutsTheCompactWindowOnEveryAgentStart\|TestLadoChatDirectoriesKeepsTheCallersSlice)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoWatchSettingsCard.test.tsx` | 통과 | 통과 | api·session·feboard |
| 25 | 계획·실행 | 겹침 허용 운영 | #57 (#53) | `cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestTickRevokesAnApprovalOnceTheBaseOverlaps\|TestTickRetriesThePendingStatusOfARevokedApproval\|TestTickKeepsTheApprovalWhenTheBaseAdvances\|TestTickSendsTheBaseOverlapToTheOwner\|TestTickFetchesTheBaseEveryTwoMinutesAndAfterAMerge\|TestUrgentFirstOrdersTheMovedTarget\|TestMergeGateChecksTheBaseOfAnApprovedHead\|TestBaseMovedUnderTheHead\|TestBaseRecordHashUnchangedWithoutAMove)$'`<br>`cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestAResolveWorkerTakesTheConflictOfAnExitedRun\|TestAResolvePushSeenLateAfterDoneCounts\|TestTwoFailedResolvesLeaveThePRToAPerson\|TestAResolveWorkerAskingForADecisionNeedsAPerson\|TestAClearedResolveStopsItsWorkerAndANewConflictGetsANewOne\|TestAResolveWorkerIsNotToldTwiceOfABaseOverlap\|TestAResolveWorkerHearsOfNewConflictsAndStopsWithTheMerge\|TestAResolveStartStoppedBeforeItsLinkIsLinkedLater\|TestAResolveWorkerThatDidNotStartIsCleared)$'`<br>`cd backend && go test ./internal/lifecycle/ -count=1 -run '^(TestLadoRunWorkerGetsEachMergeConflictOnce\|TestLadoRunWorkerAtAnUntrustedWaitingInputGetsNoConflictNudge\|TestLadoRunWorkerExitedOrTerminatedGetsNoConflictNudge)$'` | 통과 | 통과 | api·adapters |
| 26 | 계획·실행 | 새 리비전 중 카드 유지 | #62 (#61) | `cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestQueueListsTheOpenEntries\|TestExecutionShowsWhatTheWorkerRuns\|TestSetSettingsAuditsTheChangeAsTheAPI)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoLanes.test.tsx` | 통과 | 통과 | api·feboard |
| 27 | 계획·실행 | 계획 검토 레인 | #72 (#30) | `npm --prefix frontend test -- src/renderer/components/lado/LadoLanes.test.tsx`<br>`npm --prefix packages/product-ui test -- src/SessionsBoardView.test.tsx` | 통과 | 통과 | feboard |
| 28 | 계획·실행 | 계획 검토 레인 — 격리 앱 보드 레인 | #72 | 격리 앱 사이드바에서 agent-orchestrator-fork 를 눌러 보드를 연다 (캡처 `/var/tmp/ao-sync-lab/run-251/captures/r28*.png`, 실제 데이터라 저장소·PR 에 올리지 않는다) | 해당 없음(디스크가 모자라 병합 전 빌드의 격리는 건너뜀: 스냅숏은 병합 전 앱이 쓰던 실제 DB 그대로이고, 병합 전 동작은 #214 병합 뒤 값과 실사용으로 본다) | 확인함(r28-board.png: 계획 7·계획 검토 2·대기열 0·개발 중 1·보관된 워커 796) | 통합 |
| 29 | 계획·실행 | 파트 크기 | #76 (#69) | `cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestCriticPromptStatesThePartSizingLimits\|TestCriticPromptListsASmallSplitPlan\|TestCriticPromptListsAPartOfManySteps\|TestCountPartFilesInOneRepository\|TestCountPartFilesInAWorkspaceRepository\|TestCountPartFilesCountsAFileOnce\|TestPartFilesCacheEmptiesWhenFull\|TestExecGitListsTheFilesOfACommit)$'` | 통과 | 통과 | api |
| 30 | 계획·실행 | 프로젝트 스킬·에이전트 목록 | #82 (#29) | `cd backend && go test ./internal/service/ladosetup/ -count=1 -run '^(TestSingleRepoReferencesListsSkillsAgentsAndInstructions\|TestSingleRepoReferencesNamesOnOneLine\|TestSingleRepoReferencesLeavesOutTheAgentRulesFile\|TestSingleRepoReferencesDoesNotFollowLinks\|TestSingleRepoReferencesSkipsLargeFiles\|TestSingleRepoReferencesProjectsWithoutAList\|TestSingleRepoReferencesSkipsControlCharacterPaths)$'`<br>`cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestReferencesSectionGivesEachRoleItsSentences\|TestReferencesSectionListsByTool\|TestReferencesSectionLimits\|TestReferencesSectionLeftOut)$'` | 통과 | 통과 | api |
| 31 | 계획·실행 | 새 프로젝트 overlapWait 기본값 | #102 (#101) | `cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoProjectSettingsDefaultToModeOff\|TestSetLadoModeStoresTheLatestChoice\|TestLadoOverlapWaitDefaultsOffForNewProjects)$'` | 통과 | 통과 | storage |
| 32 | 계획·실행 | 단계별 모델·effort | #108 (#103) | `cd backend && go test ./internal/service/ladostage/ -count=1`<br>`cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestASingleExecutionSpawnsWithItsStageAgent\|TestStageSettingsAfterApprovalWithTheRules)$'`<br>`cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestPlanAgentFollowsTheStageSettings\|TestPlanWorkersSpawnWithTheirStageAndAuditIt\|TestPlanWorkerStartedAuditsTheOrchestratorValue)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoStageAgentsCard.test.tsx` | 통과 | 통과 | api·feboard |
| 33 | 채팅 | /clear·@browser(Claude in Chrome) | #45 (#40) | `cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestClearContextStartsFreshProviderBoundary\|TestClearContextWithoutHistoryChangesNothing\|TestClearContextRefusesRunningTurnAndQueuedWork\|TestClearContextStartFailureRestoresSource\|TestClearContextSucceedsWhenBoundaryRowFails\|TestClearContextBoundsMessageEditing\|TestClearContextWakesHibernatedSession\|TestClearContextThenEditKeepsTheBranchOwnerCurrent\|TestBranchOwnerStaysCurrentAcrossTwoEdits)$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestClearConversationRouteReportsTheNewBranch\|TestClearConversationRouteRefusesARunningTurn\|TestClearConversationRouteMapsSharedChatErrors\|TestClearConversationRouteIsNotImplementedWithoutTheCapability\|TestClearConversationRouteReportsTheMemoStep)$'`<br>`cd backend && go test ./internal/service/ladochrome/ -count=1`<br>`npm --prefix frontend test -- src/renderer/components/chat/browserMention.test.ts src/renderer/components/chat/chatCommands.test.ts` | 통과 | 통과 | session·api·feboard |
| 34 | 채팅 | 오케스트레이터 보조 정의 | #54 (#51) | `cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestBuildSystemPrompt_ProjectMemoSectionOnlyForOrchestrator\|TestOrchestratorSystemPromptMatchesTheGolden\|TestWorkspaceOrchestratorPromptMatchesTheGolden)$'`<br>`cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestOrchestratorSectionInstructsWorkersThroughLadoRelay\|TestOrchestratorRelayExampleSurvivesTheShell\|TestOrchestratorSectionReleasesAccountLimitsThroughTheCLI)$'` | 통과 | 통과 | session·api |
| 35 | 채팅 | 프로젝트 메모 | #55 (#50) | `cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestClearContextSavesOrchestratorMemoBeforeClearing\|TestClearContextMemoRequestIncludesCurrentMemoAndShrinksOnce\|TestClearContextClearsWhenMemoStepFails\|TestClearContextHoldsMessagesUntilTheNewBranch\|TestClearContextTwiceKeepsTheControllerOwnerCurrent\|TestClearContextFailedCloseReleasesTheMemoHold\|TestClearContextHoldsSteerOrSendUntilTheNewBranch\|TestClearContextLeavesWorkerReportsForTheFirstTurnAfter\|TestClearContextOnWorkerSkipsTheMemo\|TestClearContextOnEmptyOrchestratorSkipsTheMemo\|TestClearContextRefusesBusyOrchestratorWithoutMemoTurn\|TestClearContextFailedStartReturnsHeldMessagesToTheSource\|TestProjectMemoInjection)$'`<br>`cd backend && go test ./internal/projectmemo/ -count=1 -run '^(TestSaveGetRoundTrip\|TestSaveRejectsTooLongAndInvalid\|TestInvalidProjectIDRejected\|TestHistoryKeepsTenAndPrunes\|TestBaseRevisionConflict\|TestRedactsKnownSecrets\|TestStale\|TestFilePermissions\|TestConcurrentSavesSerialise\|TestClockStepBackKeepsOrder\|TestClearOutcomeHelpers)$'`<br>`cd backend && go test ./internal/httpd/ -count=1 -run '^(TestProjectMemoRoutesSaveReadAndRestore\|TestProjectMemoRoutesRejectBadWrites\|TestProjectMemoReportsAStaleMemo\|TestProjectMemoRoutesAreNotImplementedWithoutAService\|TestClearRouteOutlivesTheOrdinaryRequestTimeout)$'`<br>`npm --prefix frontend test -- src/renderer/components/settings/ProjectMemoSection.test.tsx` | 통과 | 통과 | session·api·fe |
| 36 | 채팅 | /clear 재시작 | #68 (#46) | `cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestFreshIfMissingRestartAnswersOnClearedBranch)$'`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestResumeClearedBranchStartsFreshWhenProviderNeverPersisted\|TestResumeClearedBranchWithWorkKeepsRequiringHistory\|TestResumeClearedBranchRootSwapMovesReservedAgentSessionID\|TestResumeClearedBranchThenActivateKeepsOwnerInStep)$'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestReplaceUnpersistedChatProviderMovesUntouchedClearedBranch\|TestReplaceUnpersistedChatProviderRefusesTouchedClearedBranch\|TestReplaceUnpersistedChatProviderRefusesClearedBranchOfAnotherOwner\|TestReplaceUnpersistedChatProviderClearedBranchRootAgentSessionID\|TestBranchOwnerMatchesActivatedChatBranchAfterBranchActivation)$'` | 통과 | 통과 | session·storage |
| 37 | 채팅 | 채팅 승인·질문 대기 blocked | #74 (#39) | `cd backend && go test ./internal/lifecycle/ -count=1 -run '^(TestToolPrecedence_ChatEventsReleaseBlocked\|TestToolPrecedence_ChatEventsBlockedSurvivesToolTraffic\|TestToolPrecedence_ChatEventsInputRequestBlocks)$'`<br>`cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestResolvingOneOfMultipleApprovalsKeepsBlocked\|TestProviderResolutionKeepsBlockedUntilFinalApproval\|TestInputRequestReportsBlockedUntilResolved\|TestAccountReauthReportsWaitingInput)$'`<br>`npm --prefix frontend test -- src/renderer/components/chat/ChatWorkspace.test.tsx src/renderer/hooks/useConversation.test.tsx` | 통과 | 통과 | adapters·session·feboard |
| 38 | 채팅 | relay(오케스트레이터→워커 전달) | #58 (#49) | `cd backend && go test ./internal/service/ladorelay/ -count=1`<br>`cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestRelayWithDisplayNameStoresTheLabelWithoutASenderSession\|TestRelayFromASessionIgnoresTheDisplayName\|TestRelayWithoutDisplayNameKeepsTheAutomationLabel)$'`<br>`cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoRelaySendsTheRequestAsTheSession\|TestLadoRelayReadsTheInstructionFromStdin\|TestLadoRelayReadsTheEvidenceAndTheInstructionFromFiles\|TestLadoRelayShowsTheCandidatesOfARefusal\|TestLadoRelayPassesARefusalOn\|TestLadoRelayUsageErrors)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoTaskRelays.test.tsx` | 통과 | 통과 | api·session·feboard |
| 39 | 채팅 | 응답 언어 | #118 (#116) | `cd backend && go test ./internal/service/ladolanguage/ -count=1 -run '^(TestResponseLanguageResolvesTheFiles\|TestResponseLanguageWithoutStateDir\|TestResponseLanguageReadsEveryCall\|TestResponseLanguageLogsBrokenFilesAtDebug)$'`<br>`cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestStandingGivesEverySessionTheResponseLanguage\|TestStandingLeavesTheResponseLanguageOut\|TestStandingFollowsAChangedResponseLanguage\|TestResponseLanguageSectionText\|TestOrchestratorSectionRelaysNoticesInTheResponseLanguage)$'`<br>`cd backend && go test ./internal/service/ladonotify/ -count=1 -run '^(TestNoticesFollowTheResponseLanguage\|TestNoticeLanguageIsReadWhenTheNoticeIsMade\|TestNoticesWithoutALanguageStayKorean)$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^(TestLadoSetupWiringAddsTheResponseLanguage\|TestLadoResponseLanguageWithoutRunFile\|TestLadoReviewerSectionKeepsTheLanguage)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoResponseLanguageRow.test.tsx` | 통과 | 통과 | api·feboard |
| 40 | 채팅 | 채팅 보관 기간 | #112 (#110) | `cd backend && go test ./internal/service/ladoretention/ -count=1`<br>`cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestLadoRetentionKeepsWhatAChatShows\|TestLadoRetentionThenLiveReconnect\|TestLadoRetentionThenColdReconnect\|TestLadoRetentionLetsAChatWrite)$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestSnapshotReportsPrunedActivityText)$'`<br>`npm --prefix frontend test -- src/renderer/components/chat/ChatWorkspaceClearFold.test.tsx` | 통과 | 통과 | api·session·feboard |
| 41 | 채팅 | 긴 대화 재연결 | #111 (#109) | `cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestConversationTurnQueriesAreAllClassified\|TestConversationTurnQueryPlans\|TestConversationTurnQueryPlansNeedTheIndexes\|TestLoadConversationSnapshotOfLongBranchedConversation)$'`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestStartupChatCheckDoesNotRetryPermanentFailure\|TestStartupChatCheckRetriesTransientFailure\|TestStartupChatCheckRetryGivesUpAfterSchedule\|TestStartupChatCheckRetryStopsOnceReattached\|TestStartupChatCheckStaysCheckingWhileRetryPending\|TestStartupChatRetryPublishesItsReasonAndTime\|TestStartupChatRetryThatGivesUpKeepsItsReasonWithoutATime)$'`<br>`cd backend && go test ./internal/service/session/ -count=1 -run '^(TestStatusReadinessDetailIsPublishedOnlyWithItsSnapshot)$'`<br>`npm --prefix frontend test -- src/renderer/hooks/useConversationConnecting.test.tsx` | 통과 | 통과 | storage·session·adapters·feboard |
| 42 | 채팅 | 긴 대화 재연결 — 격리 데몬 기동 뒤 붙는 시간·readiness | #111 (#109) | 격리 데몬(격리 절차 기록 › 격리 데몬) 기동 시각부터 로그의 `daemon listening`, 스냅숏에서 turn 이 가장 많은 오케스트레이터 대화(3,505 turn)의 세션 `chat: ACP start stage` 줄까지 잰다. `GET /api/v1/sessions/<그 세션>` 의 `statusReadiness`, `GET /api/v1/sessions/<그 세션>/conversation` 을 세 번 재어 `curl -w %{time_total}` 를 적는다 | 해당 없음(디스크가 모자라 병합 전 빌드의 격리는 건너뜀: 스냅숏은 병합 전 앱이 쓰던 실제 DB 그대로이고, 병합 전 동작은 #214 병합 뒤 값과 실사용으로 본다) | 확인함(데몬 단독: 기동부터 listening 까지 3분 48초 가운데 3분 27초는 upstream 의 업데이트 전 DB 사본(22G)이고 마이그레이션을 포함한 나머지는 약 21초. 가장 긴 오케스트레이터 대화는 listening 1.2초 뒤 재연결을 시도했고(격리 탓 process_open 오류), 시작 재연결은 listening 2.5초 안에 끝남, statusReadiness=ready, `GET /api/v1/sessions` 8.8MB 0.76초. 앱 기동은 사본을 다시 만들지 않아 7초 만에 listening. 대화 API 시간은 이번에 재지 않았다) | 통합 |
| 43 | 리뷰 | 답글 재주입 거르기 | #67 (#48) | `cd backend && go test ./internal/lifecycle/ -count=1 -run '^(TestReviewReplyFilter_WorkerReplyNotInjected\|TestReviewReplyFilter_NewRunCommentInSameThreadInjected\|TestReviewReplyFilter_OtherAccountsAndBotsInjected\|TestReviewReplyFilter_NoRunsInjectsEverything\|TestReviewReplyFilter_EmptyReviewIDInjected\|TestReviewReplyFilter_AuthorNormalized\|TestReviewReplyFilter_ClaimedPROriginalAuthorInjected\|TestReviewReplyFilter_RunListErrorSkipsReviewCommentsOnly\|TestReviewReplyFilter_StoreWithoutListerInjectsEverything\|TestReviewReplyFilter_FinishedRunWithoutIDOnThisPRDisablesFilter\|TestReviewReplyFilter_RunningRunCommentInjectedOnceIDRecorded\|TestReviewReplyFilter_RunsReadOnlyWhenCommentsWouldBeInjected)$'` | 통과 | 통과 | adapters |
| 44 | 리뷰 | 리뷰 코멘트 묶음 | #90 (#89) | `cd backend && go test ./internal/lifecycle/ -count=1 -run '^(TestReviewCommentBatch_OneMessageThenOnlyNewComments\|TestReviewCommentBatch_SpentBudgetCommentLeftOut\|TestReviewCommentBatch_PayloadFromBeforeBatchingStillDedups\|TestReviewCommentBatch_CountLimitNamesTheRestAndSendsThemLater\|TestReviewCommentBatch_ByteLimit\|TestReviewCommentBatch_OmittedListCapped\|TestReviewCommentBatch_AutoInjectOffSettlesAll\|TestReviewCommentBatch_ChatRelaysOnlyWhatFits\|TestReviewCommentBatch_DropsThreadsResolvedSinceThePoll\|TestReviewCommentBatch_SuppressedRecordsNothing\|TestReviewCommentBatch_AlongsideCIAndChangesRequested\|TestLadoRulesHoldInOnePaste\|TestLadoRulesHoldInTheOverflowFile\|TestLadoRulesHoldInChatRelays)$'` | 통과 | 통과 | adapters |
| 45 | 리뷰 | 스레드 닫기 안내 | #86 (#85) | `cd backend && go test ./internal/lifecycle/ -count=1 -run '^(TestReviewCommentsMessage_NamesResolveCommandWithPRNumber\|TestReviewThreadResolveInstructions\|TestReviewCommentsSignature_IgnoresMessageWording)$'`<br>`cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestUnresolvedReviewThreadsCountsThreadsThatBlockMerging\|TestTickAsksARestingWorkerToResolveReviewThreads\|TestTickTellsAWorkerThatReportedDone\|TestResolveMessageWithoutANumber\|TestTickDoesNotAskToResolve\|TestResolveWaitStartsOverWhenTheWorkerWorks\|TestResolveMessageRetriesAndASettledPRForgets\|TestPruneReviewSeenForgetsExecutionsNotListed\|TestHeadCountsUnresolvedReviewThreads\|TestHeadWithoutACommentListerCountsNone)$'`<br>`cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestOwnerPromptsTellHowToResolveReviewThreads\|TestResolvePromptLeavesReviewThreadsAlone)$'` | 통과 | 통과 | adapters·api |
| 46 | 리뷰 | 보고된 PR 연결 | #77 (#71) | `cd backend && go test ./internal/daemon/ -count=1 -run '^(TestLadoReportedPRClaimerClaimsWithoutTakeoverAndSortsErrors)$'`<br>`cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestReportedPRIsClaimedAndAudited\|TestReportedPRClaimsAreCappedPerPass\|TestReportedPRsWithoutClaimsAreLeftAlone\|TestReportedPRRefusedOrOfAnEndedSessionIsNotClaimed\|TestReportedPRRefusalIsStored\|TestReportedPRFailingForNowIsRetriedThenUnreachable\|TestReportedPRFailuresResetOnSuccess)$'` | 통과 | 통과 | api |
| 47 | 리뷰 | 리뷰·PR 연결 — 실제 왕복 | #77, #86, #90, #67 | 병합 뒤 카나리 C3(본문 "병합 뒤 카나리 확인") | 해당 없음(격리 밖: 실제 GitHub PR·리뷰 왕복. 병합 전에는 실사용으로 동작) | 병합 뒤 카나리 확인(C3) | 통합 |
| 48 | GitLab | SSH 포트 MR 추적·기준 브랜치 push 차단·AO 리뷰 게시 | #52 (#44) | `cd backend && go test ./internal/adapters/scm/gitlab/ -count=1 -run '^(TestParseRepositorySSHPortMapsToAllowlistedHost)$'`<br>`cd backend && go test ./internal/observe/scm/ -count=1 -run '^(TestPoll_GitLabSSHPortOriginRecordsSessionMR)$'`<br>`cd backend && go test ./internal/service/session/ -count=1 -run '^(TestClaimPRGitLabSSHPortOrigin\|TestClaimPRGitLabSSHPortWorkspaceChild)$'`<br>`cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoPushGuardDecidesCommands\|TestLadoPushGuardReasonNamesTheWorkBranch\|TestLadoBaseBranchesEnvRoundTrip\|TestHooksRefuseALadoWorkersBasePush\|TestHooksDenyALadoWorkersBasePushPrompt\|TestHooksReadTheRepositoryForABarePush\|TestLadoPushGuardFollowsCdIntoAPathWithTilde)$'`<br>`cd backend && go test ./internal/service/review/ -count=1 -run '^(TestSubmitPostsGitLabReviewWithCommentsAndReviewedSHA\|TestSubmitGitLabPostFailureStillCompletesRun\|TestSubmitGitHubRunDoesNotCallPoster\|TestSubmitGitLabWithoutPosterIsNotPosted\|TestGitLabReviewRefFallsBackToMergeRequestURL)$'` | 통과 | 통과 | adapters·api·session |
| 49 | GitLab | push 옵션 MR | #73 (#20) | `cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestSpawnConfigTellsAGitLabWorkerHowToOpenTheMergeRequest\|TestChangeRequestParagraphFallsBackToTheTaskRepo\|TestWorkerPromptOfAGitHubTaskHasNoMergeRequestOptions\|TestWorkerPromptInSeveralGitLabReposLeavesTheMergeRequestTargetOut\|TestIntegrationPromptTellsHowToOpenTheMergeRequest)$'` | 통과 | 통과 | api |
| 50 | GitLab | 통합 보호·상태 게시·파이프라인 없는 MR 병합 | #78 (#21) | `cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestProtectionItem\|TestProtectionCacheRefreshes\|TestProtectionReadsABranchOnceAtATime\|TestGitLabProtectionItem\|TestProtectionReadCarriesTheLastPost\|TestTickPostsTheWaitingStatusOfUnapprovedGitLabHeads\|TestAFailedGitLabPostLeavesTheBranchUnprotected\|TestTheWaitingStatusNeverBuriesAnApproval\|TestRevokingALegacyGitLabApprovalPostsNothing\|TestAGitLabStatusNeedsTheMergeRequest\|TestTickBuildsARecordForAGitLabMergeRequest)$'` | 통과 | 통과 | api |
| 51 | GitLab | 토큰 핫리로드·데몬 다시 시작 | #80 (#19) | `cd backend && go test ./internal/adapters/scm/gitlab/ -count=1 -run '^(TestSetHostsReplacesAllowlistAndTokens\|TestSetHostsSSHPortRemote\|TestSetHostsCredentialsAvailable\|TestSetHostsRefetchesCachedIdentities\|TestSetHostsConcurrentReaders\|TestSetHostsDoesNotWaitForIdentityRequest)$'`<br>`cd backend && go test ./internal/adapters/tracker/gitlab/ -count=1 -run '^(TestNew_SkipTokenPreflight\|TestSkipTokenPreflight_GitLabComFailsAtCallTime\|TestSetHosts_AllowsThenRejectsHost\|TestSetHosts_TokenRules\|TestSetHosts_DoesNotReadTokens\|TestSetHosts_Concurrent)$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^(TestLadoConnectionReachesAOGitLabAdaptersWithoutRestart\|TestLadoGitLabHubNeverGivesAStoredHostTheDefaultToken\|TestLadoGitLabHubKeepsHostsWhenTheStoreCannotBeRead\|TestLadoRepoClientsUseAReplacedStoredToken\|TestNewMultiTrackerWithOnlyHostTokensDoesNotWarn)$'`<br>`npm --prefix frontend test -- src/renderer/components/settings/DaemonRestartRow.test.tsx` | 통과 | 통과 | adapters·api·fe |
| 52 | GitLab | 실행 중 파이프라인 pending 교착 | #84 (#83) | `cd backend && go test ./internal/adapters/scm/gitlab/ -count=1 -run '^(TestFetchCI_NoPipeline\|TestFetchCI_SkippedPipelineIsAPipeline\|TestFetchCI_NoPipelineVersionCachedPerHead\|TestFetchCI_HeadMismatchIsNotCached\|TestFetchCI_ExternalPipelineDoesNotHideRealCI\|TestFetchCI_ExternalPipelineRollsUpToWorse\|TestFetchCI_OnlyExternalPipeline\|TestFetchCI_NonExternalLatestSkipsLookback\|TestCommitChecksGuard_ExternalLatestWatchesRealCI\|TestCommitChecksGuard_NonExternalSingleRead\|TestCommitChecksGuard_RunningPipelineJobsFinish\|TestCommitChecksGuard_JobDurationDoesNotFlap\|TestCommitChecksGuard_ExternalLatestWatchesRealCIJobs\|TestCommitChecksGuard_FinishedPipelineSkipsJobs\|TestCommitChecksGuard_JobsReadFailure\|TestMRVersionCacheBounded)$'` | 통과 | 통과 | adapters |
| 53 | GitLab | GitLab 전부 — 실제 왕복 | #52, #73, #78, #80, #84 | 병합 뒤 카나리 C5(본문 "병합 뒤 카나리 확인") | 해당 없음(격리 밖: 실제 GitLab 왕복. 병합 전에는 실사용으로 동작) | 병합 뒤 카나리 확인(C5) | 통합 |
| 54 | 워크스페이스 | 다중 저장소 | #70 (#64) | `cd backend && go test ./internal/domain/ -count=1 -run '^(TestParseLadoPlanReadsRepos\|TestLadoPlanRepos\|TestLadoPlanOutsideRepos\|TestLadoMatchWorkspaceRepo\|TestLadoExecutionStateWithSeveralPRs\|TestLadoExecutionStateWithOnePRIsUnchanged\|TestLadoExecutionTrackedPRs\|TestLadoMergeBlockers\|TestLadoIntegrationApprovalRenewable\|TestLadoPartRunRepoHelpers)$'`<br>`cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestMultiRepoPartsRunMergesEachRepository\|TestMultiRepoConflictInOneRepositoryIsResolvedThere\|TestMultiRepoEachConflictingRepositoryGetsItsOwnMergeAttempts\|TestMultiRepoUnchangedRepositoryGetsNoPR\|TestMultiRepoPlanOutsideItsReposFails\|TestASingleWorkerKeepsThePlansRepos\|TestMultiRepoMergeLeftUnrecordedIsRecoveredInItsRepository\|TestAResolveWorkerWorksInThePRsRepository\|TestAResolveMovesOnToTheNextConflictingPR)$'`<br>`cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestTrackPinsOnePRPerRepository\|TestTrackLeavesASecondOpenPRUntracked\|TestTrackFollowUpPRAfterAMerge\|TestBackMergedFirstFrontStillVerifiedAndSettled\|TestGitLabRelativeRootMRIsVerifiedInItsChildRepository\|TestApproveTaskApprovesEveryPRWithOneProof\|TestApproveTaskRefusesWhileAPRIsNotReady\|TestApproveTaskWithARepositoryWithoutAPR\|TestMergeGateKeepsThePlansOrder\|TestSiblingRevokedAndApprovedAgain\|TestCrossRepoVerifiesInThePRRepository\|TestCrossRepoPRNotInWorkspaceFails\|TestSameRepoKeepsTheIssueRepository\|TestCrossRepoBaseNotDefaultNeedsConfirming\|TestCrossRepoResolvesTheDefaultBranchOncePerInterval\|TestUnreadablePRURLWarnsOnce\|TestTargetKeyNamesThePRRepository)$'` | 통과 | 통과 | api |
| 55 | 워크스페이스 | 자산·git-lfs·worktree_dirty | #81 (#22) | `cd backend && go test ./internal/adapters/workspace/gitworktree/ -count=1 -run '^(TestLadoWorkspaceAssetsDefaultExcludesSkipVenvAndNestedNodeModules\|TestLadoWorkspaceAssetsEmptyExcludeCopiesEverything\|TestLadoWorkspaceAssetsSlashPatternMatchesFromRoot\|TestLadoWorkspaceAssetsSkipsOutsideLinksByDefault\|TestLadoWorkspaceAssetsKeepPointsWhereTheSourcePoints\|TestLadoWorkspaceAssetsKeepNeverLinksManagedDataOrGit\|TestLadoWorkspaceAssetsSkippedListIsCapped\|TestLadoWorkspaceAssetsCopyFailureHasSummary\|TestLadoGitLFSMissingFailsBeforeWorktreeAdd\|TestLadoGitLFSNotUsedCreatesWithoutGitLFS\|TestLadoGitLFSMissingInWorkspaceChildRollsBack\|TestLadoWrapWorktreeAddErrorKeepsTextAndSentinels\|TestLadoHooksDirGuardSingleRepo\|TestLadoHooksDirGuardWorkspaceProject\|TestLadoHooksDirGuardLeavesTrackedHooksAlone\|TestLadoHooksDirGuardIgnoresPathsOutsideTheWorktree)$'`<br>`cd backend && go test ./internal/service/importer/ -count=1 -run '^(TestLadoValidateWorkspaceImportFlagsMissingGitLFS\|TestLadoValidateProjectImportFlagsMissingGitLFS\|TestLadoValidateImportWithoutCommitSkipsGitLFSCheck)$'`<br>`cd backend && go test ./internal/gitlfs/ -count=1 -run '^(TestUsesLFS\|TestUsesLFSReadsTheGivenRef\|TestUsesLFSUnknownRef\|TestInstalled)$'`<br>`cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestWorktreeCheckListsTheDirtyPaths\|TestCommandsItemCarriesTheDirtyPaths\|TestTickAsksTheWorkerToCleanADirtyWorktree\|TestTickDoesNotTellAnEndedWorkerToClean\|TestTickRetriesTheCleanMessageAndForgetsASettledPR\|TestPruneDirtyForgetsExecutionsNotListed)$'`<br>`npm --prefix frontend test -- src/renderer/components/WorkspaceAssetsSettings.test.tsx` | 통과 | 통과 | adapters·api·feboard |
| 56 | 워크스페이스 | 파트 브랜치 재사용·빈 병합 차단 | #66 (#60) | `cd backend && go test ./internal/adapters/workspace/gitworktree/ -count=1 -run '^(TestWorkspaceReuseExistingBranchKeepsLadoBranchAndMergesBack\|TestWorkspaceReuseExistingBranchOffKeepsSuffixedBranch\|TestWorkspaceReuseExistingBranchRejectsUnsafeRequests\|TestWorkspaceReuseExistingBranchFailureRemovesWorktreesAndKeepsBranch)$'`<br>`cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestAPartDoneWithoutACommitFailsTheRun\|TestRunWorkersAskToReuseExistingBranch\|TestAWorkspacePartsRunMergesInTheIssuesRepository\|TestAWorkspacePartsPlanOutsideTheRepositoryFails)$'` | 통과 | 통과 | adapters·api |
| 57 | 워크스페이스 | PR 저장소 기준 검증 | #63 (#59) | `cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoPRRepo)$'`<br>`cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestCrossRepoVerifiesInThePRRepository\|TestCrossRepoPRNotInWorkspaceFails\|TestSameRepoKeepsTheIssueRepository\|TestCrossRepoBaseNotDefaultNeedsConfirming\|TestCrossRepoResolvesTheDefaultBranchOncePerInterval\|TestUnreadablePRURLWarnsOnce\|TestTargetKeyNamesThePRRepository\|TestCrossRepoApprovalWithRealGit)$'` | 통과 | 통과 | api |
| 58 | 운영 | 지식 저장소 | #56 (#24) | `cd backend && go test ./internal/service/ladoknowledge/ -count=1 -run '^(TestWriteNewNoteAndUpdate\|TestWritePermissions\|TestConcurrentWritesWithSameBase\|TestExternalEditIsAdopted\|TestWriteRefusals\|TestWriteNoteCap\|TestForeignAndClaim\|TestForeignByPathWithoutRootCommit\|TestUnreadableNoteIsNotWrittenOver\|TestFreshness\|TestFreshnessWithoutSourcesCallsNoGit\|TestFreshnessBaseRef\|TestIndexOfMissingFolderAndUnknownProject\|TestClaudeProjectDirName\|TestSlugify\|TestImportClaudeMemory\|TestImportClaudeMemoryPaths\|TestImportFromArchivedProject\|TestImportMakesOwner)$'`<br>`cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoPlanWorkerAllowsAKnowledgeNoteInLadosForm\|TestLadoPlanWorkerDenyMessageNamesTheKnowledgeForm\|TestLadoKnowledgeWriteSendsTheNoteAsTheSession\|TestLadoKnowledgeWriteShowsAChangedNote\|TestLadoKnowledgeWriteUsageErrors)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoProjectKnowledgeCard.test.tsx` | 통과 | 통과 | api·feboard |
| 59 | 운영 | 지식 정원사(보관·합치기) | #117 (#113) | `cd backend && go test ./internal/service/ladoknowledge/ -count=1 -run '^(TestGardenSettings\|TestGardenDueStaleCount\|TestGardenDueNoteCount\|TestGardenNothingToDoHolds\|TestGardenIndexOverflowHold\|TestGardenRunLifecycle\|TestGardenerWriteIsFresh\|TestGardenChangeLimit\|TestGardenFailedRunKeepsChanges\|TestGardenAttemptSessions\|TestGardenWorklistGroups\|TestGardenWorkspaceProject\|TestCutWorklist\|TestGardenLargestReports\|TestGardenDamagedState\|TestGardenRunNeedsLadoMode\|TestArchiveAndRestore\|TestArchivedRevisionsDoNotCollide\|TestWriteSessionsOnlyRefusals\|TestNoteCapAfterArchive\|TestOwnerRestore\|TestArchiveRetention\|TestLargestArchiveLog\|TestUnreadableArchiveLog\|TestArchivePermissions\|TestMerge\|TestMergeUndoesOnFailure\|TestNotesCreatedByRun)$'`<br>`cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestDueKnowledgeStartsAGardenerWithThePlanStage\|TestGardenAsksEachProjectEveryHalfHour\|TestOneGardenerRunsAtATime\|TestAGardenerWaitsWithoutAnAlert\|TestGardenerSpawnFailures\|TestAGardenerStopsOnceItsRunIsDone\|TestGardenerFailures\|TestGardenerGoesOnAfterARestart\|TestGardenerMessagesShowTheDomainReportCommand)$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^(TestWireLadoGatesKnowledgeGardenersOnTheirRun)$'` | 통과 | 통과 | api |
| 60 | 운영 | 로그 감시·대상별 이슈 저장소 | #88 (#87), #93 (#91) | `cd backend && go test ./internal/service/ladologwatch/ -count=1`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^(TestWireLadoLogWatchFollowsOnlyWhatIsTurnedOnAndClosesOnShutdown\|TestWireLadoLogWatchChecksTargetRepositoriesAgainstTheWorkspace)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoLogWatchCard.test.tsx src/renderer/components/lado/LadoCardWatch.test.tsx` | 통과 | 통과 | api·feboard |
| 61 | 운영 | 운영 DB SQL 통합 승인 | #98 (#97) | `cd backend && go test ./internal/service/ladodbchange/ -count=1`<br>`cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestDBChangesItemOnlyWhenTheSettingsAreOn\|TestDBChangesHoldTheIntegrationStatus\|TestMergeGateRefusesPendingDBChanges\|TestSettleTellsTheDBChangesFirst\|TestDBChangeSecretNamesExcludeTheRunnersVariables)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoDBChangeSettingsCard.test.tsx` | 통과 | 통과 | api·feboard |
| 62 | 운영 | 계정 한도 해제·0019 이동 | #94 (#92), #96 (#95) | `cd backend && go test ./internal/service/ladowatch/ -count=1 -run '^(TestLimitRecordsTheLoginAndLiftsWhenItChanges\|TestLaunchAccountLiftsWhenTheLoginChanged\|TestLimitHoldsWhenTheLoginIsTheSameOrUnknown\|TestLoginIsCheckedOnceAMinuteAKey\|TestLaunchDoesNotWaitForARunningCheck\|TestLiveLimitKeepsItsFirstLoginOverALaterRecord\|TestEarlyReleaseResumesLimitedWorkersOfEveryProject\|TestEarlyReleaseKeepsTheResumeCap\|TestReleaseAtTheResetWaitsForTheResumeDelay\|TestOlderSessionDoesNotHoldAnEarlyReleasedAccountAgain\|TestLimitAndReleaseTellEveryLadoProject\|TestReleaseAccountLimitByHand\|TestReleaseRecordsNoEmail\|TestParseLimitReadsTheRealMessages\|TestParseLimitTakesAResetJustPassedAsThisMinute)$'`<br>`cd backend && go test ./internal/service/agentaccounts/ -count=1 -run '^(TestAccountFingerprint)$'`<br>`cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^(TestLadoMigrate0019AddsAccountLimitReleaseColumns\|TestLadoMigrate0019ReleaseChecks\|TestLadoMigrate0019ReleasePublishesNothing\|TestLadoMigrate0019StepsKeep0018)$'`<br>`cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoLimitsTable\|TestLadoLimitsEmptyAndNoHint\|TestLadoLimitsJSON\|TestLadoLimitsRelease\|TestLadoLimitsUsageErrors\|TestLadoLimitsReleaseSurfacesDaemonErrors)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoAccountLimitRelease.test.tsx` | 통과 | 통과 | api·session·storage·feboard |
| 63 | 운영 | 자기 squash 병합 겹침 | #79 (#75) | `cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestTickKeepsTheApprovalOfAPRTheHostMerged\|TestTickRevokesWhenTheHostCannotBeRead\|TestTickKeepsTheApprovalOfASiblingTheHostMerged\|TestMergeGateDoesNotAskTheHostWhetherThePRMerged)$'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoApprovalRevokedAfterTheMergeCountsForTheMergedHead)$'` | 통과 | 통과 | api·storage |
| 64 | 운영 | 운영 기능 — 실제 로그 감시·SQL 없음 경로 | #88, #93, #98 | 병합 뒤 카나리 C6(본문 "병합 뒤 카나리 확인") | 해당 없음(격리 밖: 실제 Docker 로그·운영 DB. 병합 전에는 실사용으로 동작) | 병합 뒤 카나리 확인(C6) | 통합 |
| 65 | CI | macOS 건너뛰기 | #115 (#114) | main 최근 CI(`gh run list --repo LJY981008/agent-orchestrator-fork --branch main`)에서 macOS 작업이 skipped 이고 macOS 행렬 항목이 없는지 본다. 병합 뒤: PR head 의 모든 macOS 작업(upstream frontend.yml 의 macos-26-intel·macos-latest 포함)이 skipped 이고 queued 로 남지 않는지 `gh pr checks` | 통과(CI 52423438222(push, 25105b1cc8, 2026-12-29): mac-update-helper·mac-dmg-layout skipped, native 행렬은 ubuntu·windows) | 통과(CI 52463637105(PR #269, c5a81855bf, 2026-12-29): mac-update-helper·mac-dmg-layout skipped, queued 0, cli-e2e native 행렬은 ubuntu·windows) | merge·통합 |
| 66 | CI | SQLite race 시간(go / storage-race. #130 전에는 sqlite-race 6샤드) | #100 (#99) | main 최근 CI 와 PR head 의 storage-race 소요 시간·결론 | 통과(CI 52423438222(push, 25105b1cc8, 2026-12-29): storage-race success, 922초) | 통과(CI 52463637105(PR #269, c5a81855bf, 2026-12-29): storage-race 세 샤드 success — chat 394초, session_manager·store 261초, sqlite 498초) | merge·통합 |
| 67 | CI | Go·프런트·Gitleaks CI 전체(main 최근 실행) | #115, #100 | main 최근 CI 의 워크플로 결론. 병합 뒤: PR head 의 같은 워크플로와 ci-ok·Gitleaks | 통과(CI 52423438222(push, 25105b1cc8, 2026-12-29): ci-ok 와 go·frontend·cli-e2e 의 모든 작업 success(windows-workspace·cli-e2e native 포함). gitleaks 52423438227·Public boundary 52423438220·e2e-gate tests 52423438201 success) | 통과(CI 52463637105(PR #269, c5a81855bf, 2026-12-29): ci-ok 와 go·frontend·cli-e2e·mobile 의 모든 작업 success(windows-workspace·cli-e2e native windows 포함). gitleaks 52463637419·Public boundary 52463636998·e2e-gate tests 52463637007·Security audit 52463636969 success. ci-ok 밖의 Harness release feeds / live-feeds 는 `memcode-ai/memcode` releases 404 로 실패, 외부 원인) | merge·통합 |
| 68 | GitLab | GitLab MR AO 리뷰 제출(읽기 전용 리뷰어 정책 통과) | #142 | `cd backend && go test ./internal/adapters/agent/claudecode/ -count=1 -run '^(TestLadoReviewerSubmitAcceptsGitLabBatch)$'`<br>`cd backend && go test ./internal/adapters/chatdriver/claudeacp/ -count=1 -run '^(TestLadoReviewerPermissionPolicyGitLabBatch)$'`<br>`cd backend && go test ./internal/cli/ -count=1 -run '^(TestHooks_ReviewerPermissionRequestAnswersInsteadOfBlocking\|TestLadoReviewerHookGitLabBatch\|TestReviewSubmitBatchForwardsGitLabComments)$'`<br>`cd backend && go test ./internal/review/ -count=1 -run '^(TestGitLabPromptSubmitCommandsPassTheReviewerPolicy\|TestGitLabOnlyQueuePromptsUseSubmitComments\|TestMixedQueuePromptMarksEachGitLabMergeRequest)$'`<br>`cd backend && go test ./internal/service/review/ -count=1 -run '^(TestSubmitPostsGitLabReviewWithCommentsAndReviewedSHA)$'` | 통과 | 통과 | 통합 |
| 69 | 계획 | 오케스트레이터 이슈 쓰기 가드(계획 있는 작업의 이슈에 댓글·제목·본문 수정 거절, 지시문 규칙) | #134 | `cd backend && go test ./internal/cli/ -count=1 -run '^TestLadoIssueGuard'`<br>`cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestOrchestratorSectionKeepsOffIssuesWithAPlan\|TestCheckIssueWriteBlocksATaskWithAPlan\|TestCheckIssueWriteBlocksAPendingPlanRequest\|TestCheckIssueWriteAllows\|TestCheckIssueWriteRefusesAnUnreadableCheck)$'`<br>`cd backend && go test ./internal/service/ladolaunch/ -count=1 -run '^(TestLaunchValuesMarkOnlyTheLadoClaudeOrchestrator)$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoIssueWriteCheck'` | 통과 | 통과 | 통합 |
| 70 | 계획 | 이슈 변경 무시하고 승인(받아들인 스냅숏 저장·dispatch 기준·같은 리비전 재승인 이어 담기·main 서명) | #134 | `cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestApprovePlanAcceptingIssueStoresTheAcceptedSnapshot\|TestApprovePlanAcceptingIssueRefusesAnIssueThatChangedAgain\|TestApprovePlanAcceptingIssueWithoutAChangeIsAnOrdinaryApproval\|TestApprovePlanAgainCarriesTheAcceptedSnapshot\|TestDiffIssueSnapshotsListsEachChange\|TestViewShowsWhatChangedSinceTheExpectedSnapshot)$'`<br>`cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestIssueChangeAcceptedAtApproval)$'`<br>`cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoTaskPlanExpectedIssueSHA256)$'`<br>`cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^(TestLadoMigrate0024AcceptedIssueSnapshot\|TestLadoMigrate0024StepsKeepApprovals)$'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestApproveLadoPlanKeepsTheAcceptedIssueSnapshot)$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestLadoAPI_ApproveLadoPlanAcceptingIssueNeedsPresence\|TestLadoAPI_ApproveLadoPlanPassesTheAcceptedIssue\|TestLadoAPI_TaskViewShowsLadoIssueChanges)$'`<br>`npm --prefix frontend test -- src/main/lado-presence.test.ts src/renderer/components/lado/LadoIssueChanges.test.tsx src/renderer/components/lado/LadoTaskDialog.test.tsx` | 통과 | 통과 | 통합 |
| 71 | 운영 | upstream 동기화 PR 다루기(upstream 커밋 판정 제외·병합 커밋 기본 병합·정기 동기화 확인) | #136 | `cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestUpstreamCommitsLeftOutOfCommitMessages\|TestUpstreamForkAndMergeSubjectsAreStillJudged\|TestUpstreamOffOrChangedJudgesEveryCommit\|TestUpstreamDetailsUnchangedWithoutMergeCommits\|TestUpstreamApprovalForceFetchesAndPinsTheRef\|TestUpstreamWorkspaceChildAndFailedRead\|TestUpstreamDefaultMergeMethod\|TestGitCommitsExcludingAndRemoteURL)$'`<br>`cd backend && go test ./internal/service/pr/ -count=1 -run '^(TestLadoMergeMethodDefault)$'`<br>`cd backend && go test ./internal/service/ladoupstream/ -count=1`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^(TestWireLadoUpstreamSyncServesTheAPIAndStops)$'`<br>`cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^TestLadoMigrate0025'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoUpstreamSyncCard.test.tsx src/renderer/components/lado/LadoVerificationSection.test.tsx src/renderer/components/lado/LadoTaskDialog.test.tsx src/renderer/lib/lado-upstream-sync.test.ts` | 통과 | 통과 | 통합 |
| 72 | 채팅 | 사이드 대화 정리 백오프·세션 없음 완료(Claude 의 `-32603` "Session <id> not found" 를 지운 것으로, 그 밖의 실패는 fork 별 백오프) | #156 | `cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestReturnedForkSurvivesDaemonCrashForCleanup\|TestSideCleanupRetiresUnsupportedDeletion\|TestSideOpenFailureStopsHostBeforeDeletingFork\|TestSideCleanupPreservesOpenForkUntilClosed\|TestSideClosedCleanupSurvivesRecovery)$'`<br>`cd backend && go test ./internal/adapters/chatdriver/acp/ -count=1 -run '^(TestIsLadoForkSessionMissing\|TestLadoACPDeleteForkTreatsMissingClaudeSessionAsDeleted\|TestACPDeleteForkProtectsParentAndDecodesChild)$'` | 통과 | 통과 | 통합 |
| 73 | 자동화 | LADO 모드 읽기 전용 자동화(게이트 허용·거절 실패 기록·이어 쓰기 시작 기록·추가 허용 목록·훅·알림) | #135 | `cd backend && go test ./internal/service/automation/ -count=1 -run '^TestLado\|^TestNoLadoGateKeepsUpstreamScheduling$'`<br>`cd backend && go test ./internal/service/session/ -count=1 -run '^(TestLadoAutomationRefusalDoesNotPauseAutomaticStarts\|TestLadoTaskRequiredStillPausesTrackerIntake)$'`<br>`cd backend && go test ./internal/service/ladogate/ -count=1 -run 'Automation'`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestApplyLadoSetupHomeMarksReadOnlyAutomations\|TestChatResumeOfAReadOnlyAutomationIsMarkedAndRecorded)$'`<br>`cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoReadOnlyAutomation\|TestAnswerLadoPlanWorkerGivesAutomationsTheirDecision\|TestLadoAutomationAllowance)'`<br>`cd backend && go test ./internal/adapters/chatdriver/claudeacp/ -count=1 -run '^TestClaudeSessionMetaGivesReadOnlyAutomationsTheirToolLists$'`<br>`cd backend && go test ./internal/service/ladotask/ -count=1 -run '^TestReadOnlyAutomation'`<br>`cd backend && go test ./internal/service/ladonotify/ -count=1 -run '^(TestTickTellsFailedAutomationRunsOnce\|TestAutomationFailureNoticeNamesUnnamedAutomationByID)$'`<br>`cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^TestLadoMigrate0026'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run 'LadoAutomation\|TestAutomationClaimSupersedesStalePendingWithoutOverlap'`<br>`cd backend && go test ./internal/service/ladoautomation/ ./internal/domain/ -count=1 -run 'Automation\|Allowance\|Access'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoAPI_Automation'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run 'ReadOnlyAutomation\|AutomationGate'`<br>`npm --prefix frontend test -- src/main/lado-presence.test.ts src/renderer/components/AutomationsView.test.tsx src/renderer/components/lado/LadoAutomationAccessField.test.tsx src/renderer/components/lado/LadoAutomationAllowancesSection.test.tsx src/renderer/lib/lado-automations.test.ts` | 통과 | 통과 | 통합 |
| 74 | 자동화 | 자동화 워커 권한·보고 후 닫기(worker 접근값·presence·권한 천장·훅 가드·보고 후 실행 닫기·run-reports API) | #164 | `cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoAutomationReportClosesRun\|TestLadoAutomationReportedFailure\|TestLadoWorkerAutomationLists)$'`<br>`cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^TestLadoMigrate002[67]'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoAutomationAccessWorkerNeedsPresence\|TestLadoAutomationRunReports)$'`<br>`cd backend && go test ./internal/service/ladogate/ -count=1 -run 'Automation\|Worker'`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run 'Automation'`<br>`cd backend && go test ./internal/cli/ -count=1 -run 'WorkerAutomation'`<br>`cd backend && go test ./internal/adapters/chatdriver/claudeacp/ -count=1 -run '^TestClaudeSessionMetaGivesWorkerAutomationsRefusedTools$'`<br>`cd backend && go test ./internal/service/ladotask/ -count=1 -run 'WorkerAutomation'`<br>`cd backend && go test ./internal/service/automation/ -count=1 -run '^TestLado\|^TestNoLadoGateKeepsUpstreamScheduling$'`<br>`cd backend && go test ./internal/service/ladoautomation/ -count=1 -run '^(TestSetAccessWorkerNeedsPresence\|TestRunReports)$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoAPI_Automation'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run 'WorkerAutomation\|ReadOnlyAutomation\|AutomationGate'`<br>`npm --prefix frontend test -- src/main/lado-presence.test.ts src/renderer/components/AutomationsView.test.tsx src/renderer/components/lado/LadoAutomationAccessField.test.tsx src/renderer/components/lado/LadoAutomationAllowancesSection.test.tsx src/renderer/components/lado/LadoAutomationRunReport.test.tsx src/renderer/lib/lado-automations.test.ts` | 통과 | 통과 | 통합 |
| 75 | 채팅 | 질문·승인 재생 멱등(provider item 이 있는 승인·질문도 같은 턴에서 끝난 요청의 재생은 되살리지 않고 blocked 도 보고하지 않음, 다른 턴의 같은 id 는 지금처럼 되살려 blocked 보고. 턴 행을 못 찾은 provider turn 도 되살림. upstream `conversation_store.go` `UpsertActivity`·`settledInteractionReplay`·`replayedInRowTurn`·`WithInteractionReplay`(투영이 건너뜀을 context 로 알림), `controller.go` `apply`·`afterProject`·`reportInteractionRequested`·`interactionReplayed`, `codexappserver/conversation.go` `handleServerRequest`(빈 `turnId` 승인을 진행 중인 턴으로) 를 고침) | #105 | `cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^TestLadoInteractionReplay'`<br>`cd backend && go test ./internal/service/chat/ -count=1 -run '^TestLadoInteractionReplay'`<br>`cd backend && go test ./internal/adapters/chatdriver/codexappserver/ -count=1 -run '^TestLadoToolApprovalWithoutTurnNamesTheActiveTurn$'` | 통과 | 통과 | 통합 |
| 76 | 계획 | 승인 묶음(오케스트레이터 제안·채팅 카드·한 증명 전부 승인·단계 대기·선행 실패와 대기 순환은 review_required, upstream 공유: `SessionChatSurface.tsx` 의 `connectorDock` 감싸기, `preload.ts`·`bridge.ts`·`src/renderer/test/setup.ts` 의 `approveBundle`, `httpd/api.go`·`daemon.go` 배선) | #141 | `cd backend && go test ./internal/domain/ -count=1 -run '^(TestValidateLadoApprovalBundleItems\|TestLadoApprovalBundleWaits\|TestLadoBundleWaitReaches)$'`<br>`cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^TestLadoMigrateApprovalBundles$'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestApproveLadoPlanBundle\|TestInsertLadoApprovalBundle)'`<br>`cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestApprovePlans\|TestOrchestratorSectionProposesApprovalBundles)'`<br>`cd backend && go test ./internal/service/ladobundle/ -count=1`<br>`cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestAnEntryWaitsUntilItsPredecessorsMerged\|TestAFailedPredecessorSendsTheEntryToReview\|TestAWaitCycleSendsTheEntryToReview\|TestAnEntryWithoutWaitsDispatchesAsBefore\|TestAnEarlierEntryWaitingForThisTaskHoldsNoPaths)$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run 'Bundle'`<br>`cd backend && go test ./internal/cli/ -count=1 -run '^TestLadoBundlePropose'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^TestLadoBundleProposalsGoThroughTheDaemonWiring$'`<br>`npm --prefix frontend test -- src/main/lado-presence.test.ts src/renderer/lib/lado-bundles.test.ts src/renderer/components/chat/LadoApprovalBundleDock.test.tsx src/renderer/components/lado/lado-task-status.test.ts src/renderer/components/chat/SessionChatSurface.test.tsx` | 통과 | 통과 | 통합 |
| 77 | PR | 같은 번호 PR 스레드 닫기(호출 세션·스레드 id 로 좁힘, 겹친 저장소 문구) | #175 | `cd backend && go test ./internal/service/pr/ -count=1 -run '^TestLadoResolveComments'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^TestLadoListActivePRsByNumber$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoPRResolve'`<br>`cd backend && go test ./internal/cli/ -count=1 -run '^TestLadoPRResolveComments'` | 통과 | 통과 | 통합 |
| 78 | 운영 | 규칙 초안 배경 호출의 사용량 건너뛰기(`session_manager/chat_spawn.go` `runRecordBackgroundTask` 의 `!isLadoBackgroundTaskID(rec.ID)` 조건, `RunLadoBackgroundTask` 의 합성 기록 `lado-rules-<uuid>`) | #172 (#125) | `cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestRunLadoBackgroundTaskUsesHarnessModelAndSkipsUsage\|TestRunLadoBackgroundTaskHookKeepsSessionUsage\|TestIsLadoBackgroundTaskID)$'`<br>`cd backend && go test ./internal/service/ladoproposal/ -count=1`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^TestLadoRuleProposalWiredEndToEnd$'` | 통과 | 통과 | 통합 |
| 79 | 계획·실행 | 워커 규칙 상한·읽기 전용 닫힌 판정(`service/chat/service.go` `startLocked` 의 `ladoStartsReadOnly` — 게이트의 `ReadOnlySession` 또는 시작 env 의 `AO_LADO_PLAN_WORKER=1` 이면 읽기 전용, bypass 에서도 훅이 계획 워커 쓰기·LADO 워커 push 를 막음) | #176 (#171) | `cd backend && go test ./internal/service/chat/ -count=1 -run '^TestLadoReadOnlyMarkStartsReadOnlyWithoutTheGate$'`<br>`cd backend && go test ./internal/cli/ -count=1 -run '^(TestHooksKeepAPlanWorkerReadOnlyInBypassMode\|TestHooksGuardALadoWorkerInBypassMode)$'`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestCodexChatSpawnOfAReadOnlyLadoSessionCarriesTheMark\|TestApplyLadoSetupHomeMarksCodexReadOnlySessions)$'` | 통과 | 통과 | 통합 |
| 80 | 채팅 | 루프백 사람 이름 입력 차단(`httpd/router.go` 의 `ladoDesktopMiddleware`, chat `service.go` `Resolve`·`ResolveInput`·`history.go` `EditMessage`·`queue.go` `EditQueuedTurn` 첫 줄 게이트, `frontend/src/main.ts` 의 `installLadoDesktopOrigin`) | #180 (#143) | `cd backend && go test ./internal/httpd/ -count=1 -run '^(TestLadoDesktopMiddleware.*\|TestRouterCarriesTheDesktopOriginToHandlers)$'`<br>`cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestLadoGateRefusesAPersonsInputBeforeTheController\|TestLadoGateLetsAnAllowedAnswerThrough)$'`<br>`cd backend && go test ./internal/service/ladogate/ -count=1 -run '^TestHumanInput'`<br>`cd backend && go test ./internal/service/ladopresence/ -count=1`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^TestUserAuthoredSendToALadoWorkerNeedsTheDesktopApp$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^TestLadoHumanInput'`<br>`npm --prefix frontend test -- src/main/lado-desktop-origin.test.ts` | 통과 | 통과 | 통합 |
| 81 | 리뷰 | 리뷰·검증 지표와 요약 선택 제안 가르기(`service/ladometrics` 프로젝트 지표·병합 뒤 수정 커밋·병렬 효율, 검증 항목 실패 기록 `lado_verify_item_fails`, 리뷰 수정 요청 요약의 선택 제안 가르기, `httpd/api.go`·`daemon.go` 배선) | #182 (#126) | `cd backend && go test ./internal/service/ladometrics/ -count=1`<br>`cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestRecordItemFails\|TestRecordItemFailsWritesOnChange\|TestVerifyRecordsItemFails\|TestCommitsAfterMerge\|TestCommitsAfterMergeNeedsDatedGit\|TestParseDatedCommits)$'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoMetrics.*\|TestListLadoVerificationsForExecutionsFirstSeen\|TestLadoVerifyItemFailsOpenClearAndList)$'`<br>`cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^TestLadoMigrateVerifyItemFails$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoAPI_ReviewMetrics'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^TestLadoReviewMetricsWiringWithoutVerify$'`<br>`cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoVerifyFailClears\|TestLadoVerifyItemFailValidateOpen)$'`<br>`npm --prefix frontend test -- src/renderer/hooks/useLadoReviewMetrics.test.tsx src/renderer/components/lado/LadoReviewMetricsCard.test.tsx src/renderer/components/lado/LadoParallelEfficiencySection.test.tsx src/renderer/lib/lado-metrics.test.ts` | 통과 | 통과 | 통합 |
| 82 | 계획·실행 | 완료 판정(별도 모델·enforce 되돌리기·병합·통합 승인 보류, 판정 세션 읽기 전용 훅, `preload.ts`·`bridge.ts`·`src/renderer/test/setup.ts`·`fake-bridge.ts` 의 presence 함수, `sync-tray-catalog.mjs` 의 확인창 키, `RunsSection.tsx`·`useLado.ts` 설정 카드) | #183 (#122) | `cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoCompletion.*\|TestNewLadoCompletionCheck\|TestLadoJudgeClientRequestID)$'`<br>`cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^TestLadoMigrateCompletion$'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoCompletionCheckLifecycle\|TestLadoCompletionSettingsStore\|TestUseLadoPresenceProofOnce)$'`<br>`cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestCompletion.*\|TestJudgeSection\|TestJudgeRecheck)$'`<br>`cd backend && go test ./internal/service/ladoqueue/ ./internal/service/ladousage/ ./internal/service/ladoverify/ ./internal/service/ladowatch/ -count=1 -run '^TestCompletion'`<br>`cd backend && go test ./internal/service/ladogate/ -count=1 -run '^(TestAuthorizeSpawnGrantsJudgesOnlyToLADO\|TestJudgeAndOtherLadoIDsDoNotCross\|TestJudgesStayAtTheRulesCeilingAndReadOnly)$'`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestLadoCompletionJudgeIsMarked\|TestMarkLadoReadOnlyEnvDropsJudgeMarkOfOtherSessions)$'`<br>`cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoCompletion.*\|TestLadoJudge.*\|TestAnswerLadoPlanWorkerJudgeBranchOrder\|TestHooksKeepAJudgeReadOnlyInBypassMode)$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoAPI_Completion'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^TestLadoCompletionE2E'`<br>`npm --prefix frontend test -- src/renderer/lib/lado-completion.test.ts src/renderer/components/lado/LadoCompletionChecks.test.tsx src/renderer/components/lado/LadoCompletionSettingsCard.test.tsx src/main/lado-presence.test.ts src/renderer/components/settings/RunsSection.test.tsx` | 통과 | 통과 | 통합 |
| 83 | 운영 | LADO 자가 개선의 로그 탭·배선(`daemon/daemon.go` 의 `ladoselfwatch.NewTap()`·`installLadoSelfWatchDefault`(`slog.SetDefault`)·`log` 를 `tap.Handler` 로 감싸기, `wireLadoGate`·`wireLadoSelfWatch`·`SetSelfAnalyses`·`SetSelfAnalysts`·`Start`·`Wait`·`APIDeps` 줄, `httpd/api.go` `LadoSelfWatch`, `controllers/lado_projects.go` `registerSelfWatch`) | #199 (#170) | `cd backend && go test ./internal/daemon/ -count=1 -run '^TestWireLadoSelfWatch'`<br>`cd backend && go test ./internal/service/ladoselfwatch/ -count=1` | 통과 | 통과 | 통합 |
| 84 | 규칙 | 규칙 운용 모드(observe·enforce)와 반복 차단 상한(`preload.ts` 의 `lado.presence.changeRule` operation 갈래, `sync-tray-catalog.mjs` 의 확인창 키, `RulesSection.tsx` 운용 모드 배지·전환·관찰 사례, 10개 로케일) | #200 (#124) | `cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoRuleOperationKeepsOldHashes\|TestLadoRuleOperationApplies\|TestLadoCommitMessagesRuleOperationDetails)$'`<br>`cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^TestLadoMigrateRuleOperation$'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoRuleVersionOperationRoundTrips\|TestLadoRuleOutcomesRecordCountAndList)$'`<br>`cd backend && go test ./internal/service/ladopolicy/ -count=1 -run '^(TestOperationChange.*\|TestViewsReadObservationsOnlyForRulesWithAnOperation\|TestUnprotectedMechanicalBuiltinsStartObserving\|TestSnapshotCarriesObserveOperation\|TestSnapshotFormatIsLadoPolicy5)$'`<br>`cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestObserveRuleRecordsCommitMessagesWithoutBlocking\|TestEnforceRule.*\|TestBlockLimit.*\|TestRuleOutcomeRemovedWhenTheHeadPasses)$'`<br>`cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^TestWorkerPromptAsksForEvidence$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoAPI_(RulesCarryTheirOperation\|UpdateRuleOperation\|RuleObservations\|OperationChangeEndToEnd\|VerificationCarriesRuleOperation)$'`<br>`npm --prefix frontend test -- src/preload.test.ts src/main/lado-presence.test.ts src/renderer/components/settings/RulesSection.test.tsx src/renderer/components/lado/LadoVerificationSection.test.tsx src/renderer/lib/lado.test.ts` | 통과 | 통과 | 통합 |
| 85 | 계획 | 승인 묶음 확인창 요약(단계별 한 줄·이슈 접두어·묶음 밖 대기·위험·규칙 스냅숏 요약, `sync-tray-catalog.mjs` 의 `lado.presence.bundle.*` 키 교체) | #195 (#177) | `npm --prefix frontend test -- src/main/lado-presence.test.ts src/renderer/components/chat/LadoApprovalBundleDock.test.tsx` | 통과 | 통과 | 통합 |
| 86 | 계획·실행 | 파트별 리뷰·경계 리뷰(`daemon/daemon.go` 의 APIDeps `LadoPartReviewSubmitter`·`LadoPartReviews` 두 줄, `httpd/api.go` 의 같은 두 필드와 LadoController 의 `PartReviewSubmitter`·`PartReviews` 두 항목, `sync-tray-catalog.mjs` 의 `lado.presence.integration.partReviewUnapproved`·`lado.partReview.state.*` 키, upstream 테스트 `service/session/kept_artifacts_test.go` 시계) | #197 (#106) | `cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoPartReviewer.*\|TestParseLadoPartReviewerClientRequestIDRefusesOtherForms\|TestParseLadoRunClientRequestIDSkipsPartReviewers\|TestLadoPartReviewStateSettledAndApproved\|TestLadoReviewDetailsWithoutPartsKeepsItsJSON\|TestResolveLadoStageAgentsBoundaryReviewHarness\|TestLadoBoundaryReviewHarness)$'`<br>`cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^TestLadoMigratePartReviews$'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoPartReviewsInTheStore\|TestLadoPartReviewReportsAndVerdictSeen)$'`<br>`cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestAPartMergesOnlyOnceItsReviewerApproves\|TestAnApprovedHeadThatMovedOpensTheNextRound\|TestFindingsGoToThePartWorkerAndTheNextRoundReadsTheFixes\|TestTheThirdRoundOfChangesHandsTheFindingsOver\|TestUnapprovedPartsReachTheIntegrationWorker\|TestAQuietReviewerIsRemindedThenReplaced\|TestCancellingATaskStopsItsPartReviewers\|TestAReviewerStartedBeforeAStopIsLinked\|TestASubmissionIsChecked\|TestPartReviewPromptsNameTheRepositoryFolders\|TestAPartIsReviewedOnlyAfterItsCompletionCheckPasses\|TestCheckedRangesEndAtTheCheckedHeads)$'`<br>`cd backend && go test ./internal/service/ladogate/ -count=1 -run '^(TestAuthorizeSpawnGrantsPartReviewersOnlyToLADO\|TestPartReviewGrantsAreNotDispatchGrants\|TestPartReviewersStayReadOnlyAtTheRulesCeiling)$'`<br>`cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestPartReviewerSection\|TestPartReviewerSectionText\|TestRecheckPartReviewer)$'`<br>`cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestBoundaryReviewerSection\|TestQuoteFindingsCuts\|TestEvaluateReviewWithPartReviews\|TestEvaluateReviewWithoutPartReviewsKeepsTheDetails\|TestEvaluateReviewBoundaryModel\|TestLastPartReviews\|TestTickReviewsAPartsRunsIntegration)$'`<br>`cd backend && go test ./internal/service/ladopolicy/ -count=1 -run '^(TestAgentChangedAcrossLadoPolicy4\|TestSnapshotFormatIsLadoPolicy5)$'`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^TestLadoPartReviewersAreMarked$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestLadoAPI_SubmitPartReview\|TestLadoAPI_TaskPartsCarryTheirReviews\|TestLadoVerifyDetailsCarryPartReviews)$'`<br>`cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoPartReviewer.*\|TestOtherReadOnlySessionsRefuseThePartReviewSubmit\|TestAnswerLadoPlanWorkerUsesThePartReviewersDecision\|TestHooksAnswerAPartReviewersToolCalls\|TestLadoPartReviewSubmit.*)$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^(TestLadoReviewerSectionAddsTheBoundary\|TestLadoSetupWiringAddsTheBoundarySection\|TestLadoBoundaryReviewerReadsTheApprovedValueAndTheProjectReviewer)$'`<br>`cd backend && go test ./internal/service/session/ -count=1 -run '^TestDeleteExpiredKeepsArtifactsOfTheSessionsItDeletes$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoParts.test.tsx src/renderer/components/lado/LadoVerificationSection.test.tsx src/renderer/components/lado/LadoStageAgentsCard.test.tsx src/main/lado-presence.test.ts` | 통과 | 통과 | 통합 |
| 87 | 실행 | 사람 차례 실행의 작업 칸 놓기(성공 보고 뒤 idle·waiting_input 인 integration_pending·integrating 단독·통합 실행은 작업 칸에서 빠지고 다시 일하면 다시 센다, 워커 칸·겹침은 그대로, 카드의 "실행 칸을 쓰지 않음") | #202 (#190) | `cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoExecutionReleasesSlot\|TestLadoRunLoadCountsTasksOnly)$'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^TestLadoRunLoadReleasesTasksThatWaitForAPerson$'`<br>`cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestAPersonsTurnLeavesItsTaskSlot\|TestAPersonsTurnStillHoldsItsPaths\|TestAPersonsTurnStillTakesAWorkerSlot)$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoAPI_SlotReleasedWhileTheRunWaitsForAPerson$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/lado-task-status.test.ts` | 통과 | 통과 | 통합 |
| 88 | 채팅 | Claude in Chrome native host 매니페스트가 가리키는 세션 홈 지키기와 진단(`daemon/daemon.go` 의 `ladoSetupDeps` 리터럴 `keepHomePaths: ladoNativeHostKeepPaths(cfg)` 한 필드, 10개 로케일의 `lado.settings.claudeChrome.hostBroken`·`hostBrokenHint`·`desktopHost`·`desktopHostHint`, AGENTS.md·CLAUDE.md 의 매니페스트 읽기 예외 문장) | #204 (#185) | `cd backend && go test ./internal/service/ladochrome/ -count=1 -run '^(TestNativeHostsReportEachManifestsState\|TestDefaultNativeHostLocationsReadsBothConfigRoots)$'`<br>`cd backend && go test ./internal/service/ladosetup/ -count=1 -run '^(TestCleanupHomesKeepsHomesTheNativeHostPointsInto\|TestCleanupHomesKeepsTheNativeHostManifestsTarget)$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^(TestLadoNativeHostKeepPathsNamesTheManifestsTarget\|TestWireLadoChromeInstallsTheLaunchSourceAndHomesRoot)$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoAPI_ClaudeChromeNativeHosts$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoClaudeChromeSection.test.tsx src/renderer/lib/lado-chrome.test.ts` | 통과 | 통과 | 통합 |
| 89 | 채팅 | 오케스트레이터 자동 정리(오래 쉬고 큰 오케스트레이터 채팅을 사람 메시지 전에 메모 남기고 비움, hibernated 동기 깨우기, 메모 실패면 정리 없이 원문 1회, 경계 `trigger: auto`, 프로젝트 설정 3열·카드, 미터 옆 '메모 남기고 새 대화' 버튼과 공유 정리 훅) | #206 (#186) | `cd backend && go test ./internal/service/chat/ -count=1 -run '^TestAutoClear'`<br>`cd backend && go test ./internal/domain/ -count=1 -run '^TestLadoOrchestratorAutoClearValid$'`<br>`cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^(TestLadoMigrateOrchestratorAutoClear\|TestReopenLeavesLadoTrackUnchanged)$'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoProjectOrchestratorAutoClearDefaultsOn\|TestSetLadoProjectOrchestratorAutoClear)$'`<br>`cd backend && go test ./internal/service/ladoproject/ -count=1 -run '^(TestUpdateSettingsChangesTheOrchestratorAutoClear\|TestUpdateSettingsRejectsAnOutOfRangeOrchestratorAutoClear)$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoAPI_PutProjectOrchestratorAutoClear$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^TestWireLadoInstallsTheOrchestratorAutoClearSettings$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoProjectOrchestratorAutoClearCard.test.tsx src/renderer/components/chat/useContextClearAction.test.tsx src/renderer/components/chat/ContextClearButton.test.tsx src/renderer/components/chat/ChatWorkspace.test.tsx src/renderer/types/conversation.test.ts` | 통과 | 통과 | 통합 |
| 90 | 실행 | 막지 않는 질문(`ao report --done --question` 1~5개 → 보고는 질문 없는 done 과 같이 정산, 질문은 Ask 탭 '답 대기 (작업은 완료)' 절에 원문 그대로, Needs you·Gone·7일 창 밖, 사이드바 보조 배지 → 답하면 워커가 아니라 오케스트레이터 알림 한 번(두 번째 답은 LADO_ASK_NOT_OPEN), 닫기는 알림 없음, webhook 은 첫 줄만; 공유 파일 `service/report/service.go` 의 `createReport` 훅, `store/report_store.go` 의 `insertReportTx`, `cli/report.go` 의 `--question`, `controllers/dto.go`·`reports.go` 의 `questions`, `daemon/daemon.go` 의 `wireLadoAsk` 위치와 `Questions: ladoAsk`, `using-ao/commands/report.md` 의 `--question` 단락, i18n 10개 로케일의 `lado.ask.*` 키 8개) | #205 (#191) | `cd backend && go test ./internal/domain/ -count=1 -run '^(TestValidateLadoReportQuestionsRefuses\|TestValidateLadoReportQuestionsKeepsText\|TestLadoReportQuestionAskKey\|TestIsLadoReportQuestionClientRequestID\|TestLadoNoticeReportQuestionAnswerIn)$'`<br>`cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^TestLadoMigrateReportQuestions$'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestCreateReportWithLadoQuestions\|TestAddLadoAskAnswerWithNotice)$'`<br>`cd backend && go test ./internal/service/report/ -count=1 -run '^(TestCreateWithoutQuestionsKeepsTheStorePath\|TestCreateRefusesQuestionsOutsideADoneReport\|TestCreateDoneWithQuestionsSettlesLikeDone)$'`<br>`cd backend && go test ./internal/service/ladoask/ -count=1 -run '^(TestReportQuestionsAreNonBlockingAsks\|TestReportQuestionsOnlyFromLadoWorkers\|TestAnswerReportQuestionQueuesOneOrchestratorNotice\|TestAnswerReportQuestionRefusesABlankAnswer\|TestResolveReportQuestionOfALiveWorker\|TestRealStoreReportQuestions)$'`<br>`cd backend && go test ./internal/cli/ -count=1 -run '^(TestReportQuestionsAreSentInOrder\|TestReportQuestionsRefusedBeforeRequest)$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestReportsAPI_LadoQuestions\|TestLadoAPI_ListProjectAsks)$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^TestLadoAskReportQuestionWiring$'`<br>`cd backend && go test ./internal/webhook/ -count=1 -run '^TestLadoNoticeTitleIsTheFirstLine$'`<br>`cd backend && go test ./internal/service/ladoqueue/ ./internal/service/ladotask/ -count=1 -run '^(TestEveryDoneWorkerPromptNamesTheQuestionFlag\|TestOrchestratorSectionHandlesReportQuestionAnswers)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoAskNonBlocking.test.tsx src/renderer/components/lado/LadoAskPanel.test.tsx src/renderer/components/lado/LadoAskCountBadge.test.tsx src/renderer/lib/lado-asks.test.ts` | 통과 | 통과 | 통합 |
| 91 | 실행 | LADO 워커 첫 컨텍스트(`lado:` 세션은 관리 항목이 없어도 린 홈 — 개인 md·rules·스킬·플러그인 키·사용자 mcpServers 없음, `autoMemoryEnabled:false`, 기준 `skills/synced` 링크; 실행 env `CLAUDE_CODE_DISABLE_AUTO_MEMORY`·`ENABLE_CLAUDEAI_MCP_SERVERS`·`AO_LADO_SESSION`; Chat 지연 도구 disallowedTools; 역할별 AO 프롬프트 절 거르기 — 공유 파일 `session_manager/manager.go` `buildSystemPrompt` 끝 두 줄; 흡수 화면 auto_memory 줄과 i18n 10개 로케일의 `lado.setup.reason.autoMemory`·`notAdoptedStaysOut` 키, 바뀐 `pluginsStay` 문구) | #209 (#187) | `cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoWorkerContextRoleOf\|TestLadoWorkerContextLaunchEnv\|TestLadoWorkerTrimmedTools\|TestLadoWorkerHomeDroppedSettingKeys)$'`<br>`cd backend && go test ./internal/service/ladocontext/ -count=1`<br>`cd backend && go test ./internal/service/ladosetup/ -count=1 -run '^(TestLeanHome.*\|TestInventoryMarksAutoMemoryNever\|TestClaudeHomeDeliversProjectItems)$'`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestLadoWorkersGetTheContextEnv\|TestLadoTrimHeadingsAppearInAssembledPrompts\|TestLadoWorkerPromptKeepsWhatEachRoleUses\|TestLadoWorkerPromptLeavesOtherSessionsAlone\|TestLadoTrimWorkerPromptCutsWholeSections)$'`<br>`cd backend && go test ./internal/adapters/chatdriver/claudeacp/ -count=1 -run '^TestClaudeSessionMetaTrimsLadoWorkerTools$'`<br>`cd backend && go test ./internal/cli/ -count=1 -run '^TestLadoContext'`<br>`npm --prefix frontend test -- src/renderer/components/lado/setup/lado-setup-view.test.ts src/renderer/lib/lado-errors.test.ts` | 통과 | 통과 | 통합 |
| 92 | 실행 | Ask 탭 승인 목적 줄·질문 형식(채팅 승인 Ask 의 Question 첫 줄은 `LadoApprovalHeadlineOf` 헤드라인(reason → input.description → 아는 도구의 파생 요약), 빈 줄 뒤 원본 명령; 승인 카드 맨 위 문장·파생 요약 줄·resolved 행 목적 줄; LADO 모드 Ask 워커의 needs_input 은 첫 줄이 140자 이하 질문(?/？)이 아니면 400 `LADO_ASK_QUESTION_FORMAT`; stuck 은 질문을 끊지 않음; resolve-comments 실패만 `--stuck`; 공유 파일 `service/report/service.go` 의 `Deps.CheckNote` 훅, `daemon/daemon.go` 의 `CheckNote: ladoAsk.CheckReport`, `lifecycle/reactions.go` 의 `--stuck` 안내, `ChatTimelineItems.tsx` 의 `ApprovalCard`·`ResolvedApprovalRow`, i18n 10개 로케일의 `lado.approvalHeadline.*` 5개·`lado.ask.*` 5개 키) | #207 (#192) | `cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoApprovalHeadlineOfFixture\|TestLadoApprovalHeadlineOfOddDetails\|TestLadoApprovalHeadlineText\|TestLadoApprovalQuestion\|TestCheckLadoAskQuestion\|TestLadoAskQuestionRisky\|TestLadoAskQuestionFirstLine)$'`<br>`cd backend && go test ./internal/service/report/ -count=1 -run '^(TestCreateRefusedByCheckNoteStoresNothing\|TestCreatePassedByCheckNoteStores\|TestCheckNoteRunsAfterTheSessionChecks\|TestCreateWithoutCheckNoteIsUnchanged)$'`<br>`cd backend && go test ./internal/service/ladoask/ -count=1 -run '^(TestCheckReportRefusesANeedsInputThatIsNotAQuestion\|TestCheckReportPassesAQuestion\|TestCheckReportChecksOnlyLadoAskWorkersNeedsInput\|TestCheckReportPassesWhenTheSettingsCannotBeRead\|TestListKeepsTheQuestionOpenAfterAStuckReport\|TestChatApprovalAskLeadsWithThePurpose\|TestChatApprovalAskInEnglishDerivesAHeadline\|TestChatApprovalAskWithoutAHeadlineKeepsTheSummary)$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^TestLadoAskQuestionCheckWiring$'`<br>`cd backend && go test ./internal/service/ladotask/ -count=1 -run '^TestOrchestratorSectionHandlesLadoWorkersStuckReports$'`<br>`cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestAskFormParagraphIsTheWrittenForm\|TestNeedsInputNoteExamplesPassTheQuestionCheck\|TestAskWorkerPromptsCarryTheQuestionForm\|TestDecisionPlaceholdersAreQuestions\|TestOwnerPromptsTellHowToResolveReviewThreads\|TestWorkerPromptOfAGitHubTaskHasNoMergeRequestOptions\|TestIntegrationPromptTellsHowToOpenTheMergeRequest\|TestEveryWorkerPromptNamesTheReservedMigrationNumber)$'`<br>`cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^TestTickAsksARestingWorkerToResolveReviewThreads$'`<br>`cd backend && go test ./internal/lifecycle/ -count=1 -run '^TestReviewCommentsMessage_'`<br>`npm --prefix frontend test -- src/renderer/lib/lado-approval-headline.test.ts src/renderer/lib/lado-approval-headline.fixture.test.ts src/renderer/lib/lado-question.test.ts src/renderer/components/chat/ChatTimelineItems.test.tsx src/renderer/components/lado/LadoAskPanel.test.tsx` | 통과 | 통과 | 통합 |
| 93 | 지식 | 지식 정원사 보류·목차 단계적 축약·확인 필요 비율·정원사 단계(조건을 풀지 못한 run 의 트리거는 cooldownHours(기본 168h) 동안 보류, 더 나빠짐·조건 사라짐·기한에 풀림, 보류마다 오케스트레이터 알림 한 번, 목차는 제목 상한→제목 빼기→노트 빼기, 확인 필요 기준 `max(staleCount, ⌈노트×staleRatio/100⌉)`·7일 유예, 단계 모델 `garden`(비우면 계획 단계 값, LADO 마이그레이션 0040), 지식 카드 설정 두 줄·보류 줄, 단계 모델 카드 정원사 묶음, i18n 10개 로케일의 `lado.stageAgents.*garden*` 4개·`lado.knowledge.garden.*` 14개 키) | #208 (#188) | `cd backend && go test ./internal/domain/ -count=1 -run '^(TestRenderLadoKnowledgePromptIndexShortensTitles\|TestRenderLadoKnowledgePromptIndexTruncates\|TestRenderLadoKnowledgePromptIndexPriority\|TestLadoKnowledgeGardenSettings\|TestLadoGardenWorse\|TestLadoNoticeGardenHeld\|TestLadoStageParent\|TestResolveLadoStageAgentsOrder\|TestValidateLadoStageAgents)$'`<br>`cd backend && go test ./internal/service/ladoknowledge/ -count=1 -run '^(TestGardenNothingToDoHolds\|TestGardenIndexOverflowHold\|TestGardenRunOutcomes\|TestGardenFailedRunHolds\|TestGardenDueSettlesUnmeasuredRun\|TestGardenStaleRatioAndGrace\|TestGardenReadsOldFile\|TestGardenDroppedLinesLeastLikelyFirst)$'`<br>`cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestAGardenerRunsTheGardenStage\|TestGardenHoldsNoticeTheOrchestratorOnce)$'`<br>`cd backend && go test ./internal/service/ladostage/ -count=1 -run '^TestProjectView$'`<br>`cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^(TestLadoMigratePartReviews\|TestReopenLeavesLadoTrackUnchanged)$'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^TestLadoStageAgentsReplaceAScope$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestLadoAPI_KnowledgeGardenRoutesWithTheRealService\|TestLadoAPI_KnowledgeGardenRoutesPassTheRequest\|TestLadoAPI_StageAgentsProject)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoProjectKnowledgeCard.test.tsx src/renderer/components/lado/LadoProjectSection.test.tsx src/renderer/components/lado/LadoStageAgentsCard.test.tsx` | 통과 | 통과 | 통합 |
| 94 | 실행 | 실행 워커의 격리 브라우저(single·파트·통합 워커만 `AO_LADO_BROWSER=1` 표시를 받아 `ao lado browser` 로 세션 전용 Playwright CLI·Chromium 을 쓰고 읽기 전용 역할은 거절, `<data>/lado/browser/<key>/` 격리 env·세션 밖 명령 거절, Standing 의 `## Browser (LADO)` 절과 verify 스크린샷 문장, `daemon/daemon.go` 의 `wireLadoGate(..., cfg.DataDir, log)` 인자·`startLadoBrowser` 시작 줄·`<-ladoBrowserDone` 대기 줄 — 시작 때 내장 스킬 쓰기와 끝난 세션 폴더 정리) | #210 (#189) | `cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoBrowserEnabledFor\|TestLadoBrowserSessionKeyAndPaths)$'`<br>`cd backend && go test ./internal/service/ladobrowser/ -count=1`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestApplyLadoSetupHomeMarksLadoBrowserRoles\|TestCodexChatSpawnCarriesTheLadoBrowserMark)$'`<br>`cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoBrowser\|TestReadOnlyLadoRolesAreRefusedTheBrowser)'`<br>`cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestBrowserSectionReachesOnlyExecutionWorkers\|TestStandingPlacesTheBrowserSection)$'`<br>`cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestVerifySkillParagraph\|TestIntegrationVerifySkills\|TestDispatchNamesTheVerifySkillOfTheBase)$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^(TestWireLadoGivesBothPromptSourcesTheBrowserSection\|TestStartLadoBrowserWritesTheSkillAndStopsWithCtx)$'` | 통과 | 통과 | 통합 |
| 95 | 실행 | 늘 하는 명령 자동 허용(LADO 실행 워커의 자기 ao 명령·워크트리 읽기·빌드·테스트·산출물 폴더 쓰기·`ao lado browser` 의 좁은 명령을 모드와 상관없이 한 번 허용, 기본값은 Ask, 모든 차단 뒤에서 판정; 복합 명령은 모든 조각이 목록 안일 때만; 남긴 요청은 Ask 에 이유 줄; 프로젝트 설정 → LADO 카드에서 끄기·명령 추가, 넓힘만 presence, 기록 30일; 공유 파일 `acp/{driver,client,conversation}.go`·`claudeacp/driver.go`·`codexappserver/{conversation,driver}.go`·`registry.go`·`daemon.go` 의 훅 줄) | #215 (#196) | `cd backend && go test ./internal/ladoroutine/ -count=1`<br>`cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoRoutineCategoriesValid\|TestLadoRoutineSettingsValidate\|TestLadoRoutineSettingsJSONAndSHA256\|TestLadoRoutineSettingsWidens\|TestClipLadoAutoApprovalCommand\|TestLadoPresenceRoutineSettings)$'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoRoutineSettingsDefaultsAndChange\|TestLadoAutoApprovalRecordListAndPrune)$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestLadoRoutine_\|TestLadoAutoApprovals_)'`<br>`cd backend && go test ./internal/adapters/chatdriver/acp/ -count=1 -run '^(TestSessionPermissionHook\|TestApprovalDetailWithoutNoteHasNoRoutineKeys$)'`<br>`cd backend && go test ./internal/adapters/chatdriver/claudeacp/ ./internal/adapters/chatdriver/codexappserver/ -count=1 -run '^(TestLadoRoutine\|TestWithLadoRoutineReason)'`<br>`cd backend && go test ./internal/adapters/chatdriver/registry/ -count=1 -run '^TestBuildWiresLadoRoutine$'`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestApplyLadoSetupHomeMarksExecutionWorkers\|TestApplyLadoSetupHomeSetsTheRoutineOnExecutionWorkersOnly\|TestApplyLadoSetupHomeLeavesTheRoutineOff\|TestApplyLadoSetupHomeRemovesTheRoutineBeforeEveryReturn\|TestLadoRoutineReachesEveryChatStartOfAnExecutionWorker)$'`<br>`cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestPromptAOCommandsAreRoutine\|TestPromptAOHeredocPipe)$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^(TestWireLadoRoutine\|TestLadoRoutine)'`<br>`npm --prefix frontend test -- src/main/lado-presence.test.ts src/main/lado-presence-wiring.test.ts src/renderer/lib/lado-routine.test.ts src/renderer/components/lado/LadoRoutineSection.test.tsx src/renderer/components/lado/LadoProjectSection.test.tsx src/renderer/components/lado/LadoAskPanel.test.tsx` | 통과 | 통과 | 통합 |
| 96 | 실행 | 워커 브라우저의 프로젝트·역할별 설정(프로젝트마다 single·파트·통합 워커의 격리 브라우저를 켜고 끔, 기본 셋 다 켬, LADO 마이그레이션 0042 의 `browser_single`·`browser_part`·`browser_integration`; 켜든 끄든 사람 확인 `project.browser_roles` 와 감사 `project.browser_roles_changed`; 꺼진 역할에는 `AO_LADO_BROWSER`·지시문 browser 절·verify 브라우저 문장이 들어가지 않고 설정을 읽지 못하면 꺼짐으로 봄; 공유 파일 `session_manager/manager.go` 의 `ladoBrowserSettings` 필드, `preload.ts`·`bridge.ts`·`src/renderer/test/setup.ts`·`e2e/support/fake-bridge.ts` 의 `changeBrowserRoles`, `sync-tray-catalog.mjs` 의 `lado.presence.browserRoles.*` 7개, `useLado.ts` 의 `useUpdateLadoBrowserRoles`, i18n 10개 로케일의 `lado.presence.browserRoles.*` 7개·`lado.project.browser.*` 6개 키) | #217 (#193) | `cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoBrowserEnabledFor\|TestLadoBrowserEnabledWith)$'`<br>`cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^TestLadoMigrateOrchestratorAutoClear$'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoMigrateBrowserRoles\|TestSetLadoProjectBrowserRoles\|TestLadoOverlapWaitDefaultsOffForNewProjects)$'`<br>`cd backend && go test ./internal/service/ladoproject/ -count=1 -run '^TestBrowserRolesChangeNeedsPresence$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestLadoAPI_GetProjectSettings\|TestLadoAPI_ProjectBrowserRolesNeedPresence)$'`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestApplyLadoSetupHomeMarksLadoBrowserRoles\|TestLadoBrowserMarkFollowsTheProjectSettings)$'`<br>`cd backend && go test ./internal/service/ladotask/ -count=1 -run '^TestBrowserSectionFollowsTheProjectSettings$'`<br>`cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestDispatchLeavesTheBrowserOutWhereItIsOff\|TestTheIntegrationPromptFollowsTheBrowserSetting\|TestVerifyBrowserOffFailsClosed)$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^TestWireLadoInstallsTheBrowserRoleSettings$'`<br>`cd backend && go test ./internal/cli/ -count=1 -run '^TestLadoBrowser'`<br>`npm --prefix frontend test -- src/main/lado-presence.test.ts src/renderer/components/lado/LadoProjectBrowserCard.test.tsx` | 통과 | 통과 | 통합 |
| 97 | 실행 | 완료를 보고한 워커 세션 다시 닫기(완료를 보고한 파트·병합·충돌 해결 워커를 닫지 못하면 매 점검의 끝에서 닫힐 때까지 다시 닫음, 후보는 DB 에서 골라 재시작 뒤에도 이어짐; 사람·오케스트레이터가 새 지시를 보냈거나 되살린 세션은 두고, 로그에는 고정된 단계·이유만 남기며, 10번 실패하면 `close_failed` 알림 한 번; 공유 파일 `session_manager/manager.go` 의 `KillResult.FailedStage` 필드와 `kill` 의 `killFailed` 반환 18줄) | #221 (#216) | `cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestRequestKillNamesTheFailedStage\|TestRequestKillNamesNoStageWhenTheSessionEnds\|TestKillNamesAStageInEveryFailedReturn\|TestKill_RecordsPreservedWorkspaceForTheApp)$'`<br>`cd backend && go test ./internal/service/session/ -count=1 -run '^TestRequestKillKeepsTheFailedStageThroughTheAPIError$'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^TestLadoFinishedWorker'`<br>`cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestAWorkerThatReportedDoneIsClosedUntilItEnds\|TestAWorkerInUseIsNotClosed\|TestAWorkerLadoStillNeedsIsNotClosed\|TestAWorkerOfAFailedAttemptGivesItsSlotToTheNext\|TestAPassClosesTheWorkersLeftLast\|TestARepeatedCloseFailureIsLoggedOnce\|TestAFailedCloseLogsNoSecret\|TestAPersonHearsOnceOfAWorkerThatDoesNotStop)$'`<br>`cd backend && go test ./internal/domain/ -count=1 -run '^TestLadoAlert'` | 통과 | 통과 | 통합 |
| 98 | CI | PR 의 Windows CI 와 보호의 Git Bash 경로(이 저장소에서는 `go`·`cli-e2e` 레인이 도는 PR 마다 `go / windows-workspace`·`cli-e2e / native (windows-latest)` 가 돎; Windows 에서 `cd /c/repo` 는 `C:/repo` 로 읽고, 드라이브를 모르는 `cd /other` 는 git 을 부르지 않고 이슈 번호만으로 판정; 공유 파일 `ci.yml` 의 `windows`·`native` 입력 조건과 `scripts/ci-lanes.test.mjs` 끝의 테스트) | #223 (#222) | `cd backend && go test ./internal/adapters/workspace/... -count=1 -run 'Destroy\|Discard\|Sweep\|Kill\|RunPostCreate\|TaskNaming\|RenameTaskBranch'`<br>`cd backend && go test ./internal/cli/ -count=1 -run 'Lado\|Hooks\|Bot\|Telemetry'`<br>`cd backend && go test -tags e2e ./internal/cli/ -count=1 -run '^TestE2E_SpawnAndProjectAddDTORoundTrip$'`<br>`cd backend && GOOS=windows go vet -tags e2e ./internal/cli/ ./internal/adapters/workspace/...`<br>`node --test scripts/ci-lanes.test.mjs scripts/ci-sharding.test.mjs scripts/create-migration.test.mjs scripts/ci-test-delta.test.mjs`<br>Windows 전용 테스트 `TestLadoGuardsFollowCdIntoAGitBashDrivePath`·`TestLadoIssueGuardDoesNotGuessTheDriveOfAGitBashPath` 는 PR 의 `cli-e2e / native (windows-latest)` 로그에서 본다 | 통과 | 대체(이전: 워크스페이스 어댑터 `botrepos` 패키지의 시험·windows vet → 새: upstream 이 봇과 함께 그 패키지를 지워(#10732) 같은 `go / windows-workspace` 작업이 시험하는 `internal/adapters/workspace/...` 의 정리 시험과 windows vet. 이 행의 명령 통과) | 통합 |
| 99 | 기반 | 새 시작 경로의 LADO 게이트(LADO 프로젝트의 subagent 는 부모 세션의 프로젝트로 판정해 거절, 예약 워커 거절, 다른 컴퓨터로 세션 이동 409, PR 자동 claim 은 읽기 전용·이미 보고된 PR 을 건너뜀, 루트를 옮기는 저장소 추가 409, 이미 옮긴 프로젝트의 LADO 켜기 거절) | #226 (#214) | `cd backend && go test ./internal/service/ladogate/ -count=1 -run '^(TestAuthorizeSpawnRefusesSubagentsByTheirParentsProject\|TestAuthorizeSpawnOfASubagentFailsClosed\|TestAuthorizeSpawnRefusesRoutineWorkersInALadoProject\|TestAuthorizeTransferKeepsLadoSessionsOnThisComputer\|TestAuthorizeTransferFailsClosed)$'`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestSubagentOfALadoSessionIsRefusedBeforeARowExists\|TestSubagentOutsideLadoStartsAsUpstream\|TestPrepareTransferAsksTheLadoGateFirst\|TestTrackedDaemonSendAsksTheWorkGate)$'`<br>`cd backend && go test ./internal/service/session/ -count=1 -run '^(TestClaimCreatedPRsFollowsLadoSessions\|TestTransferErrorKeepsTheLadoRefusal)$'`<br>`cd backend && go test ./internal/service/project/ ./internal/service/ladoproject/ -count=1 -run '^(TestAddRepoIsRefusedInLadoMode\|TestLadoModeIsRefusedOnceTheRootMoved)$'`<br>`npm --prefix frontend test -- src/renderer/lib/lado-errors.test.ts` | 통과 | 통과 | 통합 |
| 100 | 기반 | upstream 과 맞춘 여섯 결정(오케스트레이터 V1 고정과 전환 화면 없음, LADO 세션 자동 보관 제외, Claude in Chrome 은 포크 설정만, 줄인 상시 지침 위의 LADO 절) | #226 (#214) | `cd backend && go test ./internal/daemon/ -count=1 -run '^(TestOrchestratorModeIsV1WhateverIsSaved\|TestDaemonKeepsLadoSyncWiring)$'`<br>`cd backend && go test ./internal/lifecycle/ ./internal/observe/scm/ -count=1 -run '^(TestLadoSessionsAreNeverArchivedOnMerge\|TestLadoSessionsPollOnlyOpenPRsWhateverTheirMergePolicy)$'`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestLadoWorkerGetsNoClaudeInChromeUnderAnyUpstreamChoice\|TestSubagentStartsOnTheLadoHome\|TestLadoPromptReplacementsMatchAOsText\|TestWorkerPromptTeachesThreadResolutionThroughTheDaemon)$'`<br>`npm --prefix frontend test -- src/renderer/components/settings/GeneralSettingsSection.test.tsx src/renderer/components/settings/HarnessSettingsSection.test.tsx` | 통과 | 통과 | 통합 |
| 101 | 리뷰 | upstream 피드백 묶음 위의 LADO 규칙(답글 거르기·코멘트 상한·빠진 코멘트 안내·해결 안내, 4000자를 넘어 파일로 빠진 글이 worktree_dirty 를 만들지 않음), 리뷰어 checkout 의 읽기 전용 훅과 SSH 포트 원격, 세션별 홈마다 갈리는 채팅 호스트 | #226 (#214) | `cd backend && go test ./internal/lifecycle/ -count=1 -run '^(TestLadoRulesHoldInOnePaste\|TestLadoRulesHoldInTheOverflowFile\|TestLadoRulesHoldInChatRelays)$'`<br>`cd backend && go test ./internal/attachmentstore/ ./internal/service/ladoverify/ -count=1 -run '^(TestFitAgentTextIgnoresItsDirectory\|TestOverflowedFeedbackKeepsTheWorktreeClean)$'`<br>`cd backend && go test ./internal/review/ ./internal/domain/ -count=1 -run '^(TestWorkspaceCheckoutKeepsLadosReviewerHooks\|TestWorkspaceCheckoutAcceptsAnSSHPort\|TestLadoSameRemoteHost)$'`<br>`cd backend && go test ./internal/adapters/chatdriver/persistenthost/ -count=1 -run '^(TestLadoSessionsDoNotShareAClaudeHost\|TestLadoSessionsDoNotShareACodexHost)$'`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^TestLadoLaunchEnvStaysInTheSharedHostKey$'` | 통과 | 통과 | 통합 |
| 102 | 기반 | upstream 규칙에 맞춘 LADO 코드(원본 새 마이그레이션 25개와 LADO 0001~0042 의 새 DB·포크 main DB 적용, 모든 `ao lado` 명령의 `--json` 출력 또는 거절, LADO 화면의 글자·아이콘·모서리 크기 규칙) | #226 (#214) | `cd backend && go test ./internal/storage/sqlite/ -count=1 -timeout 45m -run '^(TestSyncedBuildCreatesANewDatabase\|TestSyncedBuildOpensForkMainDatabase)$'`<br>`cd backend && go test ./internal/cli/ -count=1 -run '^TestEveryCommandPrintsJSONOrRefusesIt$'`<br>`npm --prefix frontend test -- src/renderer/design-system-guard.test.ts` | 통과 | 통과 | 통합 |
| 103 | 기반 | Connectors 탭의 LADO 채택 서버 묶음·도구별 안내·로컬 설정 버튼(로컬 호스트의 Claude Code·Codex 만 inventory 를 읽음, 그 도구의 `mcp_server` 만 읽기 전용, 조회 실패 때 기존 목록·서버 추가 유지; 공유 파일 `HarnessConnectorsPanel.tsx` 끝의 `LadoAdoptedServers`) | #229 (#162) | `npm --prefix frontend test -- src/renderer/components/settings/harness/HarnessConnectorsPanel.test.tsx` | 통과 | 통과 | 통합 |
| 104 | 운영 | 한도 때 새 워커의 시작 계정(이동 설정 accountHandoff 가 켜져 있고 기본 계정이 LADO 한도이면 `ladowatch.LaunchAccount` 가 `agentaccounts.LaunchTarget` 으로 고른 다른 등록 계정으로 새 워커·계획 워커를 시작, 꺼져 있거나 여유 계정이 없으면 대기, `daemon/daemon.go` 의 `wireLadoWork` deps `handoff: settingsSvc` 한 항목) | #228 (#161) | `cd backend && go test ./internal/service/agentaccounts/ -count=1 -run '^TestLaunchTargetPicksMostRoomBesideTheDefault$'`<br>`cd backend && go test ./internal/service/ladowatch/ ./internal/service/ladoqueue/ ./internal/service/ladotask/ -count=1`<br>`cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoNoticeAccountLimitedHandoffIn\|TestLadoLaunchAccountMoved)$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^(TestWireLadoWorkGivesTheWatchTheAccountMove\|TestLadoWatchLaunchTargetsComeFromTheAccounts\|TestDaemonGivesLadoTheAccountMoveSetting)$'`<br>`grep -c 's.handoffRoom(ctx' backend/internal/service/agentaccounts/service.go` 가 2(`HandoffTarget`·`LaunchTarget`) | 통과 | 통과 | 통합 |
| 105 | 리뷰 | 권한 요청에 저장된 `tool_call` 병합(새 Claude 어댑터의 축약 요청에도 읽기 전용 리뷰어의 GitHub·GitLab 제출 허용과 다른 워커 거부, 워커 자동 허용(#196)의 도구 판정, accept-edits 의 저장된 kind, Qwen 질문 판정; 알림이 없던 id 는 전처럼 거부·사람 승인; 공유 파일 `acp/client.go` 의 `mergePermissionToolCall`) | #233 (#232) | `cd backend && go test ./internal/adapters/chatdriver/acp/ ./internal/adapters/chatdriver/claudeacp/ -count=1 -run '^(TestRequestPermissionMergesStoredToolCallForPolicy\|TestRequestPermissionMergesStoredToolCallForInteractiveApproval\|TestLadoPermissionMergeFillsTheHookRequest\|TestLadoPermissionMergeStandardPolicyAcceptEdits\|TestLadoPermissionMergeQwenQuestionFromStoredCall\|TestReviewerPermissionPolicyAllowsOnlyTheSubmitCommands\|TestLadoPermissionWireReviewerSubmits\|TestLadoPermissionWireWorkerRoutine)$'` | 통과 | 통과 | 통합 |
| 106 | 실행 | 스킬 읽기 확인과 스킬 갱신 모으기(계획 단계의 `(스킬: …)` 를 세션별로 대화 기록의 도구 호출로 판정해 read·not_read·unconfirmed 로 저장, 검증 기록·해시 밖, 통합 승인 확인 창에 실행마다 한 줄; 증거 파일 `skills:` 절 → 병합 뒤 열리는 항목 → 개발자가 누를 때만 만드는 정리 작업 하나; 목록에 없는 스킬 이름 경고; `daemon/daemon.go` 의 APIDeps `LadoSkills` 한 항목, `httpd/api.go` 의 필드·등록 줄) | #238 (#236) | `cd backend && go test ./internal/service/ladoskill/ ./internal/service/ladoskillscan/ -count=1`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run 'LadoSkill\|^TestLadoMigrateSkillUse'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoSkill'`<br>`cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestEvidenceParsesTheSkillsSection\|TestRecordHandsTheSkillsSectionOn)$'`<br>`cd backend && go test ./internal/service/ladotask/ -count=1 -run 'SkillUpkeep\|UnknownSkills\|^TestSkippedMessageText$\|^TestPlanViewWithoutASkillCheck$\|^TestReferencesSectionSplitsSkillsAndNotes$\|SkillCandidate\|^TestGardenerNamesFeatureNotesAsCandidates$'`<br>`cd backend && go test ./internal/service/ladosetup/ -count=1 -run '^TestReferenceListSingleRepository$'`<br>`cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestEvidenceFormStaysWithinItsSize\|TestPromptsAskForTheSkillsSection)$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^TestLadoSkillWiring$'`<br>`npm --prefix frontend test -- src/main/lado-presence.test.ts src/renderer/components/lado/LadoSkillUse.test.tsx src/renderer/components/lado/LadoSkillUpkeepCard.test.tsx` | 통과 | 통과 | 통합 |
| 107 | 실행 | 스킬 생성·수정 제안(프로젝트마다 병합된 작업이 바꾼 폴더·열린 스킬 갱신·후보 항목·지식 노트 출처를 폴더·이름·갱신으로 묶어 모델 없이 문턱을 보고, 넘은 묶음만 모델로 제안을 만든다; 기본 꺼짐, 실행당 호출 2회·하루 실행 상한; 승인하면 이슈 작업 하나와 계획 요청, 끊긴 승인은 다시 시도; `daemon/daemon.go` 의 배선·Start·Wait·APIDeps `LadoSkillProposals`, `httpd/api.go` 의 필드·등록 줄) | #240 (#237) | `cd backend && go test ./internal/service/ladoskillproposal/ -count=1`<br>`cd backend && go test ./internal/domain/ -count=1 -run 'LadoSkillProposal\|^TestLadoNoticeSkillProposedIn$'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run 'LadoSkillProposal\|^TestLadoMigrateSkillProposal'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoSkillProposal'`<br>`cd backend && go test ./internal/service/ladotask/ -count=1 -run 'SkillProposal'`<br>`cd backend && go test ./internal/service/ladoskill/ -count=1 -run '^TestCreateFromNotes'`<br>`cd backend && go test ./internal/service/ladoknowledge/ -count=1 -run '^TestSourceNotes'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^TestLadoSkillProposal'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoSkillProposalCard.test.tsx src/renderer/components/lado/LadoProjectSection.test.tsx src/renderer/lib/lado-errors.test.ts` | 통과 | 통과 | 통합 |
| 108 | 실행 | 저장소가 여럿인 프로젝트의 스킬(루트 폴더·자식 저장소마다 스킬 목록과 지시문 절, 세션의 저장소만; 둘 이상 저장소에 있는 이름은 `<저장소>/<스킬>` 로 쓰고 아니면 모호 경고; 읽기 확인·보고·노트에 저장소, 노트는 그 저장소 PR 로 정산; 정리 작업은 저장소마다 하나, 이슈는 그 자식의 origin; 제안은 자식마다 묶고 두 저장소 기능은 기준 저장소 하나; LADO 마이그레이션 0045; 공유 파일은 i18n JSON 10개와 훅 `useLadoSkillNotes.ts`) | #241 (#239) | `cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoResolveSkill\|TestLadoResolveSkillUnsure\|TestLadoResolveSkillSingleRepository\|TestLadoCheckSkillNames\|TestLadoSkillDisplayName\|TestLadoPathRepo\|TestLadoPartRepos\|TestLadoSkillProposalRepoTarget\|TestCleanLadoSkillReportRepos)$'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoMigrateSkillRepos\|TestReplaceLadoSkillNotesKeepsRepos\|TestLadoSkillProposalRepos)$'`<br>`cd backend && go test ./internal/service/ladosetup/ -count=1 -run '^(TestReferenceList\|TestSkillList)'`<br>`cd backend && go test ./internal/service/ladoskillscan/ -count=1`<br>`cd backend && go test ./internal/service/ladoskill/ -count=1 -run 'Workspace\|^TestSingleRepoUpkeepRefusesARepository$'`<br>`cd backend && go test ./internal/service/ladoskillproposal/ -count=1 -run 'Workspace\|^TestJoinReposBase$'`<br>`cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestWorkspaceReferences\|TestPlanViewWorkspaceSkillNames$\|TestCriticMessageNamesAmbiguousSkills$\|TestSkippedMessageNamesAmbiguousSkills$\|TestCreateFromSkillUpkeepInAWorkspaceChild$\|TestCreateFromSkillProposalInAGitLabChild$\|TestSkillIssuesRefuseAFolderWithoutARepository$)'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestLadoSkillProposalsViewRouteRepos\|TestLadoSkillUpkeepRepoErrors)$'`<br>`cd backend && go test ./internal/service/ladoqueue/ ./internal/service/ladoverify/ -count=1 -run '^(TestSingleRepoEvidenceFormIsAsBefore\|TestPromptsAskForTheSkillsSection\|TestEvidenceParsesTheSkillsSection)$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^TestLadoSkillWorkspaceWiring$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoSkillUpkeepCard.test.tsx src/renderer/components/lado/LadoSkillUse.test.tsx src/renderer/components/lado/LadoSkillProposalCard.test.tsx src/renderer/components/lado/LadoTaskDialog.test.tsx src/renderer/lib/lado-errors.test.ts` | 통과 | 통과 | 통합 |
| 109 | 운영 | 끝난 세션의 프롬프트 본문을 읽지 않는 세션 목록과 쉬는 데몬의 부하·로그 상한(`ListAllSessions`·`ListSessionsByProject` 는 끝난 세션의 `prompt`·`latest_user_prompt` 를 비우고 `PromptsOmitted` 로 표시, 되쓰기는 저장된 본문 유지, `RestoreAll` 은 다시 읽음, 목록 latestMessage 는 묶음 조회; 주기 루프 여섯 곳은 `ladoLiveSessions` 로 살아 있는 세션만; 계속 없는 사용량 원본은 5번째 실패에서 재시도·재탐색·경고를 멈추고 파일이 돌아오면 다시 읽음; 앱이 띄운 유지 모드 데몬은 로그 파일을 연 뒤 slog 를 stderr 에 쓰지 않고 앱은 `~/.ao/daemon.log` 를 16MiB 로 자름; 공유 파일은 `queries/sessions.sql`·`usage.sql`·`session_store.go`·`usage_store.go`·`controllers/sessions.go`·`session_manager/manager.go`·`daemon.go`·`lifecycle_wiring.go`·observe/usage 세 파일·`collector.go`·`main.ts`) | #244 (#224) | `cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoSessionListsOmitTerminatedPrompts\|TestLadoUpdateSessionFromListKeepsStoredPrompts\|TestLadoUpdateSessionFromListWritesNewPrompt\|TestLadoUpdateSessionUnmarkedClearsPrompt\|TestLadoListLiveSessionsSkipsTerminated\|TestLadoSessionLatestUserPromptsReadsTerminated\|TestGivenUpMissingSourceStopsDiscoveryAndIsListedForRecheck\|TestSettledBindingWithMissingSourceStopsDiscovery)$'`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestLadoRestoreAllLaunchesWithStoredPrompt\|TestLadoRestoreAllSkipsSessionItCannotReread)$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestWithOmittedPromptsFillsOnlyEmptyOmittedRows\|TestListedTerminatedSessionLatestMessageMatchesSingleRead)$'`<br>`cd backend && go test ./internal/observe/usage/ -count=1 -run '^(TestLadoIngestorGivesUpMissingTranscriptOfLiveSession\|TestLadoIngestorGiveUpSettlesFinishedSessionBinding\|TestLadoMissingTranscriptIsReadWhenItReturns\|TestLadoCoordinatorStopsRetryingGivenUpSource\|TestCoordinatorReconcilesAfterMissingSource)$'`<br>`cd backend && go test ./internal/service/usage/ -count=1 -run '^TestLadoRecheckGivenUpSourcesReactivatesReturnedFiles$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^(TestLadoLiveSessionsListOnlyLiveSessions\|TestLadoLiveSessionsWiring\|TestLadoCrashModeKeepsSlogOffStderrOnceTheFileIsAttached\|TestLadoCrashModeWithoutFileLogsToStderr\|TestLadoDefaultModeTeesToStderrAndFile\|TestLadoDaemonLogWriterClearsTheModeVariable\|TestLadoTruncateLargeStderrClearsOnlyARegularFileOverTheCap)$'`<br>`cd backend && go test ./internal/skillassets/ -count=1`<br>`npm --prefix frontend test -- src/main/lado-daemon-log.test.ts` | 통과 | 통과 | 통합 |
| 110 | 운영 | 끝난 LADO 워커가 남긴 프로세스 정리(Linux; 실행 워커의 시작 env 에 `AO_LADO_OWNER=<설치 키>:<세션 id>`, 설치 키는 `<data>/lado/reap-install-id` 와 데이터 폴더 경로의 해시; 세션 행이 있고 종료됐고 LADO 실행 세션일 때만 세션 작업 가드 안에서 pidfd 로 시작 시각·표식을 다시 보고 SIGTERM → 10초 → SIGKILL; 제어 터미널이 있는 프로세스와 그 조상·데몬과 그 조상·끝나지 않은 세션의 조상은 기록만; 시작 때·종료 알림(가드가 풀릴 때까지 5초마다 확인)·10분마다 훑음; `AO_LADO_REAP=observe` 면 기록만; 공유 파일은 `daemon.go`·`lifecycle/manager.go`·`session_manager/manager.go`·`sessionenv.go`) | #254 (#249) | `cd backend && go test ./internal/service/ladoreap/ -count=1`<br>`cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoOwnerMarkRoundTrip\|TestLadoOwnerMarkEmptyParts\|TestParseLadoOwnerMarkRejectsOtherShapes)$'`<br>`cd backend && go test ./internal/sessionenv/ -count=1 -run '^TestScrubForDaemonDropsLadoOwnerMark$'`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestLadoOwnerMarkOnlyOnExecutionWorkers\|TestLadoOwnerMarkNeedsAnInstallationKey\|TestLadoOwnerKeyAloneMarksWorkers\|TestLadoOwnerMarkStaysInTheSharedHostKey\|TestLadoReapGuardWaitsForKillToFinishItsCleanup\|TestLadoReapGuardTargets\|TestLadoReapGuardRefusesARestoreMeanwhile)$'`<br>`cd backend && go test ./internal/lifecycle/ -count=1 -run '^(TestMarkTerminatedNotifiesLadoSessionEnded\|TestMarkTerminatedDoesNotWaitForLadoSessionEnded)$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^TestLadoReap'` | 통과 | 통과(격리 데몬 `c84a6b5fff`: 새 terminal host 로 띄운 LADO 실행 워커가 표식 `AO_LADO_WORKER`·`AO_LADO_OWNER` 를 받고, kill 5초 뒤 reap 이 setsid 로 떨어진 자손 하나에만 SIGTERM, 표식 없는 일반 세션의 자손은 남음. "격리 기록 › LADO 워커 프로세스") | 통합 |
| 111 | 운영 | 세션 목록의 마지막 메시지 한 줄을 정할 만큼만 본문을 처리(`latestMessageLine` 은 `ladoLatestMessageLine` 을 부르는 한 줄, 줄 단위와 1KiB 부터 두 배로 늘리는 창, 162자가 모이면 결정, 값은 옛 규칙과 같음; 공유 파일은 `controllers/sessions.go`) | #252 (#246) | `cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestLadoLatestMessageLineMatchesOldRule\|FuzzLadoLatestMessageLine\|TestLadoMessageLineAllocationBound\|TestLatestMessageLineReadsFirstPlainLine)$'` | 통과 | 통과 | 통합 |
| 112 | 워크스페이스 | 작업 상세의 예상 저장소(작업 읽기 응답의 `guessedPrRepo` 는 `prRepos` 와 따로, 표시 전용; `ladoRunRepository` 가 짐작이 있고 `prRepos` 가 없을 때만 PR 이 없으면 `예상 저장소 <폴더>`(흐린 색), 추적 PR 하나가 붙으면 그 PR 의 저장소를 보이고 둘은 함께 나오지 않음; 통합 승인·작업 상태·정산·완료 확인·병합 순서·`ladoMissingPRRepos` 는 짐작을 읽지 않음; 공유 파일은 i18n JSON 10개와 `.gitignore` 의 스킬 허용 두 줄) | #256 (#255) | `cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoAPI_TaskShowsTheGuessedRepositoryApart$'`<br>`cd backend && go test ./internal/domain/ -count=1 -run '^TestLadoGuessedPRRepoDecidesNothing$'`<br>`cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^TestApproveTaskIgnoresTheGuessedRepository$'`<br>`cd backend && go test ./internal/service/ladotask/ -count=1 -run '^TestCompletionReadsEveryRepositoryWithAGuess$'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^TestLadoGuessedPRRepoSettlesWithAPRInAnotherRepository$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/lado-task-status.test.ts src/renderer/components/lado/LadoTaskDialog.test.tsx src/renderer/i18n/instance.test.ts src/renderer/i18n/renderer-coverage.test.ts` | 통과 | 통과 | 통합 |
| 113 | 운영 | LADO 워커의 CPU 우선순위 낮추기(LADO 가 띄운 세션과 그 리뷰어에만 `AO_LADO_LOW_PRIORITY` 표시, 채팅 호스트·`ao agent-process supervise` 가 표시를 지우고 스스로 nice 10, Linux 는 최상위 `ao_lado_workers.slice`(CPUWeight=1)의 scope 로 옮기고 Windows 는 BELOW_NORMAL, 실패해도 시작은 성공; 실행 설정 `lowerWorkerPriority` 기본 켬, PUT 에서 빠지면 저장값 유지, 설정 → 실행의 스위치) | #259 (#248) | `cd backend && go test ./internal/ladopriority/ -count=1`<br>`cd backend && go test ./internal/adapters/chatdriver/persistenthost/ -count=1 -run '^(TestMarkedHostLowersTheProviderAndLogsIt\|TestLadoSessionsDoNotShareAClaudeHost)$'`<br>`cd backend && go test ./internal/cli/ -count=1 -run '^TestAgentProcessSuperviseLowersALadoWorker$'`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestApplyLadoSetupHomeMarksEveryLadoSessionForLowPriority\|TestApplyLadoSetupHomeLeavesTheWorkerAtNormalPriority\|TestLadoLowPriorityReachesChatAndTerminalSpawns)$'`<br>`cd backend && go test ./internal/review/ -count=1 -run '^TestOnlyAReviewerOfALadoWorkerIsMarkedForLowPriority$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^(TestWireLadoLowPriorityGivesBothSidesTheSetting\|TestDaemonWiresTheLadoWorkerPriority)$'`<br>`cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^TestLadoMigrateLowerWorkerPriority$'`<br>`cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^TestSetSettingsRecordsTheWorkerPriority$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoAPI_DispatchSettingsLowerWorkerPriority$'`<br>`npm --prefix frontend test -- src/renderer/components/settings/RunsSection.test.tsx src/renderer/lib/lado.test.ts` | 통과 | 통과(격리 데몬 `c84a6b5fff`: `serve → pty-host → agent-process supervise` 아래 워커와 자식·setsid 자손이 새 `ao_lado_workers.slice/ao-lado-worker-<supervise pid>-…scope` 에 nice 10 으로 돌고, 일반 세션은 옮겨지지 않음. "격리 기록 › LADO 워커 프로세스") | 통합 |
| 114 | 채팅·실행 | 슬랙 커넥터와 받는 세션(새 커넥터는 오케스트레이터만, 옛 커넥터·하네스 분리는 모든 세션; 슬랙 앱 client id 로 로그인·정한 scope 만; 슬랙 중계는 허용 채널·표의 도구만 다시 만든 본문으로 통과, 전송은 초안이 되어 데스크톱 확인 창 서명 뒤 한 번만; upstream 공유: `service/connectors` 의 `proxy.go`·`oauth.go`·`probe.go`·`service.go`·`store.go`·`types.go`·`proposals.go`·`sources.go`, `connectors_wiring.go`·`daemon.go`·`api.go`·`controllers/connectors.go`·`dto.go`·`mcpserver/connectors.go`, 화면의 커넥터 설정·제안 dock·`SessionChatSurface.tsx`) | #260 (#253) | `cd backend && go test ./internal/service/connectors/ -count=1 -run '^(TestAnOldFileWithoutLadoGivesTheConnectorToEverySession\|TestAnOrchestratorConnectorReachesOnlyOrchestrators\|TestNewConnectorPathsSaveTheirReceivers\|TestAnUpdateKeepsTheLadoSettings\|TestTheRedirectAddressFollowsTheDaemonPort\|TestASlackAppSignsInWithoutRegistrationAndOnlyItsScopes\|TestAConnectorWithoutAnAppStillRegistersItself\|TestSlackRefusesWhatThePolicyDoesNotPassWithoutReachingSlack\|TestSlackBodiesAreRebuiltAndKeepTheNegotiatedFields\|TestTheToolTableIsTheOnlyPlaceForToolNames\|TestASendBecomesADraftAndGoesOutOnceWithItsArgumentsAfterApproval\|TestTwoApprovalsAtOnceSendOnce\|TestASendWithNoAnswerIsUnknownAndNotSentAgain)$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^TestWireConnectorsGivesOrchestratorConnectorsOnlyToOrchestrators$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestHTTPCreateSavesAConnectorForTheOrchestratorOnly\|TestLadoConnectorAccess\|TestLadoSlack\|TestLadoConnectorAppIsSavedWithoutShowingTheSecret)'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^TestRecordLadoConnectorChangeStoresProofAndAuditTogether$'`<br>`cd backend && go test ./internal/service/ladosetup/ ./internal/mcpserver/ -count=1 -run 'Connector\|RepoSplit\|Split'`<br>`npm --prefix frontend test -- src/main/lado-presence.test.ts src/preload.test.ts src/renderer/components/settings/ConnectorsSection.test.tsx src/renderer/components/lado/LadoConnectorAccessDialog.test.tsx src/renderer/components/chat/LadoSlackDraftCard.test.tsx src/renderer/components/chat/ConnectorProposalDock.test.tsx src/renderer/components/chat/SessionChatSurface.test.tsx` | 통과 | 통과 | 통합 |
| 115 | 운영 | LADO 실행 워커의 CPU 상한과 무거운 빌드·테스트의 PC 전체 차례(실행 워커에만 `AO_LADO_CPU_LIMIT`·`AO_LADO_HEAVY` 표시, 채팅 호스트·`ao agent-process supervise` 가 표시를 지우고 Linux 는 scope 의 `CPUQuota`, Windows 는 잡 객체 CPU 비율, `GRADLE_OPTS` 의 workers.max 와 `GOMAXPROCS`; `ao lado heavy --` 가 `<data>/lado/heavy/` 의 파일 잠금으로 차례를 잡고, 훅은 감싸지 않은 무거운 명령을 거절, 지시문·감시·마감이 차례를 안다; 실행 설정 `workerCpuLimit`·`maxHeavyRuns` 기본 자동, PUT 에서 빠지면 저장값 유지, 설정 → 실행의 두 메뉴; #264: `--tests` 로 좁힌 컨테이너·통합 테스트는 가볍고, 훅이 `cwd`·`cd` 를 따라 `package.json` 스크립트를 내용으로 판정, 실행 워커의 `GRADLE_OPTS` 에 워커 전용 등록부 `<data>/lado/gradle/<세션>` 과 쉬는 시간 15분, 감시가 끝난 워커의 등록부를 지움) | #266 (#257), #273 (#264) | `cd backend && go test ./internal/ladoheavy/ ./internal/ladopriority/ -count=1`<br>`cd backend && go test ./internal/cli/ -count=1 -run '^TestLadoHeavy'`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestLadoCPULimit\|TestLadoHeavy\|TestLadoGradleDaemon)'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^(TestLadoDaemonWiresTheHeavyRuns\|TestLadoHeavyPolicyFollowsTheSetting\|TestLadoHeavyWatchKeepsThePolicyAndReadsTheBoard\|TestLadoHeavyWiringGivesTheSessionManagerBothSources\|TestLadoGradleSweepDeletesEndedWorkersOnly\|TestLadoGradleSweepNeedsTheGuard\|TestLadoGradleSweepRunsWithTheWatch)$'`<br>`cd backend && go test ./internal/ladoroutine/ -count=1 -run '^TestLadoHeavyWrapperSameDecision$'`<br>`cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestLadoDeadlineMovesByTheHeavyWait\|TestLadoHeavyParagraphInEveryWorkerPrompt\|TestLadoHeavyParagraphOff\|TestLadoSetSettingsRecordsTheCPULimitAndHeavyRuns)$'`<br>`cd backend && go test ./internal/service/ladotask/ -count=1 -run '^TestLadoRunInputCarriesTheHeavyLimits$'`<br>`cd backend && go test ./internal/service/ladowatch/ -count=1 -run '^(TestLadoHeavyRunIsNotAStall\|TestLadoHeavyRunsAskedOnlyForRestingWorkers)$'`<br>`cd backend && go test ./internal/domain/ -count=1 -run '^TestLadoDispatchSettingsCPULimitAndHeavyRuns$'`<br>`cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^TestLadoMigrateHeavyRuns$'`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^TestLadoDispatchSettingsHeavyRunsRoundTrip$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoAPI_DispatchSettingsCPULimitAndHeavyRuns$'`<br>`npm --prefix frontend test -- src/renderer/components/settings/RunsSection.test.tsx src/renderer/lib/lado.test.ts` | 통과 | 통과 | 통합 |
| 116 | 채팅·실행 | 채팅 세션의 LADO 가드 훅(upstream #12045 가 채팅 세션에서 뺀 `PreToolUse`(매처 없음)·`PermissionRequest` 를 LADO 표식 다섯 중 하나가 `1` 인 세션에, `SessionStart` 를 재확인 파일이 있는 세션에 다시 단다; 첫 시작·재개·폴더를 빌린 subagent 모두 설치된 설정 파일로 확인; 공유 파일은 `claudecode/hooks.go` `GetAgentHooks` 의 한 줄) | #269 (#251) | `cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestChatLaunchInstallsLadoGuardHooksForEveryLadoSession\|TestLadoGuardHooksSurviveChatStartsAndBorrowingSubagents)$'` | 해당 없음(#251 에서 더함) | 통과 | 통합 |
| 117 | 기반 | upstream 새 입력·시작·병합 경로의 LADO 게이트(턴 중 모델 바꾸고 이어 가기 #11994, Codex 목표 #11232, 미리 띄운 에이전트 #11816, 데스크톱 종료 뒤 재개 #10008 은 거절; MCP over HTTP #12048 은 stdio 와 같은 거절 코드; 관리자 병합 #11950·#12441 도 통합 승인을 거침; 두 대화 라우트는 `DirectSession` 목록) | #269 (#251) | `cd backend && go test ./internal/mcpserver/ -count=1 -run '^TestLadoRefusalsMatchOverHTTPAndStdio$'`<br>`cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestLadoGateRefusesSwitchAndContinueBeforeTheTurnStops\|TestLadoGateRefusesAGoalBeforeTheAgentWorksOnIt)$'`<br>`cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestLadoGateKeepsAPreparedTaskFromStartingItsAgentEarly\|TestLadoGateKeepsTheResumeAfterQuitSweepFromRestartingAStoppedSession)$'`<br>`cd backend && go test ./internal/service/pr/ -count=1 -run '^TestMergeAsksTheGate$'`<br>`cd backend && go test ./internal/service/ladopresence/ -count=1 -run '^TestDirectSession$'` | 해당 없음(#251 에서 더함) | 통과 | 통합 |
| 118 | 운영 | LADO 세션의 기본값과 자동 시작(앱 전체 기본 권한 #11698·저장된 모델 #11664 은 `lado:` 세션에 넣지 않음; `OrchestratorMode`·`LoadOrchestratorMode` 둘 다 v1; 디스패처 시작은 자동 시작 차단기에 세지 않음; 보관된 LADO 세션의 열린 PR 도 SCM 관찰자가 계속 봄) | #269 (#251) | `cd backend && go test ./internal/session_manager/ -count=1 -run '^TestLadoSpawnKeepsItsModeAndModelOverSettingsDefaults$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^TestOrchestratorModeIsV1WhateverIsSaved$'`<br>`cd backend && go test ./internal/service/session/ -count=1 -run '^TestLadoDispatcherStartsNeverPause$'`<br>`cd backend && go test ./internal/observe/scm/ -count=1 -run '^TestPoll_RetainedTerminatedSessionKeepsOpenPRObserved$'` | 해당 없음(#251 에서 더함) | 통과 | 통합 |
| 119 | 실행 | LADO 실행이 지금 병합할 수 있을 때만 병합 가능(`domain.LadoMergeVerdictOf`: `integration_pending`, 또는 이유 없는 `integrating` 이고 승인된 head 에 미적용 병합 전 SQL 이 없을 때만 준비됨, 미적용 SQL 은 `ladodbchange` `PendingPreMerge` 로 보고 실패면 준비되지 않음; 세션 목록·단건은 고정 왕복으로 한 번에 읽고 준비되지 않은 세션의 열 `ready`→`validating`, 상태 `mergeable`·`approved`→`pr_open`, 문구 `Mergeable`·`Approved`→`Merge on hold`, `ladoMerge` 를 싣는다(낮추기만, `backend/pkg/contract`·`prCanMerge`·모바일 `prMerge.ts` 는 그대로); 읽기 실패면 `lado:` 세션만 `merge_state_unreadable`; `ready_to_merge` 알림은 같은 판정과 AND, `lado_execution`·`lado_db_change` 이벤트와 시작 패스로 다시 판정; 데스크톱 보드·사이드바·PR 카드·알약·빠른 상태는 상태와 이유, 모바일은 병합 가능이라고 말하지 않음) | #274 (#267) | `cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoMergeVerdictOfStates\|TestLadoMergeVerdictNeedsEveryOpenPR\|TestLadoMergeApprovedHeads)$'`<br>`cd backend && go test ./internal/service/ladomergeverdict/ -count=1`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^TestLadoMergeVerdictReadsAreBatched$'`<br>`cd backend && go test ./internal/service/session/ -count=1 -run '^(TestListLowersMergeableLadoSessionsThatAreNotReady\|TestListFailsClosedOnlyForLadoWorkersWhenVerdictsCannotBeRead)$'`<br>`cd backend && go test -race ./internal/lifecycle/ -count=1 -run '^(TestReadyToMergeFollowsLadoVerdict\|TestLadoEventNoticeMatchesSCMNotice\|TestReadyToMergeOnLadoVerdictReadError\|TestResolveHeldLadoMerges)$'`<br>`cd backend && go test ./internal/daemon/ -count=1 -run '^(TestLadoMergeNoticesStartupPassRetriesUntilItResolves\|TestLadoMergeNoticesRejudgeSessionsOfLadoChanges\|TestDaemonKeepsLadoSyncWiring)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/lado-merge-hold.test.ts src/renderer/lib/pr-display.test.ts src/renderer/lib/session-pr-line.test.ts src/renderer/lib/event-transport.test.ts src/renderer/hooks/useWorkspaceQuery.test.tsx src/renderer/components/PRPills.test.tsx src/renderer/components/SessionsBoard.test.tsx src/renderer/components/SidebarV2.test.tsx`<br>`npm --prefix packages/mobile test -- lib/sessionStatus.test.ts lib/orchestratorView.test.ts lib/prView.test.ts lib/prMerge.test.ts` | 통과 | 통과 | 통합 |
| 120 | 채팅·실행 | 메일·메시지 전송과 환불은 개발자가 허락한 것만(LADO 표시 다섯 가지의 Claude Code 세션 pre-tool-use 에서 `ladosend.Judge` 가 pass·reread·final 로 나누고 final 만 `POST /api/v1/lado/send-checks` 에 묻는다; 허락은 데몬 메모리, 지문 kind·via·place·to·toKnown·content, 한 번만, 미리 묶어 받는 `ao lado permit request`; 승인은 `X-LADO-Presence` `send.permit` 과 다시 읽은 sha256; 기한 5초 안에서 기록 1.5초·데몬 3초·deny 0.3초, 데몬 실패·기한 부족이면 final 을 막음; 앞 LADO 블록이 막으면 게이트를 부르지 않음; 카드는 채팅 입력칸 위와 Ask 탭) | #284 (#282) | `cd backend && go test ./internal/ladosend/ -count=1`<br>`cd backend && go test -race ./internal/service/ladosendpermit/ -count=1`<br>`cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoSendGateReplay\|TestLadoSendGateDeniesAFinalCallItCannotCheck\|TestLadoSendGateLeavesAnEarlierRefusal\|TestLadoSendGateReplacesAnAutomationAllow\|TestLadoSendGateIgnoresOtherHooks\|TestLadoPermitRequest)$'`<br>`cd backend && go test ./internal/adapters/agent/claudecode/ -count=1 -run '^TestLadoChatLaunchInstallsTheSendGate$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoSendPermitApprovalNeedsProofForTheSameSHA$'`<br>`npm --prefix frontend test -- src/main/lado-presence.test.ts src/main/lado-presence-wiring.test.ts src/preload.test.ts src/renderer/components/chat/LadoSendPermitCard.test.tsx src/renderer/components/chat/SessionChatSurface.test.tsx src/renderer/components/lado/LadoAskPanel.test.tsx` | 해당 없음(#284 에서 더함) | 통과 | 통합 |
| 121 | 실행 | 모든 LADO 프로젝트의 결정을 한 화면에서(`domain.LadoTaskTurnOf` 가 작업 상태·이유·파트 대기·병합 판정·열린 질문·DB 상태·`LadoWorkerGone` 으로 차례 일곱(developer·worker·ci·review·other_task·account_limit·lado)과 이유·풀리는 조건을 정하고 저장하지 않음; 작업 목록 응답의 `turn`, `GET /api/v1/lado/my-turn` 은 developer 차례만(계획·묶음·통합·병합·DB·확인 필요·질문), 읽지 못한 프로젝트는 `failedProjects`; `POST /lado/my-turn/handled` 는 결정 기록 id 로 감사 `my_turn.handled` 를 결정마다 한 번; `GET /lado/decision-metrics` 는 기존 기록으로 대기·전환·상황 질문을 계산; `needs_input` 보고에 `Recommendation:` 줄을 요구(`LADO_ASK_QUESTION_FORMAT`), Ask 응답의 `recommendation` 과 권장안 버튼; 사이드바 둘·접힌 레일·명령 팔레트의 내 차례 항목과 건수) | #287 (#280) | `cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoTaskTurnCoversEveryCode\|TestLadoTaskTurnOf\|TestLadoTaskTurnDBChange\|TestLadoTaskTurnConfirmOnlyRecord\|TestLadoTaskTurnWorkerGone\|TestLadoAskRecommendation\|TestLadoAskNoteExamplePassesTheChecks)$'`<br>`cd backend && go test ./internal/service/ladoturn/ ./internal/service/ladodecision/ ./internal/service/ladoask/ ./internal/service/ladorelay/ -count=1`<br>`cd backend && go test ./internal/service/ladoqueue/ -count=1`<br>`cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^TestLadoDecisionMetricsReads$'`<br>`cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestLadoMyTurnHandledValidatesAndRecordsOnce\|TestLadoMyTurnListsAndTaskListAgreeOnTurn\|TestLadoDecisionMetricsRoute)$'`<br>`npm --prefix frontend test -- src/renderer/components/lado/LadoMyTurn.test.tsx src/renderer/components/lado/LadoLanes.test.tsx src/renderer/components/lado/LadoSessionLine.test.tsx src/renderer/components/lado/LadoAskPanel.test.tsx src/renderer/components/Sidebar.test.tsx src/renderer/components/SidebarV2.test.tsx` | 해당 없음(#287 에서 더함) | 통과 | 통합 |

### 첫 부모 커밋과 행의 대조

**#214 뒤(`c517a60b4a..83a3dfe598`, 작업 중 병합한 `25105b1cc8` 포함)**: 커밋 16개다. 행이 `—` 인 커밋은 전용 행이 없고, 괄호의 테스트가 지킨다.

| 커밋 | 제목 | 행 |
|---|---|---|
| `25105b1cc8` | feat(lado): 워커가 돌리는 빌드·테스트의 병렬 수를 묶고 무거운 실행은 PC 전체에서 차례로 돌린다 (#257) (#266) | 115 |
| `83a3dfe598` | feat(lado): 슬랙을 프로젝트별로 연결해 허용 채널만 읽고 승인한 답장만 보낸다 (#253) (#260) | 114 |
| `23e4765d2f` | feat(lado): LADO 워커와 워커가 띄운 빌드·테스트의 CPU 우선순위를 낮춰 화면이 먼저 반응하게 한다 (#248) (#259) | 113 |
| `e917fa84cb` | feat(lado): 작업 상세에 계획 경로로 짐작한 저장소를 보이고 PR 이 붙으면 PR 의 저장소로 바꾼다 (#255) (#256) | 112 |
| `c2a096f4ee` | perf(httpd): 세션 목록의 마지막 메시지 한 줄을 정할 만큼만 본문을 처리한다 (#246) (#252) | 111 |
| `31242ac89f` | feat(lado): 끝난 LADO 워커가 남긴 프로세스(개발 서버 등)를 정리한다 (#249) (#254) | 110 |
| `554b645339` | feat(lado): 단일 워커의 경로로 짐작한 저장소를 GuessedPRRepo 로 따로 기록한다 (#245) (#250) | — (112행의 `TestLadoGuessedPRRepo*` 가 지킨다) |
| `e1c4aaf0e1` | fix(daemon): 끝난 세션 프롬프트 재읽기를 멈추고 daemon.log 에 상한을 둔다 (#224) (#244) | 109 |
| `35c6a4c442` | feat(lado): 여러 저장소 프로젝트의 스킬 안내를 고칠 저장소로 좁히고 모르는 저장소의 정리 요청을 바로 알린다 (#242) (#243) | — (108행의 `ladoskill`·`ladoskillproposal` 패키지 테스트가 지킨다) |
| `9bd22c8ed7` | feat(lado): 여러 저장소 프로젝트의 스킬 안내·이름 확인·사용 기록·제안을 저장소별로 (#239) (#241) | 108 |
| `f9033aa34d` | feat(lado): 쌓인 신호로 스킬 생성·수정을 제안하고 승인하면 이슈·계획 요청으로 잇는다 (#237) (#240) | 107 |
| `e1a6e1abae` | feat(lado): 워커의 스킬 읽기를 확인하고 스킬 갱신 필요를 모아 한 작업으로 고친다 (#236) (#238) | 106 |
| `7861d76fe0` | fix(chat): 권한 요청에 저장된 tool_call 을 합쳐 리뷰 제출·자동 허용을 되살린다 (#232) (#233) | 105 |
| `cfbb3f9c0f` | feat(lado): 한도 때 새 워커·계획 워커를 여유 있는 다른 계정으로 시작한다 (#161) (#228) | 104 |
| `1e0f4e7c25` | feat(settings): Connectors 탭에 LADO 채택 서버를 보이고 원격 MCP 로그인 공유를 확인한다 (#162) (#229) | 103 |
| `8166abd28c` | Merge pull request #226 from LJY981008/orchestrator/upstream-sync-3/root | — (#214 동기화 자체. 99~102행) |

**첫 동기화 뒤(`0d79ac5360..c517a60b4a`)**: 커밋 50개다. 행이 `—` 인 커밋은 전용 행이 없고, 괄호의 테스트나 검사가 지킨다. 그 테스트는 #214 의 전체 테스트(8단계)에서 모두 통과했다.

| 커밋 | 제목 | 행 |
|---|---|---|
| `c517a60b4a` | fix(lado): main 의 Windows CI 를 고치고 PR 에서도 Windows 작업을 돌린다 (#222) (#223) | 98 |
| `1225cf7b21` | fix(lado): 완료를 보고한 워커 세션을 닫힐 때까지 다시 닫는다 (#216) (#221) | 97 |
| `3e19802eeb` | LADO: 워커 격리 브라우저를 프로젝트·역할별로 설정 화면에서 켜고 끌 수 있게 한다 (#193) (#217) | 96 |
| `c4f6fca095` | feat(lado): 워커가 늘 하는 명령은 승인을 묻지 않고 기록만 남긴다 (#196) (#215) | 95 |
| `921fdc54ac` | docs(skill): 저장소 verify 스킬로 워커가 dev-web·격리 데몬을 띄워 확인하는 법을 바로 찾게 한다 (#194) (#213) | — (문서·스킬만. verify 스킬 설명은 #214 10단계에서 다시 봤다) |
| `c53a300bc0` | LADO: 실행·통합 워커가 세션 전용 Playwright CLI(ao lado browser)로 화면을 열고 확인한다 (#189) (#210) | 94 |
| `36aaa2b428` | LADO: 지식 정원사가 풀지 못한 조건을 보류해 매일 헛돌지 않게 하고, 정원사 단계 모델을 따로 고른다 (#188) (#208) | 93 |
| `f63dd248ad` | feat(lado): Ask 탭 승인은 워커가 적은 목적을 먼저 보이고, needs_input 질문은 한 문장 질문 모양으로 받는다 (#192) (#207) | 92 |
| `1894260d4a` | LADO 워커가 개인 ~/.claude 를 물려받지 않게 린 홈으로 띄우고 역할별 첫 컨텍스트를 줄인다 (#187) (#209) | 91 |
| `e23d73b18c` | feat(lado): 워커가 작업을 막지 않는 질문을 done 보고에 붙여 Ask 탭에 남기고, 답은 오케스트레이터가 받는다 (#191) (#205) | 90 |
| `152212a3a5` | feat(lado): 오래 쉰 큰 오케스트레이터 채팅을 메시지 전에 메모 남기고 자동으로 비우고, 미터 옆에 비우기 버튼을 둔다 (#186) (#206) | 89 |
| `227cbc82b5` | feat(lado): Claude in Chrome native host 매니페스트가 가리키는 세션 홈을 정리에서 지키고 진단을 보인다 (#185) (#204) | 88 |
| `2a85592294` | feat(lado): 사람의 통합 승인만 기다리는 실행은 동시 실행 칸을 놓고, 다시 일하면 다시 센다 (#190) (#202) | 87 |
| `83811d794d` | docs(lado): 검사 전 병합된 #195·#197 의 upstream-sync.md 공유 파일 PR 번호와 점검표 행을 채운다 (#201) (#203) | 85, 86 |
| `46a3d0ef98` | feat(lado): 규칙에 observe 운용 모드와 반복 차단 상한을 둔다 (#124) (#200) | 84 |
| `5b022773be` | feat(lado): LADO 자가 개선 — 자기 실패를 사건으로 모아 읽기 전용 분석 뒤 원인 후보가 담긴 이슈로 만든다 (#170) (#199) | 83 |
| `f508d74978` | ci(lado): 공유 파일 PR 의 upstream-sync.md 기록과 sentry 안전 코드 누락을 PR 마다 검사한다 (#184) (#198) | — (CI 검사. `lado-upstream-sync-check.test.mjs`, `observe/sentryobs/lado_errorcodes_test.go`) |
| `9965b3bf66` | feat(lado): 파트별 리뷰를 파트가 끝나는 즉시 돌리고 통합 단계는 경계 리뷰로 좁힌다 (#106) (#197) | 86 |
| `1186dc9e53` | fix(lado): 승인 묶음 확인 창 본문을 요약해 버튼이 화면 안에 보이게 한다 (#177) (#195) | 85 |
| `9833d8f6f9` | feat(lado): 워커가 done 을 보고하면 별도 모델이 계획의 완료 조건을 판정하고, enforce 에서는 빠진 조건을 되돌리고 병합·통합 승인을 보류한다 (#122) (#183) | 82 |
| `1fb93d2d97` | feat(lado): 리뷰·검증이 실제로 문제를 잡았는지 프로젝트 지표로 보고, 리뷰 수정 요청에서 요약의 선택 제안을 가른다 (#126) (#182) | 81 |
| `06cd2d38c3` | feat(lado): 프로젝트 등록 때 저장소 하네스를 나눠 작업 방식은 LADO 프로젝트 항목·지시·커넥터로 옮기고 저장소는 정리 PR 로 비운다 (#119) (#181) | 18 (저장소 하네스 분리는 `service/ladosetup/repo_split*_test.go`, `store/lado_setup_repo_split_store_test.go`) |
| `b38f9b4a90` | feat(lado): LADO 워커에 대한 사람 메시지·요청 응답은 데스크톱 앱이 서명한 요청만 받는다 (#143) (#180) | 80 |
| `52d9f70322` | fix(lado): 같은 번호 PR 이 여러 저장소에 열려 있어도 호출 세션·스레드 id 로 좁혀 리뷰 스레드를 닫는다 (#175) (#179) | 77 |
| `69fe38c46d` | fix(lado): 규칙 영향 계산이 끝난 작업을 읽지 않고 제안 목록 한 요청 안에서 기준 입력을 재사용한다 (#173) (#178) | 11 (영향 계산은 `service/ladopolicy/impact_test.go`) |
| `a1d573d9e1` | feat(lado): 워커를 규칙 상한 권한으로 띄우고 낮은 모드는 이유가 있을 때만 쓰게 한다 (#171) (#176) | 79 |
| `c7e4ab390f` | feat(lado): 오케스트레이터가 제안한 승인 묶음을 한 번에 승인하고 앞 작업 병합 뒤 시작하게 한다 (#141) (#174) | 76 |
| `90e7b269df` | feat(lado): 반복된 리뷰 지적·검증 실패에서 규칙 초안을 만들고 개발자 승인으로 넣는다 (#125) (#172) | 78 |
| `7ccd2cedba` | feat(lado): AO 리뷰를 CI 통과를 기다리지 않고 함께 시작하는 프로젝트 설정을 더한다 (#107) (#169) | 15 (리뷰 시작 시점은 `service/ladoverify/review_start_test.go`, `LadoProjectReviewStartCard.test.tsx`) |
| `e809e7a814` | fix(chat): 같은 턴에서 끝난 승인·질문의 재생을 되살리지 않고 blocked 도 보고하지 않는다 (#105) (#168) | 75 |
| `ce45174c85` | feat(lado): 워커 질문을 inspector 의 프로젝트별 Ask 탭에 모으고 그 자리에서 답한다 (#129) (#167) | 90, 92 (Ask 목록은 `service/ladoask/service_test.go`, `LadoAskPanel.test.tsx`) |
| `8337eb51ef` | feat(lado): verify 스킬 실행 증거를 지시문·검증 기록·화면에 더한다 (#123) (#166) | 15 (실행 증거는 `service/ladoverify/verify_skill_test.go`, `LadoVerifySkillCard.test.tsx`) |
| `e8b29447ca` | feat(lado): LADO 자동화에 워커 권한 접근값을 더하고 보고하면 실행을 닫는다 (#164) (#165) | 74 |
| `b07d62b2b2` | Merge pull request #163 from LJY981008/lado/3e64a574/fd9ff4ad/integration | 60, 62 (겹침 정리는 `session_manager/lado_skill_bridge_test.go`, `store/lado_notice_store_test.go`, `webhook/lado_notice_test.go`) |
| `357d472ee1` | Merge pull request #160 from LJY981008/lado/e04cb6a8/e140b170/integration | 73 |
| `49413c626d` | Merge pull request #159 from LJY981008/orchestrator/fork-cleanup-backoff/root | 72 |
| `f9a38a0697` | Merge pull request #158 from LJY981008/orchestrator/model-refusal/root | — (모델 변경 거절 이유. `hooks/useConversationLadoRefusal.test.tsx`) |
| `381c5fb26f` | feat(lado): 파트 워커 지시문이 계획의 계약과 같은 phase 형제 파트를 직접 알려 준다 (#154) (#157) | 22 (계약 절은 `service/ladoqueue/parts_prompt_contract_test.go`) |
| `7f23ccc4c9` | feat(lado): 작은 계획은 나누지 않고 계약을 먼저 정해 phase 를 줄이도록 계획·검수 규칙을 바꾼다 (#127) (#153) | 29 |
| `bb647935e3` | feat(lado): 워크스페이스 자산을 upstream .worktreeinclude 규칙에 맞춰 새 워크스페이스에도 복사한다 (#137) (#150) | 55 (발견 규칙은 `service/ladoworkspaceassets/folders_test.go`, `session_manager/lado_workspace_assets_git_test.go`) |
| `6f7f3a182a` | feat(lado): compact 직후 언어·계획 범위·보호 경로·역할 금지 사항을 다시 넣는다 (#121) (#151) | — (compact 다시 확인. `session_manager/lado_recheck_test.go`, `cli/lado_compact_recheck_test.go`) |
| `a62a655204` | feat(lado): upstream 동기화 PR 을 다룬다 — upstream 커밋 판정 제외·병합 커밋 기본 병합·정기 동기화 확인 (#136) (#152) | 71 |
| `a8e5bb6856` | fix(lado): Claude Code 2.1.339 계정 전환 질문이 이어 붙인 터미널 세션을 멈추지 않게 모든 Claude 시작과 리뷰어에서 끈다 (#120) (#149) | — (계정 전환 질문 끄기. `domain/lado_account_dialog_test.go`, `session_manager/lado_setup_home_account_dialog_test.go`) |
| `94b3da7902` | feat(lado): 계획이 있는 이슈에 오케스트레이터가 쓰지 못하게 하고, 영향 없는 이슈 변경은 무시하고 승인한다 (#134) (#147) | 69, 70 |
| `8facf007ea` | feat(lado): 생성 파일은 통합 때 다시 만들고 마이그레이션 번호를 LADO 가 예약해 병렬 작업의 겹침 반려를 줄인다 (#128) (#148) | 25 (생성 파일·번호 예약은 `service/ladoqueue/dispatch_overlap_generated_test.go`, `store/lado_migration_reservation_store_test.go`) |
| `b5d6faddd0` | feat(lado): upstream 병합 뒤 LADO 게이트 밖 경로를 막는다 — 턴 설정 모델 변경·세션 포크·지시문 MCP (#138) (#146) | 7 (모델 변경·포크 게이트는 `service/ladogate/lado_fork_gate_test.go`, `session_manager/lado_fork_test.go`) |
| `8cb7d700f0` | refactor(lado): LADO 코드 오류를 internal/errors 로 옮기고 린트 예외를 지운다 (#139) (#145) | — (동작을 바꾸지 않은 정리. 패키지마다의 `error_stack_test.go` 와 `npm run lint`) |
| `9476a07c8c` | fix(lado): GitLab MR AO 리뷰의 --reviews - 묶음 제출을 읽기 전용 리뷰어 정책이 받게 한다 (#142) (#144) | 68 |
| `d7c39fe228` | Merge pull request #133 from LJY981008/orchestrator/upstream-merge-fix/root | — (첫 동기화의 이력 보정, 내용 변경 없음) |
| `8c0d4f932a` | feat(lado): upstream(원본 AO) 117d16aa17 을 병합 커밋으로 포크에 합친다 (#130) (#131) | — (첫 동기화 자체. 1~67행이 본다) |

**첫 동기화 앞(`55b02b848d..0d79ac5360`)**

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
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestLadoSendOriginReadsTheDeliveryFacts|TestSpawnRefusedByTheWorkGateCreatesNothing|TestSpawnAllowedByTheWorkGateProceeds|TestSendRefusedByTheWorkGateDeliversNothing|TestSendRefusedByTheWorkGateStagesNoAttachment|TestSendTellsTheWorkGateWhoSent|TestLadoRelayLabelPassesTheGateOnlyWithoutASenderSession|TestLadoRelayLabelReachesAChatWorker|TestLadoPromptSectionComesFromTheSource|TestWorkerSystemPromptAsksForTheLadoSection|TestOrchestratorSystemPromptKeepsTheLadoRole|TestTUIProviderSwitchOfALadoExecutionIsRefused|TestColdChatSwitchOfALadoExecutionIsRefused|TestPrepareTransferAsksTheLadoGateFirst|TestStartInterfaceTransitionAsksTheLadoGate|TestResolveDefaultBranchAsksTheWorkspace|TestRestoreAsksTheLadoGate)$'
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
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestPrepareWorkspaceBuildsTheLadoHomeFirst|TestChatResumeBuildsTheLadoHome|TestApplyLadoSetupHomeMarksPlanWorkers|TestLadoReadOnlySessionsAreMarked|TestChatMCPListsCarryAdoptedCodexServers|TestLadoPromptSectionKnowsTheHarness)$'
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
cd backend && go test ./internal/service/ladogate/ -count=1 -run '^(TestAuthorizeSpawnGrantsPlanWorkersOnlyToLADO|TestPlanWorkersStayAtTheRulesCeilingAndReadOnly)$'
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
cd backend && go test ./internal/service/ladosetup/ -count=1 -run '^(TestSingleRepoReferencesListsSkillsAgentsAndInstructions|TestSingleRepoReferencesNamesOnOneLine|TestSingleRepoReferencesLeavesOutTheAgentRulesFile|TestSingleRepoReferencesDoesNotFollowLinks|TestSingleRepoReferencesSkipsLargeFiles|TestSingleRepoReferencesProjectsWithoutAList|TestSingleRepoReferencesSkipsControlCharacterPaths)$'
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
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestStartupChatCheckDoesNotRetryPermanentFailure|TestStartupChatCheckRetriesTransientFailure|TestStartupChatCheckRetryGivesUpAfterSchedule|TestStartupChatCheckRetryStopsOnceReattached|TestStartupChatCheckStaysCheckingWhileRetryPending|TestStartupChatRetryPublishesItsReasonAndTime|TestStartupChatRetryThatGivesUpKeepsItsReasonWithoutATime)$'
cd backend && go test ./internal/service/session/ -count=1 -run '^(TestStatusReadinessDetailIsPublishedOnlyWithItsSnapshot)$'
npm --prefix frontend test -- src/renderer/hooks/useConversationConnecting.test.tsx
# 43. 답글 재주입 거르기 (#67 (#48))
cd backend && go test ./internal/lifecycle/ -count=1 -run '^(TestReviewReplyFilter_WorkerReplyNotInjected|TestReviewReplyFilter_NewRunCommentInSameThreadInjected|TestReviewReplyFilter_OtherAccountsAndBotsInjected|TestReviewReplyFilter_NoRunsInjectsEverything|TestReviewReplyFilter_EmptyReviewIDInjected|TestReviewReplyFilter_AuthorNormalized|TestReviewReplyFilter_ClaimedPROriginalAuthorInjected|TestReviewReplyFilter_RunListErrorSkipsReviewCommentsOnly|TestReviewReplyFilter_StoreWithoutListerInjectsEverything|TestReviewReplyFilter_FinishedRunWithoutIDOnThisPRDisablesFilter|TestReviewReplyFilter_RunningRunCommentInjectedOnceIDRecorded|TestReviewReplyFilter_RunsReadOnlyWhenCommentsWouldBeInjected)$'
# 44. 리뷰 코멘트 묶음 (#90 (#89))
cd backend && go test ./internal/lifecycle/ -count=1 -run '^(TestReviewCommentBatch_OneMessageThenOnlyNewComments|TestReviewCommentBatch_SpentBudgetCommentLeftOut|TestReviewCommentBatch_PayloadFromBeforeBatchingStillDedups|TestReviewCommentBatch_CountLimitNamesTheRestAndSendsThemLater|TestReviewCommentBatch_ByteLimit|TestReviewCommentBatch_OmittedListCapped|TestReviewCommentBatch_AutoInjectOffSettlesAll|TestReviewCommentBatch_ChatRelaysOnlyWhatFits|TestReviewCommentBatch_DropsThreadsResolvedSinceThePoll|TestReviewCommentBatch_SuppressedRecordsNothing|TestReviewCommentBatch_AlongsideCIAndChangesRequested|TestLadoRulesHoldInOnePaste|TestLadoRulesHoldInTheOverflowFile|TestLadoRulesHoldInChatRelays)$'
# 45. 스레드 닫기 안내 (#86 (#85))
cd backend && go test ./internal/lifecycle/ -count=1 -run '^(TestReviewCommentsMessage_NamesResolveCommandWithPRNumber|TestReviewThreadResolveInstructions|TestReviewCommentsSignature_IgnoresMessageWording)$'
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
cd backend && go test ./internal/service/ladoknowledge/ -count=1 -run '^(TestGardenSettings|TestGardenDueStaleCount|TestGardenDueNoteCount|TestGardenNothingToDoHolds|TestGardenIndexOverflowHold|TestGardenRunLifecycle|TestGardenerWriteIsFresh|TestGardenChangeLimit|TestGardenFailedRunKeepsChanges|TestGardenAttemptSessions|TestGardenWorklistGroups|TestGardenWorkspaceProject|TestCutWorklist|TestGardenLargestReports|TestGardenDamagedState|TestGardenRunNeedsLadoMode|TestArchiveAndRestore|TestArchivedRevisionsDoNotCollide|TestWriteSessionsOnlyRefusals|TestNoteCapAfterArchive|TestOwnerRestore|TestArchiveRetention|TestLargestArchiveLog|TestUnreadableArchiveLog|TestArchivePermissions|TestMerge|TestMergeUndoesOnFailure|TestNotesCreatedByRun)$'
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
cd backend && go test ./internal/service/ladowatch/ -count=1 -run '^(TestLimitRecordsTheLoginAndLiftsWhenItChanges|TestLaunchAccountLiftsWhenTheLoginChanged|TestLimitHoldsWhenTheLoginIsTheSameOrUnknown|TestLoginIsCheckedOnceAMinuteAKey|TestLaunchDoesNotWaitForARunningCheck|TestLiveLimitKeepsItsFirstLoginOverALaterRecord|TestEarlyReleaseResumesLimitedWorkersOfEveryProject|TestEarlyReleaseKeepsTheResumeCap|TestReleaseAtTheResetWaitsForTheResumeDelay|TestOlderSessionDoesNotHoldAnEarlyReleasedAccountAgain|TestLimitAndReleaseTellEveryLadoProject|TestReleaseAccountLimitByHand|TestReleaseRecordsNoEmail|TestParseLimitReadsTheRealMessages|TestParseLimitTakesAResetJustPassedAsThisMinute)$'
cd backend && go test ./internal/service/agentaccounts/ -count=1 -run '^(TestAccountFingerprint)$'
cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^(TestLadoMigrate0019AddsAccountLimitReleaseColumns|TestLadoMigrate0019ReleaseChecks|TestLadoMigrate0019ReleasePublishesNothing|TestLadoMigrate0019StepsKeep0018)$'
cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoLimitsTable|TestLadoLimitsEmptyAndNoHint|TestLadoLimitsJSON|TestLadoLimitsRelease|TestLadoLimitsUsageErrors|TestLadoLimitsReleaseSurfacesDaemonErrors)$'
npm --prefix frontend test -- src/renderer/components/lado/LadoAccountLimitRelease.test.tsx
# 63. 자기 squash 병합 겹침 (#79 (#75))
cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestTickKeepsTheApprovalOfAPRTheHostMerged|TestTickRevokesWhenTheHostCannotBeRead|TestTickKeepsTheApprovalOfASiblingTheHostMerged|TestMergeGateDoesNotAskTheHostWhetherThePRMerged)$'
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoApprovalRevokedAfterTheMergeCountsForTheMergedHead)$'
# 68. GitLab MR AO 리뷰 제출 (#142)
cd backend && go test ./internal/adapters/agent/claudecode/ -count=1 -run '^(TestLadoReviewerSubmitAcceptsGitLabBatch)$'
cd backend && go test ./internal/adapters/chatdriver/claudeacp/ -count=1 -run '^(TestLadoReviewerPermissionPolicyGitLabBatch)$'
cd backend && go test ./internal/cli/ -count=1 -run '^(TestHooks_ReviewerPermissionRequestAnswersInsteadOfBlocking|TestLadoReviewerHookGitLabBatch|TestReviewSubmitBatchForwardsGitLabComments)$'
cd backend && go test ./internal/review/ -count=1 -run '^(TestGitLabPromptSubmitCommandsPassTheReviewerPolicy|TestGitLabOnlyQueuePromptsUseSubmitComments|TestMixedQueuePromptMarksEachGitLabMergeRequest)$'
cd backend && go test ./internal/service/review/ -count=1 -run '^(TestSubmitPostsGitLabReviewWithCommentsAndReviewedSHA)$'
# 69. 오케스트레이터 이슈 쓰기 가드 (#134)
cd backend && go test ./internal/cli/ -count=1 -run '^TestLadoIssueGuard'
cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestOrchestratorSectionKeepsOffIssuesWithAPlan|TestCheckIssueWriteBlocksATaskWithAPlan|TestCheckIssueWriteBlocksAPendingPlanRequest|TestCheckIssueWriteAllows|TestCheckIssueWriteRefusesAnUnreadableCheck)$'
cd backend && go test ./internal/service/ladolaunch/ -count=1 -run '^(TestLaunchValuesMarkOnlyTheLadoClaudeOrchestrator)$'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoIssueWriteCheck'
# 70. 이슈 변경 무시하고 승인 (#134)
cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestApprovePlanAcceptingIssueStoresTheAcceptedSnapshot|TestApprovePlanAcceptingIssueRefusesAnIssueThatChangedAgain|TestApprovePlanAcceptingIssueWithoutAChangeIsAnOrdinaryApproval|TestApprovePlanAgainCarriesTheAcceptedSnapshot|TestDiffIssueSnapshotsListsEachChange|TestViewShowsWhatChangedSinceTheExpectedSnapshot)$'
cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestIssueChangeAcceptedAtApproval)$'
cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoTaskPlanExpectedIssueSHA256)$'
cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^(TestLadoMigrate0024AcceptedIssueSnapshot|TestLadoMigrate0024StepsKeepApprovals)$'
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestApproveLadoPlanKeepsTheAcceptedIssueSnapshot)$'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestLadoAPI_ApproveLadoPlanAcceptingIssueNeedsPresence|TestLadoAPI_ApproveLadoPlanPassesTheAcceptedIssue|TestLadoAPI_TaskViewShowsLadoIssueChanges)$'
npm --prefix frontend test -- src/main/lado-presence.test.ts src/renderer/components/lado/LadoIssueChanges.test.tsx src/renderer/components/lado/LadoTaskDialog.test.tsx
# 71. upstream 동기화 PR 다루기 (#136)
cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestUpstreamCommitsLeftOutOfCommitMessages|TestUpstreamForkAndMergeSubjectsAreStillJudged|TestUpstreamOffOrChangedJudgesEveryCommit|TestUpstreamDetailsUnchangedWithoutMergeCommits|TestUpstreamApprovalForceFetchesAndPinsTheRef|TestUpstreamWorkspaceChildAndFailedRead|TestUpstreamDefaultMergeMethod|TestGitCommitsExcludingAndRemoteURL)$'
cd backend && go test ./internal/service/pr/ -count=1 -run '^(TestLadoMergeMethodDefault)$'
cd backend && go test ./internal/service/ladoupstream/ -count=1
cd backend && go test ./internal/daemon/ -count=1 -run '^(TestWireLadoUpstreamSyncServesTheAPIAndStops)$'
cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^TestLadoMigrate0025'
npm --prefix frontend test -- src/renderer/components/lado/LadoUpstreamSyncCard.test.tsx src/renderer/components/lado/LadoVerificationSection.test.tsx src/renderer/components/lado/LadoTaskDialog.test.tsx src/renderer/lib/lado-upstream-sync.test.ts
# 72. 사이드 대화 정리 백오프·세션 없음 완료 (#156)
cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestReturnedForkSurvivesDaemonCrashForCleanup|TestSideCleanupRetiresUnsupportedDeletion|TestSideOpenFailureStopsHostBeforeDeletingFork|TestSideCleanupPreservesOpenForkUntilClosed|TestSideClosedCleanupSurvivesRecovery)$'
cd backend && go test ./internal/adapters/chatdriver/acp/ -count=1 -run '^(TestIsLadoForkSessionMissing|TestLadoACPDeleteForkTreatsMissingClaudeSessionAsDeleted|TestACPDeleteForkProtectsParentAndDecodesChild)$'
# 73. LADO 모드 읽기 전용 자동화 (#135)
cd backend && go test ./internal/service/automation/ -count=1 -run '^TestLado|^TestNoLadoGateKeepsUpstreamScheduling$'
cd backend && go test ./internal/service/session/ -count=1 -run '^(TestLadoAutomationRefusalDoesNotPauseAutomaticStarts|TestLadoTaskRequiredStillPausesTrackerIntake)$'
cd backend && go test ./internal/service/ladogate/ -count=1 -run 'Automation'
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestApplyLadoSetupHomeMarksReadOnlyAutomations|TestChatResumeOfAReadOnlyAutomationIsMarkedAndRecorded)$'
cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoReadOnlyAutomation|TestAnswerLadoPlanWorkerGivesAutomationsTheirDecision|TestLadoAutomationAllowance)'
cd backend && go test ./internal/adapters/chatdriver/claudeacp/ -count=1 -run '^TestClaudeSessionMetaGivesReadOnlyAutomationsTheirToolLists$'
cd backend && go test ./internal/service/ladotask/ -count=1 -run '^TestReadOnlyAutomation'
cd backend && go test ./internal/service/ladonotify/ -count=1 -run '^(TestTickTellsFailedAutomationRunsOnce|TestAutomationFailureNoticeNamesUnnamedAutomationByID)$'
cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^TestLadoMigrate0026'
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run 'LadoAutomation|TestAutomationClaimSupersedesStalePendingWithoutOverlap'
cd backend && go test ./internal/service/ladoautomation/ ./internal/domain/ -count=1 -run 'Automation|Allowance|Access'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoAPI_Automation'
cd backend && go test ./internal/daemon/ -count=1 -run 'ReadOnlyAutomation|AutomationGate'
npm --prefix frontend test -- src/main/lado-presence.test.ts src/renderer/components/AutomationsView.test.tsx src/renderer/components/lado/LadoAutomationAccessField.test.tsx src/renderer/components/lado/LadoAutomationAllowancesSection.test.tsx src/renderer/lib/lado-automations.test.ts
# 74. 자동화 워커 권한·보고 후 닫기 (#164)
cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoAutomationReportClosesRun|TestLadoAutomationReportedFailure|TestLadoWorkerAutomationLists)$'
cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^TestLadoMigrate002[67]'
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoAutomationAccessWorkerNeedsPresence|TestLadoAutomationRunReports)$'
cd backend && go test ./internal/service/ladogate/ -count=1 -run 'Automation|Worker'
cd backend && go test ./internal/session_manager/ -count=1 -run 'Automation'
cd backend && go test ./internal/cli/ -count=1 -run 'WorkerAutomation'
cd backend && go test ./internal/adapters/chatdriver/claudeacp/ -count=1 -run '^TestClaudeSessionMetaGivesWorkerAutomationsRefusedTools$'
cd backend && go test ./internal/service/ladotask/ -count=1 -run 'WorkerAutomation'
cd backend && go test ./internal/service/automation/ -count=1 -run '^TestLado|^TestNoLadoGateKeepsUpstreamScheduling$'
cd backend && go test ./internal/service/ladoautomation/ -count=1 -run '^(TestSetAccessWorkerNeedsPresence|TestRunReports)$'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoAPI_Automation'
cd backend && go test ./internal/daemon/ -count=1 -run 'WorkerAutomation|ReadOnlyAutomation|AutomationGate'
npm --prefix frontend test -- src/main/lado-presence.test.ts src/renderer/components/AutomationsView.test.tsx src/renderer/components/lado/LadoAutomationAccessField.test.tsx src/renderer/components/lado/LadoAutomationAllowancesSection.test.tsx src/renderer/components/lado/LadoAutomationRunReport.test.tsx src/renderer/lib/lado-automations.test.ts
# 75. 질문·승인 재생 멱등 (#105)
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^TestLadoInteractionReplay'
cd backend && go test ./internal/service/chat/ -count=1 -run '^TestLadoInteractionReplay'
cd backend && go test ./internal/adapters/chatdriver/codexappserver/ -count=1 -run '^TestLadoToolApprovalWithoutTurnNamesTheActiveTurn$'
# 76. 승인 묶음 (#141)
cd backend && go test ./internal/domain/ -count=1 -run '^(TestValidateLadoApprovalBundleItems|TestLadoApprovalBundleWaits|TestLadoBundleWaitReaches)$'
cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^TestLadoMigrateApprovalBundles$'
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestApproveLadoPlanBundle|TestInsertLadoApprovalBundle)'
cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestApprovePlans|TestOrchestratorSectionProposesApprovalBundles)'
cd backend && go test ./internal/service/ladobundle/ -count=1
cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestAnEntryWaitsUntilItsPredecessorsMerged|TestAFailedPredecessorSendsTheEntryToReview|TestAWaitCycleSendsTheEntryToReview|TestAnEntryWithoutWaitsDispatchesAsBefore|TestAnEarlierEntryWaitingForThisTaskHoldsNoPaths)$'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run 'Bundle'
cd backend && go test ./internal/cli/ -count=1 -run '^TestLadoBundlePropose'
cd backend && go test ./internal/daemon/ -count=1 -run '^TestLadoBundleProposalsGoThroughTheDaemonWiring$'
npm --prefix frontend test -- src/main/lado-presence.test.ts src/renderer/lib/lado-bundles.test.ts src/renderer/components/chat/LadoApprovalBundleDock.test.tsx src/renderer/components/lado/lado-task-status.test.ts src/renderer/components/chat/SessionChatSurface.test.tsx
# 77. 같은 번호 PR 스레드 닫기 (#175)
cd backend && go test ./internal/service/pr/ -count=1 -run '^TestLadoResolveComments'
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^TestLadoListActivePRsByNumber$'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoPRResolve'
cd backend && go test ./internal/cli/ -count=1 -run '^TestLadoPRResolveComments'
# 78. 규칙 초안 배경 호출의 사용량 건너뛰기 (#172 (#125))
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestRunLadoBackgroundTaskUsesHarnessModelAndSkipsUsage|TestRunLadoBackgroundTaskHookKeepsSessionUsage|TestIsLadoBackgroundTaskID)$'
cd backend && go test ./internal/service/ladoproposal/ -count=1
cd backend && go test ./internal/daemon/ -count=1 -run '^TestLadoRuleProposalWiredEndToEnd$'
# 79. 워커 규칙 상한·읽기 전용 닫힌 판정 (#176 (#171))
cd backend && go test ./internal/service/chat/ -count=1 -run '^TestLadoReadOnlyMarkStartsReadOnlyWithoutTheGate$'
cd backend && go test ./internal/cli/ -count=1 -run '^(TestHooksKeepAPlanWorkerReadOnlyInBypassMode|TestHooksGuardALadoWorkerInBypassMode)$'
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestCodexChatSpawnOfAReadOnlyLadoSessionCarriesTheMark|TestApplyLadoSetupHomeMarksCodexReadOnlySessions)$'
# 80. 루프백 사람 이름 입력 차단 (#180 (#143))
cd backend && go test ./internal/httpd/ -count=1 -run '^(TestLadoDesktopMiddleware.*|TestRouterCarriesTheDesktopOriginToHandlers)$'
cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestLadoGateRefusesAPersonsInputBeforeTheController|TestLadoGateLetsAnAllowedAnswerThrough)$'
cd backend && go test ./internal/service/ladogate/ -count=1 -run '^TestHumanInput'
cd backend && go test ./internal/service/ladopresence/ -count=1
cd backend && go test ./internal/session_manager/ -count=1 -run '^TestUserAuthoredSendToALadoWorkerNeedsTheDesktopApp$'
cd backend && go test ./internal/daemon/ -count=1 -run '^TestLadoHumanInput'
npm --prefix frontend test -- src/main/lado-desktop-origin.test.ts
# 81. 리뷰·검증 지표와 요약 선택 제안 가르기 (#182 (#126))
cd backend && go test ./internal/service/ladometrics/ -count=1
cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestRecordItemFails|TestRecordItemFailsWritesOnChange|TestVerifyRecordsItemFails|TestCommitsAfterMerge|TestCommitsAfterMergeNeedsDatedGit|TestParseDatedCommits)$'
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoMetrics.*|TestListLadoVerificationsForExecutionsFirstSeen|TestLadoVerifyItemFailsOpenClearAndList)$'
cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^TestLadoMigrateVerifyItemFails$'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoAPI_ReviewMetrics'
cd backend && go test ./internal/daemon/ -count=1 -run '^TestLadoReviewMetricsWiringWithoutVerify$'
cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoVerifyFailClears|TestLadoVerifyItemFailValidateOpen)$'
npm --prefix frontend test -- src/renderer/hooks/useLadoReviewMetrics.test.tsx src/renderer/components/lado/LadoReviewMetricsCard.test.tsx src/renderer/components/lado/LadoParallelEfficiencySection.test.tsx src/renderer/lib/lado-metrics.test.ts
# 82. 완료 판정(별도 모델·enforce 되돌리기·병합·통합 승인 보류) (#183 (#122))
cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoCompletion.*|TestNewLadoCompletionCheck|TestLadoJudgeClientRequestID)$'
cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^TestLadoMigrateCompletion$'
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoCompletionCheckLifecycle|TestLadoCompletionSettingsStore|TestUseLadoPresenceProofOnce)$'
cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestCompletion.*|TestJudgeSection|TestJudgeRecheck)$'
cd backend && go test ./internal/service/ladoqueue/ ./internal/service/ladousage/ ./internal/service/ladoverify/ ./internal/service/ladowatch/ -count=1 -run '^TestCompletion'
cd backend && go test ./internal/service/ladogate/ -count=1 -run '^(TestAuthorizeSpawnGrantsJudgesOnlyToLADO|TestJudgeAndOtherLadoIDsDoNotCross|TestJudgesStayAtTheRulesCeilingAndReadOnly)$'
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestLadoCompletionJudgeIsMarked|TestMarkLadoReadOnlyEnvDropsJudgeMarkOfOtherSessions)$'
cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoCompletion.*|TestLadoJudge.*|TestAnswerLadoPlanWorkerJudgeBranchOrder|TestHooksKeepAJudgeReadOnlyInBypassMode)$'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoAPI_Completion'
cd backend && go test ./internal/daemon/ -count=1 -run '^TestLadoCompletionE2E'
npm --prefix frontend test -- src/renderer/lib/lado-completion.test.ts src/renderer/components/lado/LadoCompletionChecks.test.tsx src/renderer/components/lado/LadoCompletionSettingsCard.test.tsx src/main/lado-presence.test.ts src/renderer/components/settings/RunsSection.test.tsx
# 83. LADO 자가 개선의 로그 탭·배선 (#199 (#170))
cd backend && go test ./internal/daemon/ -count=1 -run '^TestWireLadoSelfWatch'
cd backend && go test ./internal/service/ladoselfwatch/ -count=1
# 84. 규칙 운용 모드와 반복 차단 상한 (#200 (#124))
cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoRuleOperationKeepsOldHashes|TestLadoRuleOperationApplies|TestLadoCommitMessagesRuleOperationDetails)$'
cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^TestLadoMigrateRuleOperation$'
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoRuleVersionOperationRoundTrips|TestLadoRuleOutcomesRecordCountAndList)$'
cd backend && go test ./internal/service/ladopolicy/ -count=1 -run '^(TestOperationChange.*|TestViewsReadObservationsOnlyForRulesWithAnOperation|TestUnprotectedMechanicalBuiltinsStartObserving|TestSnapshotCarriesObserveOperation|TestSnapshotFormatIsLadoPolicy5)$'
cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestObserveRuleRecordsCommitMessagesWithoutBlocking|TestEnforceRule.*|TestBlockLimit.*|TestRuleOutcomeRemovedWhenTheHeadPasses)$'
cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^TestWorkerPromptAsksForEvidence$'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoAPI_(RulesCarryTheirOperation|UpdateRuleOperation|RuleObservations|OperationChangeEndToEnd|VerificationCarriesRuleOperation)$'
npm --prefix frontend test -- src/preload.test.ts src/main/lado-presence.test.ts src/renderer/components/settings/RulesSection.test.tsx src/renderer/components/lado/LadoVerificationSection.test.tsx src/renderer/lib/lado.test.ts
# 85. 승인 묶음 확인창 요약 (#195 (#177))
npm --prefix frontend test -- src/main/lado-presence.test.ts src/renderer/components/chat/LadoApprovalBundleDock.test.tsx
# 86. 파트별 리뷰·경계 리뷰 (#197 (#106))
cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoPartReviewer.*|TestParseLadoPartReviewerClientRequestIDRefusesOtherForms|TestParseLadoRunClientRequestIDSkipsPartReviewers|TestLadoPartReviewStateSettledAndApproved|TestLadoReviewDetailsWithoutPartsKeepsItsJSON|TestResolveLadoStageAgentsBoundaryReviewHarness|TestLadoBoundaryReviewHarness)$'
cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^TestLadoMigratePartReviews$'
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoPartReviewsInTheStore|TestLadoPartReviewReportsAndVerdictSeen)$'
cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestAPartMergesOnlyOnceItsReviewerApproves|TestAnApprovedHeadThatMovedOpensTheNextRound|TestFindingsGoToThePartWorkerAndTheNextRoundReadsTheFixes|TestTheThirdRoundOfChangesHandsTheFindingsOver|TestUnapprovedPartsReachTheIntegrationWorker|TestAQuietReviewerIsRemindedThenReplaced|TestCancellingATaskStopsItsPartReviewers|TestAReviewerStartedBeforeAStopIsLinked|TestASubmissionIsChecked|TestPartReviewPromptsNameTheRepositoryFolders|TestAPartIsReviewedOnlyAfterItsCompletionCheckPasses|TestCheckedRangesEndAtTheCheckedHeads)$'
cd backend && go test ./internal/service/ladogate/ -count=1 -run '^(TestAuthorizeSpawnGrantsPartReviewersOnlyToLADO|TestPartReviewGrantsAreNotDispatchGrants|TestPartReviewersStayReadOnlyAtTheRulesCeiling)$'
cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestPartReviewerSection|TestPartReviewerSectionText|TestRecheckPartReviewer)$'
cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestBoundaryReviewerSection|TestQuoteFindingsCuts|TestEvaluateReviewWithPartReviews|TestEvaluateReviewWithoutPartReviewsKeepsTheDetails|TestEvaluateReviewBoundaryModel|TestLastPartReviews|TestTickReviewsAPartsRunsIntegration)$'
cd backend && go test ./internal/service/ladopolicy/ -count=1 -run '^(TestAgentChangedAcrossLadoPolicy4|TestSnapshotFormatIsLadoPolicy5)$'
cd backend && go test ./internal/session_manager/ -count=1 -run '^TestLadoPartReviewersAreMarked$'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestLadoAPI_SubmitPartReview|TestLadoAPI_TaskPartsCarryTheirReviews|TestLadoVerifyDetailsCarryPartReviews)$'
cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoPartReviewer.*|TestOtherReadOnlySessionsRefuseThePartReviewSubmit|TestAnswerLadoPlanWorkerUsesThePartReviewersDecision|TestHooksAnswerAPartReviewersToolCalls|TestLadoPartReviewSubmit.*)$'
cd backend && go test ./internal/daemon/ -count=1 -run '^(TestLadoReviewerSectionAddsTheBoundary|TestLadoSetupWiringAddsTheBoundarySection|TestLadoBoundaryReviewerReadsTheApprovedValueAndTheProjectReviewer)$'
cd backend && go test ./internal/service/session/ -count=1 -run '^TestDeleteExpiredKeepsArtifactsOfTheSessionsItDeletes$'
npm --prefix frontend test -- src/renderer/components/lado/LadoParts.test.tsx src/renderer/components/lado/LadoVerificationSection.test.tsx src/renderer/components/lado/LadoStageAgentsCard.test.tsx src/main/lado-presence.test.ts
# 87. 사람 차례 실행의 작업 칸 놓기 (#202 (#190))
cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoExecutionReleasesSlot|TestLadoRunLoadCountsTasksOnly)$'
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^TestLadoRunLoadReleasesTasksThatWaitForAPerson$'
cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestAPersonsTurnLeavesItsTaskSlot|TestAPersonsTurnStillHoldsItsPaths|TestAPersonsTurnStillTakesAWorkerSlot)$'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoAPI_SlotReleasedWhileTheRunWaitsForAPerson$'
npm --prefix frontend test -- src/renderer/components/lado/lado-task-status.test.ts
# 88. Claude in Chrome native host 매니페스트가 가리키는 세션 홈 지키기와 진단 (#204 (#185))
cd backend && go test ./internal/service/ladochrome/ -count=1 -run '^(TestNativeHostsReportEachManifestsState|TestDefaultNativeHostLocationsReadsBothConfigRoots)$'
cd backend && go test ./internal/service/ladosetup/ -count=1 -run '^(TestCleanupHomesKeepsHomesTheNativeHostPointsInto|TestCleanupHomesKeepsTheNativeHostManifestsTarget)$'
cd backend && go test ./internal/daemon/ -count=1 -run '^(TestLadoNativeHostKeepPathsNamesTheManifestsTarget|TestWireLadoChromeInstallsTheLaunchSourceAndHomesRoot)$'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoAPI_ClaudeChromeNativeHosts$'
npm --prefix frontend test -- src/renderer/components/lado/LadoClaudeChromeSection.test.tsx src/renderer/lib/lado-chrome.test.ts
# 89. 오케스트레이터 자동 정리 (#206 (#186))
cd backend && go test ./internal/service/chat/ -count=1 -run '^TestAutoClear'
cd backend && go test ./internal/domain/ -count=1 -run '^TestLadoOrchestratorAutoClearValid$'
cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^(TestLadoMigrateOrchestratorAutoClear|TestReopenLeavesLadoTrackUnchanged)$'
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoProjectOrchestratorAutoClearDefaultsOn|TestSetLadoProjectOrchestratorAutoClear)$'
cd backend && go test ./internal/service/ladoproject/ -count=1 -run '^(TestUpdateSettingsChangesTheOrchestratorAutoClear|TestUpdateSettingsRejectsAnOutOfRangeOrchestratorAutoClear)$'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoAPI_PutProjectOrchestratorAutoClear$'
cd backend && go test ./internal/daemon/ -count=1 -run '^TestWireLadoInstallsTheOrchestratorAutoClearSettings$'
npm --prefix frontend test -- src/renderer/components/lado/LadoProjectOrchestratorAutoClearCard.test.tsx src/renderer/components/chat/useContextClearAction.test.tsx src/renderer/components/chat/ContextClearButton.test.tsx src/renderer/components/chat/ChatWorkspace.test.tsx src/renderer/types/conversation.test.ts

# 90. 막지 않는 질문 (#205 (#191))
cd backend && go test ./internal/domain/ -count=1 -run '^(TestValidateLadoReportQuestionsRefuses|TestValidateLadoReportQuestionsKeepsText|TestLadoReportQuestionAskKey|TestIsLadoReportQuestionClientRequestID|TestLadoNoticeReportQuestionAnswerIn)$'
cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^TestLadoMigrateReportQuestions$'
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestCreateReportWithLadoQuestions|TestAddLadoAskAnswerWithNotice)$'
cd backend && go test ./internal/service/report/ -count=1 -run '^(TestCreateWithoutQuestionsKeepsTheStorePath|TestCreateRefusesQuestionsOutsideADoneReport|TestCreateDoneWithQuestionsSettlesLikeDone)$'
cd backend && go test ./internal/service/ladoask/ -count=1 -run '^(TestReportQuestionsAreNonBlockingAsks|TestReportQuestionsOnlyFromLadoWorkers|TestAnswerReportQuestionQueuesOneOrchestratorNotice|TestAnswerReportQuestionRefusesABlankAnswer|TestResolveReportQuestionOfALiveWorker|TestRealStoreReportQuestions)$'
cd backend && go test ./internal/cli/ -count=1 -run '^(TestReportQuestionsAreSentInOrder|TestReportQuestionsRefusedBeforeRequest)$'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestReportsAPI_LadoQuestions|TestLadoAPI_ListProjectAsks)$'
cd backend && go test ./internal/daemon/ -count=1 -run '^TestLadoAskReportQuestionWiring$'
cd backend && go test ./internal/webhook/ -count=1 -run '^TestLadoNoticeTitleIsTheFirstLine$'
cd backend && go test ./internal/service/ladoqueue/ ./internal/service/ladotask/ -count=1 -run '^(TestEveryDoneWorkerPromptNamesTheQuestionFlag|TestOrchestratorSectionHandlesReportQuestionAnswers)$'
npm --prefix frontend test -- src/renderer/components/lado/LadoAskNonBlocking.test.tsx src/renderer/components/lado/LadoAskPanel.test.tsx src/renderer/components/lado/LadoAskCountBadge.test.tsx src/renderer/lib/lado-asks.test.ts

# 91. LADO 워커 첫 컨텍스트 (#209 (#187))
cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoWorkerContextRoleOf|TestLadoWorkerContextLaunchEnv|TestLadoWorkerTrimmedTools|TestLadoWorkerHomeDroppedSettingKeys)$'
cd backend && go test ./internal/service/ladocontext/ -count=1
cd backend && go test ./internal/service/ladosetup/ -count=1 -run '^(TestLeanHome.*|TestInventoryMarksAutoMemoryNever|TestClaudeHomeDeliversProjectItems)$'
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestLadoWorkersGetTheContextEnv|TestLadoTrimHeadingsAppearInAssembledPrompts|TestLadoWorkerPromptKeepsWhatEachRoleUses|TestLadoWorkerPromptLeavesOtherSessionsAlone|TestLadoTrimWorkerPromptCutsWholeSections)$'
cd backend && go test ./internal/adapters/chatdriver/claudeacp/ -count=1 -run '^TestClaudeSessionMetaTrimsLadoWorkerTools$'
cd backend && go test ./internal/cli/ -count=1 -run '^TestLadoContext'
npm --prefix frontend test -- src/renderer/components/lado/setup/lado-setup-view.test.ts src/renderer/lib/lado-errors.test.ts

# 92. Ask 탭 승인 목적 줄·질문 형식 (#207 (#192))
cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoApprovalHeadlineOfFixture|TestLadoApprovalHeadlineOfOddDetails|TestLadoApprovalHeadlineText|TestLadoApprovalQuestion|TestCheckLadoAskQuestion|TestLadoAskQuestionRisky|TestLadoAskQuestionFirstLine)$'
cd backend && go test ./internal/service/report/ -count=1 -run '^(TestCreateRefusedByCheckNoteStoresNothing|TestCreatePassedByCheckNoteStores|TestCheckNoteRunsAfterTheSessionChecks|TestCreateWithoutCheckNoteIsUnchanged)$'
cd backend && go test ./internal/service/ladoask/ -count=1 -run '^(TestCheckReportRefusesANeedsInputThatIsNotAQuestion|TestCheckReportPassesAQuestion|TestCheckReportChecksOnlyLadoAskWorkersNeedsInput|TestCheckReportPassesWhenTheSettingsCannotBeRead|TestListKeepsTheQuestionOpenAfterAStuckReport|TestChatApprovalAskLeadsWithThePurpose|TestChatApprovalAskInEnglishDerivesAHeadline|TestChatApprovalAskWithoutAHeadlineKeepsTheSummary)$'
cd backend && go test ./internal/daemon/ -count=1 -run '^TestLadoAskQuestionCheckWiring$'
cd backend && go test ./internal/service/ladotask/ -count=1 -run '^TestOrchestratorSectionHandlesLadoWorkersStuckReports$'
cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestAskFormParagraphIsTheWrittenForm|TestNeedsInputNoteExamplesPassTheQuestionCheck|TestAskWorkerPromptsCarryTheQuestionForm|TestDecisionPlaceholdersAreQuestions|TestOwnerPromptsTellHowToResolveReviewThreads|TestWorkerPromptOfAGitHubTaskHasNoMergeRequestOptions|TestIntegrationPromptTellsHowToOpenTheMergeRequest|TestEveryWorkerPromptNamesTheReservedMigrationNumber)$'
cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^TestTickAsksARestingWorkerToResolveReviewThreads$'
cd backend && go test ./internal/lifecycle/ -count=1 -run '^TestReviewCommentsMessage_'
npm --prefix frontend test -- src/renderer/lib/lado-approval-headline.test.ts src/renderer/lib/lado-approval-headline.fixture.test.ts src/renderer/lib/lado-question.test.ts src/renderer/components/chat/ChatTimelineItems.test.tsx src/renderer/components/lado/LadoAskPanel.test.tsx

# 93. 지식 정원사 보류·목차 단계적 축약·정원사 단계 (#208 (#188))
cd backend && go test ./internal/domain/ -count=1 -run '^(TestRenderLadoKnowledgePromptIndexShortensTitles|TestRenderLadoKnowledgePromptIndexTruncates|TestRenderLadoKnowledgePromptIndexPriority|TestLadoKnowledgeGardenSettings|TestLadoGardenWorse|TestLadoNoticeGardenHeld|TestLadoStageParent|TestResolveLadoStageAgentsOrder|TestValidateLadoStageAgents)$'
cd backend && go test ./internal/service/ladoknowledge/ -count=1 -run '^(TestGardenNothingToDoHolds|TestGardenIndexOverflowHold|TestGardenRunOutcomes|TestGardenFailedRunHolds|TestGardenDueSettlesUnmeasuredRun|TestGardenStaleRatioAndGrace|TestGardenReadsOldFile|TestGardenDroppedLinesLeastLikelyFirst)$'
cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestAGardenerRunsTheGardenStage|TestGardenHoldsNoticeTheOrchestratorOnce)$'
cd backend && go test ./internal/service/ladostage/ -count=1 -run '^TestProjectView$'
cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^(TestLadoMigratePartReviews|TestReopenLeavesLadoTrackUnchanged)$'
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^TestLadoStageAgentsReplaceAScope$'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestLadoAPI_KnowledgeGardenRoutesWithTheRealService|TestLadoAPI_KnowledgeGardenRoutesPassTheRequest|TestLadoAPI_StageAgentsProject)$'
npm --prefix frontend test -- src/renderer/components/lado/LadoProjectKnowledgeCard.test.tsx src/renderer/components/lado/LadoProjectSection.test.tsx src/renderer/components/lado/LadoStageAgentsCard.test.tsx

# 94. 실행 워커의 격리 브라우저 (#210 (#189))
cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoBrowserEnabledFor|TestLadoBrowserSessionKeyAndPaths)$'
cd backend && go test ./internal/service/ladobrowser/ -count=1
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestApplyLadoSetupHomeMarksLadoBrowserRoles|TestCodexChatSpawnCarriesTheLadoBrowserMark)$'
cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoBrowser|TestReadOnlyLadoRolesAreRefusedTheBrowser)'
cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestBrowserSectionReachesOnlyExecutionWorkers|TestStandingPlacesTheBrowserSection)$'
cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestVerifySkillParagraph|TestIntegrationVerifySkills|TestDispatchNamesTheVerifySkillOfTheBase)$'
cd backend && go test ./internal/daemon/ -count=1 -run '^(TestWireLadoGivesBothPromptSourcesTheBrowserSection|TestStartLadoBrowserWritesTheSkillAndStopsWithCtx)$'

# 95. 늘 하는 명령 자동 허용 (#215 (#196))
cd backend && go test ./internal/ladoroutine/ -count=1
cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoRoutineCategoriesValid|TestLadoRoutineSettingsValidate|TestLadoRoutineSettingsJSONAndSHA256|TestLadoRoutineSettingsWidens|TestClipLadoAutoApprovalCommand|TestLadoPresenceRoutineSettings)$'
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoRoutineSettingsDefaultsAndChange|TestLadoAutoApprovalRecordListAndPrune)$'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestLadoRoutine_|TestLadoAutoApprovals_)'
cd backend && go test ./internal/adapters/chatdriver/acp/ -count=1 -run '^(TestSessionPermissionHook|TestApprovalDetailWithoutNoteHasNoRoutineKeys$)'
cd backend && go test ./internal/adapters/chatdriver/claudeacp/ ./internal/adapters/chatdriver/codexappserver/ -count=1 -run '^(TestLadoRoutine|TestWithLadoRoutineReason)'
cd backend && go test ./internal/adapters/chatdriver/registry/ -count=1 -run '^TestBuildWiresLadoRoutine$'
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestApplyLadoSetupHomeMarksExecutionWorkers|TestApplyLadoSetupHomeSetsTheRoutineOnExecutionWorkersOnly|TestApplyLadoSetupHomeLeavesTheRoutineOff|TestApplyLadoSetupHomeRemovesTheRoutineBeforeEveryReturn|TestLadoRoutineReachesEveryChatStartOfAnExecutionWorker)$'
cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestPromptAOCommandsAreRoutine|TestPromptAOHeredocPipe)$'
cd backend && go test ./internal/daemon/ -count=1 -run '^(TestWireLadoRoutine|TestLadoRoutine)'
npm --prefix frontend test -- src/main/lado-presence.test.ts src/main/lado-presence-wiring.test.ts src/renderer/lib/lado-routine.test.ts src/renderer/components/lado/LadoRoutineSection.test.tsx src/renderer/components/lado/LadoProjectSection.test.tsx src/renderer/components/lado/LadoAskPanel.test.tsx

# 96. 워커 브라우저의 프로젝트·역할별 설정 (#217 (#193))
cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoBrowserEnabledFor|TestLadoBrowserEnabledWith)$'
cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^TestLadoMigrateOrchestratorAutoClear$'
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoMigrateBrowserRoles|TestSetLadoProjectBrowserRoles|TestLadoOverlapWaitDefaultsOffForNewProjects)$'
cd backend && go test ./internal/service/ladoproject/ -count=1 -run '^TestBrowserRolesChangeNeedsPresence$'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestLadoAPI_GetProjectSettings|TestLadoAPI_ProjectBrowserRolesNeedPresence)$'
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestApplyLadoSetupHomeMarksLadoBrowserRoles|TestLadoBrowserMarkFollowsTheProjectSettings)$'
cd backend && go test ./internal/service/ladotask/ -count=1 -run '^TestBrowserSectionFollowsTheProjectSettings$'
cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestDispatchLeavesTheBrowserOutWhereItIsOff|TestTheIntegrationPromptFollowsTheBrowserSetting|TestVerifyBrowserOffFailsClosed)$'
cd backend && go test ./internal/daemon/ -count=1 -run '^TestWireLadoInstallsTheBrowserRoleSettings$'
cd backend && go test ./internal/cli/ -count=1 -run '^TestLadoBrowser'
npm --prefix frontend test -- src/main/lado-presence.test.ts src/renderer/components/lado/LadoProjectBrowserCard.test.tsx

# 97. 완료를 보고한 워커 세션 다시 닫기 (#221 (#216))
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestRequestKillNamesTheFailedStage|TestRequestKillNamesNoStageWhenTheSessionEnds|TestKillNamesAStageInEveryFailedReturn|TestKill_RecordsPreservedWorkspaceForTheApp)$'
cd backend && go test ./internal/service/session/ -count=1 -run '^TestRequestKillKeepsTheFailedStageThroughTheAPIError$'
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^TestLadoFinishedWorker'
cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestAWorkerThatReportedDoneIsClosedUntilItEnds|TestAWorkerInUseIsNotClosed|TestAWorkerLadoStillNeedsIsNotClosed|TestAWorkerOfAFailedAttemptGivesItsSlotToTheNext|TestAPassClosesTheWorkersLeftLast|TestARepeatedCloseFailureIsLoggedOnce|TestAFailedCloseLogsNoSecret|TestAPersonHearsOnceOfAWorkerThatDoesNotStop)$'
cd backend && go test ./internal/domain/ -count=1 -run '^TestLadoAlert'

# 98. PR 의 Windows CI 와 보호의 Git Bash 경로 (#223 (#222))
cd backend && go test ./internal/adapters/workspace/... -count=1 -run 'Destroy|Discard|Sweep|Kill|RunPostCreate|TaskNaming|RenameTaskBranch'
cd backend && go test ./internal/cli/ -count=1 -run 'Lado|Hooks|Bot|Telemetry'
cd backend && go test -tags e2e ./internal/cli/ -count=1 -run '^TestE2E_SpawnAndProjectAddDTORoundTrip$'
cd backend && GOOS=windows go vet -tags e2e ./internal/cli/ ./internal/adapters/workspace/...
node --test scripts/ci-lanes.test.mjs scripts/ci-sharding.test.mjs scripts/create-migration.test.mjs scripts/ci-test-delta.test.mjs

# 99. 새 시작 경로의 LADO 게이트 (#226 (#214))
cd backend && go test ./internal/service/ladogate/ -count=1 -run '^(TestAuthorizeSpawnRefusesSubagentsByTheirParentsProject|TestAuthorizeSpawnOfASubagentFailsClosed|TestAuthorizeSpawnRefusesRoutineWorkersInALadoProject|TestAuthorizeTransferKeepsLadoSessionsOnThisComputer|TestAuthorizeTransferFailsClosed)$'
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestSubagentOfALadoSessionIsRefusedBeforeARowExists|TestSubagentOutsideLadoStartsAsUpstream|TestPrepareTransferAsksTheLadoGateFirst|TestTrackedDaemonSendAsksTheWorkGate)$'
cd backend && go test ./internal/service/session/ -count=1 -run '^(TestClaimCreatedPRsFollowsLadoSessions|TestTransferErrorKeepsTheLadoRefusal)$'
cd backend && go test ./internal/service/project/ ./internal/service/ladoproject/ -count=1 -run '^(TestAddRepoIsRefusedInLadoMode|TestLadoModeIsRefusedOnceTheRootMoved)$'
npm --prefix frontend test -- src/renderer/lib/lado-errors.test.ts

# 100. upstream 과 맞춘 여섯 결정 (#226 (#214))
cd backend && go test ./internal/daemon/ -count=1 -run '^(TestOrchestratorModeIsV1WhateverIsSaved|TestDaemonKeepsLadoSyncWiring)$'
cd backend && go test ./internal/lifecycle/ ./internal/observe/scm/ -count=1 -run '^(TestLadoSessionsAreNeverArchivedOnMerge|TestLadoSessionsPollOnlyOpenPRsWhateverTheirMergePolicy)$'
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestLadoWorkerGetsNoClaudeInChromeUnderAnyUpstreamChoice|TestSubagentStartsOnTheLadoHome|TestLadoPromptReplacementsMatchAOsText|TestWorkerPromptTeachesThreadResolutionThroughTheDaemon)$'
npm --prefix frontend test -- src/renderer/components/settings/GeneralSettingsSection.test.tsx src/renderer/components/settings/HarnessSettingsSection.test.tsx

# 101. 피드백 묶음·리뷰어 checkout·채팅 호스트의 LADO 규칙 (#226 (#214))
cd backend && go test ./internal/lifecycle/ -count=1 -run '^(TestLadoRulesHoldInOnePaste|TestLadoRulesHoldInTheOverflowFile|TestLadoRulesHoldInChatRelays)$'
cd backend && go test ./internal/attachmentstore/ ./internal/service/ladoverify/ -count=1 -run '^(TestFitAgentTextIgnoresItsDirectory|TestOverflowedFeedbackKeepsTheWorktreeClean)$'
cd backend && go test ./internal/review/ ./internal/domain/ -count=1 -run '^(TestWorkspaceCheckoutKeepsLadosReviewerHooks|TestWorkspaceCheckoutAcceptsAnSSHPort|TestLadoSameRemoteHost)$'
cd backend && go test ./internal/adapters/chatdriver/persistenthost/ -count=1 -run '^(TestLadoSessionsDoNotShareAClaudeHost|TestLadoSessionsDoNotShareACodexHost)$'
cd backend && go test ./internal/session_manager/ -count=1 -run '^TestLadoLaunchEnvStaysInTheSharedHostKey$'

# 102. upstream 규칙에 맞춘 LADO 코드 (#226 (#214))
cd backend && go test ./internal/storage/sqlite/ -count=1 -timeout 45m -run '^(TestSyncedBuildCreatesANewDatabase|TestSyncedBuildOpensForkMainDatabase)$'
cd backend && go test ./internal/cli/ -count=1 -run '^TestEveryCommandPrintsJSONOrRefusesIt$'
npm --prefix frontend test -- src/renderer/design-system-guard.test.ts

# 103. Connectors 탭의 LADO 채택 서버 (#229 (#162))
npm --prefix frontend test -- src/renderer/components/settings/harness/HarnessConnectorsPanel.test.tsx
# 104. 한도 때 새 워커의 시작 계정 (#228 (#161))
cd backend && go test ./internal/service/agentaccounts/ -count=1 -run '^TestLaunchTargetPicksMostRoomBesideTheDefault$'
cd backend && go test ./internal/service/ladowatch/ ./internal/service/ladoqueue/ ./internal/service/ladotask/ -count=1
cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoNoticeAccountLimitedHandoffIn|TestLadoLaunchAccountMoved)$'
cd backend && go test ./internal/daemon/ -count=1 -run '^(TestWireLadoWorkGivesTheWatchTheAccountMove|TestLadoWatchLaunchTargetsComeFromTheAccounts|TestDaemonGivesLadoTheAccountMoveSetting)$'
test "$(grep -c 's.handoffRoom(ctx' backend/internal/service/agentaccounts/service.go)" = 2

# 105. 권한 요청의 저장된 tool_call 병합 (#233 (#232))
cd backend && go test ./internal/adapters/chatdriver/acp/ ./internal/adapters/chatdriver/claudeacp/ -count=1 -run '^(TestRequestPermissionMergesStoredToolCallForPolicy|TestRequestPermissionMergesStoredToolCallForInteractiveApproval|TestLadoPermissionMergeFillsTheHookRequest|TestLadoPermissionMergeStandardPolicyAcceptEdits|TestLadoPermissionMergeQwenQuestionFromStoredCall|TestReviewerPermissionPolicyAllowsOnlyTheSubmitCommands|TestLadoPermissionWireReviewerSubmits|TestLadoPermissionWireWorkerRoutine)$'

# 106. 스킬 읽기 확인과 스킬 갱신 모으기 (#238 (#236))
cd backend && go test ./internal/service/ladoskill/ ./internal/service/ladoskillscan/ -count=1
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run 'LadoSkill|^TestLadoMigrateSkillUse'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoSkill'
cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^(TestEvidenceParsesTheSkillsSection|TestRecordHandsTheSkillsSectionOn)$'
cd backend && go test ./internal/service/ladotask/ -count=1 -run 'SkillUpkeep|UnknownSkills|^TestSkippedMessageText$|^TestPlanViewWithoutASkillCheck$|^TestReferencesSectionSplitsSkillsAndNotes$|SkillCandidate|^TestGardenerNamesFeatureNotesAsCandidates$'
cd backend && go test ./internal/service/ladosetup/ -count=1 -run '^TestReferenceListSingleRepository$'
cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestEvidenceFormStaysWithinItsSize|TestPromptsAskForTheSkillsSection)$'
cd backend && go test ./internal/daemon/ -count=1 -run '^TestLadoSkillWiring$'
npm --prefix frontend test -- src/main/lado-presence.test.ts src/renderer/components/lado/LadoSkillUse.test.tsx src/renderer/components/lado/LadoSkillUpkeepCard.test.tsx

# 107. 스킬 생성·수정 제안 (#240 (#237))
cd backend && go test ./internal/service/ladoskillproposal/ -count=1
cd backend && go test ./internal/domain/ -count=1 -run 'LadoSkillProposal|^TestLadoNoticeSkillProposedIn$'
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run 'LadoSkillProposal|^TestLadoMigrateSkillProposal'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoSkillProposal'
cd backend && go test ./internal/service/ladotask/ -count=1 -run 'SkillProposal'
cd backend && go test ./internal/service/ladoskill/ -count=1 -run '^TestCreateFromNotes'
cd backend && go test ./internal/service/ladoknowledge/ -count=1 -run '^TestSourceNotes'
cd backend && go test ./internal/daemon/ -count=1 -run '^TestLadoSkillProposal'
npm --prefix frontend test -- src/renderer/components/lado/LadoSkillProposalCard.test.tsx src/renderer/components/lado/LadoProjectSection.test.tsx src/renderer/lib/lado-errors.test.ts

# 108. 저장소가 여럿인 프로젝트의 스킬 (#241 (#239))
cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoResolveSkill|TestLadoResolveSkillUnsure|TestLadoResolveSkillSingleRepository|TestLadoCheckSkillNames|TestLadoSkillDisplayName|TestLadoPathRepo|TestLadoPartRepos|TestLadoSkillProposalRepoTarget|TestCleanLadoSkillReportRepos)$'
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoMigrateSkillRepos|TestReplaceLadoSkillNotesKeepsRepos|TestLadoSkillProposalRepos)$'
cd backend && go test ./internal/service/ladosetup/ -count=1 -run '^(TestReferenceList|TestSkillList)'
cd backend && go test ./internal/service/ladoskillscan/ -count=1
cd backend && go test ./internal/service/ladoskill/ -count=1 -run 'Workspace|^TestSingleRepoUpkeepRefusesARepository$'
cd backend && go test ./internal/service/ladoskillproposal/ -count=1 -run 'Workspace|^TestJoinReposBase$'
cd backend && go test ./internal/service/ladotask/ -count=1 -run '^(TestWorkspaceReferences|TestPlanViewWorkspaceSkillNames$|TestCriticMessageNamesAmbiguousSkills$|TestSkippedMessageNamesAmbiguousSkills$|TestCreateFromSkillUpkeepInAWorkspaceChild$|TestCreateFromSkillProposalInAGitLabChild$|TestSkillIssuesRefuseAFolderWithoutARepository$)'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestLadoSkillProposalsViewRouteRepos|TestLadoSkillUpkeepRepoErrors)$'
cd backend && go test ./internal/service/ladoqueue/ ./internal/service/ladoverify/ -count=1 -run '^(TestSingleRepoEvidenceFormIsAsBefore|TestPromptsAskForTheSkillsSection|TestEvidenceParsesTheSkillsSection)$'
cd backend && go test ./internal/daemon/ -count=1 -run '^TestLadoSkillWorkspaceWiring$'
npm --prefix frontend test -- src/renderer/components/lado/LadoSkillUpkeepCard.test.tsx src/renderer/components/lado/LadoSkillUse.test.tsx src/renderer/components/lado/LadoSkillProposalCard.test.tsx src/renderer/components/lado/LadoTaskDialog.test.tsx src/renderer/lib/lado-errors.test.ts
# 109. 끝난 세션 본문을 읽지 않는 세션 목록과 쉬는 데몬의 부하·로그 상한 (#244 (#224))
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^(TestLadoSessionListsOmitTerminatedPrompts|TestLadoUpdateSessionFromListKeepsStoredPrompts|TestLadoUpdateSessionFromListWritesNewPrompt|TestLadoUpdateSessionUnmarkedClearsPrompt|TestLadoListLiveSessionsSkipsTerminated|TestLadoSessionLatestUserPromptsReadsTerminated|TestGivenUpMissingSourceStopsDiscoveryAndIsListedForRecheck|TestSettledBindingWithMissingSourceStopsDiscovery)$'
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestLadoRestoreAllLaunchesWithStoredPrompt|TestLadoRestoreAllSkipsSessionItCannotReread)$'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestWithOmittedPromptsFillsOnlyEmptyOmittedRows|TestListedTerminatedSessionLatestMessageMatchesSingleRead)$'
cd backend && go test ./internal/observe/usage/ -count=1 -run '^(TestLadoIngestorGivesUpMissingTranscriptOfLiveSession|TestLadoIngestorGiveUpSettlesFinishedSessionBinding|TestLadoMissingTranscriptIsReadWhenItReturns|TestLadoCoordinatorStopsRetryingGivenUpSource|TestCoordinatorReconcilesAfterMissingSource)$'
cd backend && go test ./internal/service/usage/ -count=1 -run '^TestLadoRecheckGivenUpSourcesReactivatesReturnedFiles$'
cd backend && go test ./internal/daemon/ -count=1 -run '^(TestLadoLiveSessionsListOnlyLiveSessions|TestLadoLiveSessionsWiring|TestLadoCrashModeKeepsSlogOffStderrOnceTheFileIsAttached|TestLadoCrashModeWithoutFileLogsToStderr|TestLadoDefaultModeTeesToStderrAndFile|TestLadoDaemonLogWriterClearsTheModeVariable|TestLadoTruncateLargeStderrClearsOnlyARegularFileOverTheCap)$'
cd backend && go test ./internal/skillassets/ -count=1
npm --prefix frontend test -- src/main/lado-daemon-log.test.ts
# 110. 끝난 LADO 워커가 남긴 프로세스 정리 (#254 (#249))
cd backend && go test ./internal/service/ladoreap/ -count=1
cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoOwnerMarkRoundTrip|TestLadoOwnerMarkEmptyParts|TestParseLadoOwnerMarkRejectsOtherShapes)$'
cd backend && go test ./internal/sessionenv/ -count=1 -run '^TestScrubForDaemonDropsLadoOwnerMark$'
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestLadoOwnerMarkOnlyOnExecutionWorkers|TestLadoOwnerMarkNeedsAnInstallationKey|TestLadoOwnerKeyAloneMarksWorkers|TestLadoOwnerMarkStaysInTheSharedHostKey|TestLadoReapGuardWaitsForKillToFinishItsCleanup|TestLadoReapGuardTargets|TestLadoReapGuardRefusesARestoreMeanwhile)$'
cd backend && go test ./internal/lifecycle/ -count=1 -run '^(TestMarkTerminatedNotifiesLadoSessionEnded|TestMarkTerminatedDoesNotWaitForLadoSessionEnded)$'
cd backend && go test ./internal/daemon/ -count=1 -run '^TestLadoReap'
# 111. 세션 목록의 마지막 메시지 한 줄을 정할 만큼만 본문을 처리 (#252 (#246))
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestLadoLatestMessageLineMatchesOldRule|FuzzLadoLatestMessageLine|TestLadoMessageLineAllocationBound|TestLatestMessageLineReadsFirstPlainLine)$'
# 112. 작업 상세의 예상 저장소 (#256 (#255))
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoAPI_TaskShowsTheGuessedRepositoryApart$'
cd backend && go test ./internal/domain/ -count=1 -run '^TestLadoGuessedPRRepoDecidesNothing$'
cd backend && go test ./internal/service/ladoverify/ -count=1 -run '^TestApproveTaskIgnoresTheGuessedRepository$'
cd backend && go test ./internal/service/ladotask/ -count=1 -run '^TestCompletionReadsEveryRepositoryWithAGuess$'
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^TestLadoGuessedPRRepoSettlesWithAPRInAnotherRepository$'
npm --prefix frontend test -- src/renderer/components/lado/lado-task-status.test.ts src/renderer/components/lado/LadoTaskDialog.test.tsx src/renderer/i18n/instance.test.ts src/renderer/i18n/renderer-coverage.test.ts

# 113. LADO 워커의 CPU 우선순위 낮추기 (#259 (#248))
cd backend && go test ./internal/ladopriority/ -count=1
cd backend && go test ./internal/adapters/chatdriver/persistenthost/ -count=1 -run '^(TestMarkedHostLowersTheProviderAndLogsIt|TestLadoSessionsDoNotShareAClaudeHost)$'
cd backend && go test ./internal/cli/ -count=1 -run '^TestAgentProcessSuperviseLowersALadoWorker$'
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestApplyLadoSetupHomeMarksEveryLadoSessionForLowPriority|TestApplyLadoSetupHomeLeavesTheWorkerAtNormalPriority|TestLadoLowPriorityReachesChatAndTerminalSpawns)$'
cd backend && go test ./internal/review/ -count=1 -run '^TestOnlyAReviewerOfALadoWorkerIsMarkedForLowPriority$'
cd backend && go test ./internal/daemon/ -count=1 -run '^(TestWireLadoLowPriorityGivesBothSidesTheSetting|TestDaemonWiresTheLadoWorkerPriority)$'
cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^TestLadoMigrateLowerWorkerPriority$'
cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^TestSetSettingsRecordsTheWorkerPriority$'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoAPI_DispatchSettingsLowerWorkerPriority$'
npm --prefix frontend test -- src/renderer/components/settings/RunsSection.test.tsx src/renderer/lib/lado.test.ts

# 114. 슬랙 커넥터와 받는 세션 (#260 (#253))
cd backend && go test ./internal/service/connectors/ -count=1 -run '^(TestAnOldFileWithoutLadoGivesTheConnectorToEverySession|TestAnOrchestratorConnectorReachesOnlyOrchestrators|TestNewConnectorPathsSaveTheirReceivers|TestAnUpdateKeepsTheLadoSettings|TestTheRedirectAddressFollowsTheDaemonPort|TestASlackAppSignsInWithoutRegistrationAndOnlyItsScopes|TestAConnectorWithoutAnAppStillRegistersItself|TestSlackRefusesWhatThePolicyDoesNotPassWithoutReachingSlack|TestSlackBodiesAreRebuiltAndKeepTheNegotiatedFields|TestTheToolTableIsTheOnlyPlaceForToolNames|TestASendBecomesADraftAndGoesOutOnceWithItsArgumentsAfterApproval|TestTwoApprovalsAtOnceSendOnce|TestASendWithNoAnswerIsUnknownAndNotSentAgain)$'
cd backend && go test ./internal/daemon/ -count=1 -run '^TestWireConnectorsGivesOrchestratorConnectorsOnlyToOrchestrators$'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestHTTPCreateSavesAConnectorForTheOrchestratorOnly|TestLadoConnectorAccess|TestLadoSlack|TestLadoConnectorAppIsSavedWithoutShowingTheSecret)'
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^TestRecordLadoConnectorChangeStoresProofAndAuditTogether$'
cd backend && go test ./internal/service/ladosetup/ ./internal/mcpserver/ -count=1 -run 'Connector|RepoSplit|Split'
npm --prefix frontend test -- src/main/lado-presence.test.ts src/preload.test.ts src/renderer/components/settings/ConnectorsSection.test.tsx src/renderer/components/lado/LadoConnectorAccessDialog.test.tsx src/renderer/components/chat/LadoSlackDraftCard.test.tsx src/renderer/components/chat/ConnectorProposalDock.test.tsx src/renderer/components/chat/SessionChatSurface.test.tsx

# 115. LADO 실행 워커의 CPU 상한과 무거운 실행 차례 (#266 (#257), #273 (#264))
cd backend && go test ./internal/ladoheavy/ ./internal/ladopriority/ -count=1
cd backend && go test ./internal/cli/ -count=1 -run '^TestLadoHeavy'
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestLadoCPULimit|TestLadoHeavy|TestLadoGradleDaemon)'
cd backend && go test ./internal/daemon/ -count=1 -run '^(TestLadoDaemonWiresTheHeavyRuns|TestLadoHeavyPolicyFollowsTheSetting|TestLadoHeavyWatchKeepsThePolicyAndReadsTheBoard|TestLadoHeavyWiringGivesTheSessionManagerBothSources|TestLadoGradleSweepDeletesEndedWorkersOnly|TestLadoGradleSweepNeedsTheGuard|TestLadoGradleSweepRunsWithTheWatch)$'
cd backend && go test ./internal/ladoroutine/ -count=1 -run '^TestLadoHeavyWrapperSameDecision$'
cd backend && go test ./internal/service/ladoqueue/ -count=1 -run '^(TestLadoDeadlineMovesByTheHeavyWait|TestLadoHeavyParagraphInEveryWorkerPrompt|TestLadoHeavyParagraphOff|TestLadoSetSettingsRecordsTheCPULimitAndHeavyRuns)$'
cd backend && go test ./internal/service/ladotask/ -count=1 -run '^TestLadoRunInputCarriesTheHeavyLimits$'
cd backend && go test ./internal/service/ladowatch/ -count=1 -run '^(TestLadoHeavyRunIsNotAStall|TestLadoHeavyRunsAskedOnlyForRestingWorkers)$'
cd backend && go test ./internal/domain/ -count=1 -run '^TestLadoDispatchSettingsCPULimitAndHeavyRuns$'
cd backend && go test ./internal/storage/sqlite/ -count=1 -run '^TestLadoMigrateHeavyRuns$'
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^TestLadoDispatchSettingsHeavyRunsRoundTrip$'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoAPI_DispatchSettingsCPULimitAndHeavyRuns$'
npm --prefix frontend test -- src/renderer/components/settings/RunsSection.test.tsx src/renderer/lib/lado.test.ts
# 116. 채팅 세션의 LADO 가드 훅 (#269 (#251))
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestChatLaunchInstallsLadoGuardHooksForEveryLadoSession|TestLadoGuardHooksSurviveChatStartsAndBorrowingSubagents)$'
# 117. upstream 새 입력·시작·병합 경로의 LADO 게이트 (#269 (#251))
cd backend && go test ./internal/mcpserver/ -count=1 -run '^TestLadoRefusalsMatchOverHTTPAndStdio$'
cd backend && go test ./internal/service/chat/ -count=1 -run '^(TestLadoGateRefusesSwitchAndContinueBeforeTheTurnStops|TestLadoGateRefusesAGoalBeforeTheAgentWorksOnIt)$'
cd backend && go test ./internal/session_manager/ -count=1 -run '^(TestLadoGateKeepsAPreparedTaskFromStartingItsAgentEarly|TestLadoGateKeepsTheResumeAfterQuitSweepFromRestartingAStoppedSession)$'
cd backend && go test ./internal/service/pr/ -count=1 -run '^TestMergeAsksTheGate$'
cd backend && go test ./internal/service/ladopresence/ -count=1 -run '^TestDirectSession$'
# 118. LADO 세션의 기본값과 자동 시작 (#269 (#251))
cd backend && go test ./internal/session_manager/ -count=1 -run '^TestLadoSpawnKeepsItsModeAndModelOverSettingsDefaults$'
cd backend && go test ./internal/daemon/ -count=1 -run '^TestOrchestratorModeIsV1WhateverIsSaved$'
cd backend && go test ./internal/service/session/ -count=1 -run '^TestLadoDispatcherStartsNeverPause$'
cd backend && go test ./internal/observe/scm/ -count=1 -run '^TestPoll_RetainedTerminatedSessionKeepsOpenPRObserved$'

# 119. LADO 실행이 지금 병합할 수 있을 때만 병합 가능 (#274 (#267))
cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoMergeVerdictOfStates|TestLadoMergeVerdictNeedsEveryOpenPR|TestLadoMergeApprovedHeads)$'
cd backend && go test ./internal/service/ladomergeverdict/ -count=1
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^TestLadoMergeVerdictReadsAreBatched$'
cd backend && go test ./internal/service/session/ -count=1 -run '^(TestListLowersMergeableLadoSessionsThatAreNotReady|TestListFailsClosedOnlyForLadoWorkersWhenVerdictsCannotBeRead)$'
cd backend && go test -race ./internal/lifecycle/ -count=1 -run '^(TestReadyToMergeFollowsLadoVerdict|TestLadoEventNoticeMatchesSCMNotice|TestReadyToMergeOnLadoVerdictReadError|TestResolveHeldLadoMerges)$'
cd backend && go test ./internal/daemon/ -count=1 -run '^(TestLadoMergeNoticesStartupPassRetriesUntilItResolves|TestLadoMergeNoticesRejudgeSessionsOfLadoChanges|TestDaemonKeepsLadoSyncWiring)$'
npm --prefix frontend test -- src/renderer/components/lado/lado-merge-hold.test.ts src/renderer/lib/pr-display.test.ts src/renderer/lib/session-pr-line.test.ts src/renderer/lib/event-transport.test.ts src/renderer/hooks/useWorkspaceQuery.test.tsx src/renderer/components/PRPills.test.tsx src/renderer/components/SessionsBoard.test.tsx src/renderer/components/SidebarV2.test.tsx
npm --prefix packages/mobile test -- lib/sessionStatus.test.ts lib/orchestratorView.test.ts lib/prView.test.ts lib/prMerge.test.ts

# 120. 메일·메시지 전송과 환불은 개발자가 허락한 것만 (#284 (#282))
cd backend && go test ./internal/ladosend/ -count=1
cd backend && go test -race ./internal/service/ladosendpermit/ -count=1
cd backend && go test ./internal/cli/ -count=1 -run '^(TestLadoSendGateReplay|TestLadoSendGateDeniesAFinalCallItCannotCheck|TestLadoSendGateLeavesAnEarlierRefusal|TestLadoSendGateReplacesAnAutomationAllow|TestLadoSendGateIgnoresOtherHooks|TestLadoPermitRequest)$'
cd backend && go test ./internal/adapters/agent/claudecode/ -count=1 -run '^TestLadoChatLaunchInstallsTheSendGate$'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^TestLadoSendPermitApprovalNeedsProofForTheSameSHA$'
npm --prefix frontend test -- src/main/lado-presence.test.ts src/main/lado-presence-wiring.test.ts src/preload.test.ts src/renderer/components/chat/LadoSendPermitCard.test.tsx src/renderer/components/chat/SessionChatSurface.test.tsx src/renderer/components/lado/LadoAskPanel.test.tsx

# 121. 모든 LADO 프로젝트의 결정을 내 차례 한 화면에서 (#287 (#280))
cd backend && go test ./internal/domain/ -count=1 -run '^(TestLadoTaskTurnCoversEveryCode|TestLadoTaskTurnOf|TestLadoTaskTurnDBChange|TestLadoTaskTurnConfirmOnlyRecord|TestLadoTaskTurnWorkerGone|TestLadoAskRecommendation|TestLadoAskNoteExamplePassesTheChecks)$'
cd backend && go test ./internal/service/ladoturn/ ./internal/service/ladodecision/ ./internal/service/ladoask/ ./internal/service/ladorelay/ -count=1
cd backend && go test ./internal/service/ladoqueue/ -count=1
cd backend && go test ./internal/storage/sqlite/store/ -count=1 -run '^TestLadoDecisionMetricsReads$'
cd backend && go test ./internal/httpd/controllers/ -count=1 -run '^(TestLadoMyTurnHandledValidatesAndRecordsOnce|TestLadoMyTurnListsAndTaskListAgreeOnTurn|TestLadoDecisionMetricsRoute)$'
npm --prefix frontend test -- src/renderer/components/lado/LadoMyTurn.test.tsx src/renderer/components/lado/LadoLanes.test.tsx src/renderer/components/lado/LadoSessionLine.test.tsx src/renderer/components/lado/LadoAskPanel.test.tsx src/renderer/components/Sidebar.test.tsx src/renderer/components/SidebarV2.test.tsx
```

</details>

## 통합 검수

통합 워커가 파트 8개(baseline·merge·storage·session·api·adapters·fe·feboard)를 통합 브랜치에 합친 뒤 서로, 그리고 계획 전체와 맞춰 봤다. 본 것: 같은 일을 두 번 한 곳, API·이름 어긋남, 겹친 도우미, 다른 파트가 바꾼 것을 옛 모양으로 쓰는 곳, 문서와 코드·문서끼리의 어긋남, 파트 경로 밖 변경.

| # | 어긋남 | 어느 파트 사이 | 고친 것 | 커밋 |
|---|---|---|---|---|
| 1 | 응답 언어(#116) 메뉴에 upstream 의 새 앱 언어 `ru`·`tr` 이 있는데 백엔드 `domain.LadoResponseLanguage` 에는 없어, 고르면 저장이 거절됐다 | fe·feboard ↔ api | `LadoResponseLanguageRussian`·`LadoResponseLanguageTurkish` 와 이름표를 더하고 테스트를 10개 언어로 맞췄다 | `b526b4ea57` |
| 2 | R5(프런트 충돌 덩어리는 upstream 쪽)로 `forge.config.ts` 의 deb·rpm `homepage` 와 `HomePage.tsx` 의 GitHub 링크가 upstream 저장소로 돌아갔다(#2 포크 기본값) | merge ↔ fe | 포크 저장소 주소로 되돌렸다 | `b526b4ea57` |
| 3 | `notification-signals.test.ts` 의 `lado_alert` 테스트가 R5 로 빠졌다(코드는 남음) | merge ↔ fe | 테스트를 다시 넣었다 | `b526b4ea57` |
| 4 | merge 파트가 `host-packages.yml` 행렬을 `fromJSON` 목록으로 바꿨는데 `release-workflows.test.ts` 는 옛 include 모양을 읽었다 | merge ↔ fe | 테스트가 `fromJSON` 목록과 Linux 한 행을 읽게 했다 | `b4b41287cb` |
| 5 | 격리 앱에서 계획 승인 확인 창 대신 `ORIGIN_FORBIDDEN`(403)이 나왔다. upstream 의 정확한 Origin 검사(`httpd/cors.go` `browserRequestAllowed`)가 `Sec-Fetch-Site` 는 있고 `Origin` 은 없는 Electron `net.fetch` 를 막는다. fe 는 presence IPC 를 옛 모양 그대로 되살렸다 | api(upstream httpd) ↔ fe | `registerLadoPresenceIpc` 에 Node `fetch` 를 넘기고, main.ts 연결을 읽는 `lado-presence-wiring.test.ts` 를 더했다. 고친 뒤 확인 창이 병합 전과 같이 뜬다(점검표 10행) | `681a2b988e` |
| 6 | #22 작업 공간 자산: adapters 는 upstream #8701(비저장소 폴더 복사 없음)을 받아 `needs_init` 폴더를 건너뛰고 `cfg.Assets` 를 채우지 않았다. api(`ao project set-config` 의 `workspaceAssets`)와 feboard(`WorkspaceAssetsSettings`)는 설정을 그대로 두어, 설정이 효과 없이 남았다. 실제 DB 사본에는 `needs_init` 행이 두 워크스페이스 프로젝트에 7개·16개 있고, 병합 빌드로 돌린 뒤에도 그대로 남는다(upstream 은 새로 기록하지 않을 뿐 옛 행을 지우지 않고, API 목록에서만 `.git` 없는 행을 숨긴다) | adapters ↔ api·feboard | 계획이 정하지 않은 결정이라 개발자에게 물었고 B(포크 복사 되살림)로 정했다. `ladoApplyWorkspaceAssets` 가 `needs_init` 이면서 `.git` 이 없는 폴더를 `cfg.Assets` 에 넣는다. 병합 때 빠진 포크 테스트 단언 두 곳을 되살렸다 | (이 커밋) |

확인했고 어긋남이 없던 것:

- 겹친 구현·도우미: `claudecode.InvalidateBinaryResolution` 은 upstream 것 하나, 시작 재연결 재시도는 upstream 것 하나, `safeNativeTranscriptPath` 사본은 지워졌다. `lado_usage_summary.go` 의 타입은 LADO 작업 사용량만 쓴다.
- 공용 계약: `e2e/support/fake-bridge.ts` 의 `lado` 스텁은 `satisfies AoBridge` 로 preload·`bridge.ts` 와 맞는다(타입 검사 0건). `frontend/scripts/sync-tray-catalog.mjs` 를 다시 돌려도 `tray-catalog.generated.ts` 에 차이가 없다.
- 생성 파일: `npm run sqlc && npm run api` 뒤 차이 없음. 미완 훅 표시 0건.
- 파트 경로 밖 변경: 파트마다 자기 커밋이 바꾼 파일(`git diff --name-only $(git merge-base <병합>^1 <병합>^2) <병합>^2`)을 계획의 파트 경로와 대조했다. 경로 밖은 두 파트, 9개 파일이다. 모두 이유가 있고 다른 파트의 변경과 부딪히지 않았다.
  - adapters → `session_manager/manager.go`(session 경로): merge 파트의 미완 훅 표가 이 자리(#22 수집 루프)를 adapters 에 맡겼다. 결과는 6번의 결정 대상이다.
  - fe → `components/lado/` 7개 파일(feboard 경로): upstream 이 지운 `settings/CodexAccountDetails` 대신 fe 가 만든 `settings/lado-format.ts` 로 import 한 줄씩만 바꿨다. feboard 도 `LadoAccountLimitRelease.tsx` 를 고쳤지만 다른 자리라 자동 병합됐다.
  - fe → `frontend/scripts/sync-tray-catalog.mjs`(계획상 통합 19단계 몫): R5 로 빠진 LADO presence 키를 되살렸다. 통합이 다시 돌려도 `tray-catalog.generated.ts` 차이가 없다.
- 문서: TDD §1.2 의 사라진 훅 파일 행(`agent_switching*.go`, `GlobalNewTaskDialog.tsx`), db.go 훅 자리, 로케일 수(8 → 10), 지워진 cues 컨트롤러 언급을 통합이 고쳤다(§1.2 "After the first upstream sync (#130)" 블록, §1.4, §1.5).

결정: #22 — 개발자가 B 를 골랐다(2026-12-09). 이미 `needs_init` 행으로 등록된 폴더는 병합 전처럼 복사된다. upstream 의 새 등록은 비저장소 폴더를 기록하지 않으므로, 병합 뒤 새로 등록하거나 다시 스캔한 워크스페이스의 비저장소 폴더는 복사되지 않는다(PR 위험 항목, 후속 작업).

후속: #137 이 이 한계를 풀었다. 등록 행이 있는 워크스페이스는 위처럼 등록 행만 복사하고, 등록 행이 없는 워크스페이스(병합 뒤 새로 등록·다시 등록한 것)는 upstream `.worktreeinclude` 와 같은 "무시된 것만" 규칙으로 루트 저장소가 무시하는 최상위 비저장소 폴더를 복사한다(`service/ladoworkspaceassets` `Folders`). `symlinks` 에 든 폴더와 빌드 산출물 이름(`DiscoveredFolderSkips`)은 빠지고, 세션 브랜치의 `.gitignore` 가 무시하지 않는 폴더는 어댑터가 건너뛰어 `SkippedAssetFolders` 로 보고한다. upstream 등록 코드(`service/project/`)와 `worktree_include.go` 는 고치지 않았다. 설정 카드는 같은 함수를 부르는 `GET /api/v1/lado/projects/{projectId}/workspace-assets` 로 실제로 복사되는 폴더만 보인다.

## upstream 새 기능과 포크 다음 작업의 겹침

upstream 의 다음 변경은 포크가 계획한 작업(#129 Ask 목록, #119 저장소 하네스 분리, #22 작업 공간 자산)과 로컬 설정 채택(#14)에 닿는다. 이 병합에서는 고치지 않았다. 그 작업을 계획할 때 먼저 본다(풀린 행은 "지금 상태"에 적었다).

| upstream | 무엇 | 겹치는 포크 작업 | 지금 상태와 볼 것 |
|---|---|---|---|
| #9710 `494eecf376` | 오케스트레이터 인스펙터의 Workers 목록을 "다음 단계를 누가 쥐었나"(Needs you·Working·In review·Ready to merge·Idle·Done)로 묶는다(`OrchestratorChildrenSection.tsx`, `SessionMarkerGlyph.tsx`) | #129 Ask 목록(needs_input 보고·채팅 대기 요청을 한곳에) | 결정: 재사용(#129, [ADR 0019](adr/0019-ask-list.md)). Ask 탭 본문이 이 Workers 목록을 `source` prop 하나로 LADO 워커에 써서, 질문이 열린 워커가 Needs you 에 묶인다([upstream-overlap.md](upstream-overlap.md) 4절): 겹쳐 도는 코드는 없고, #129 재계획이 정한다. #129 는 새 패널 대신 이 묶음에 LADO 워커와 대기 이유(계획·통합 승인, `account_limited`, relay 확인)를 더하는 쪽을 먼저 검토한다 |
| #9912 `f974d717c6` | 프로젝트 설정의 Instructions 화면(개발자 모드)과 MCP 도구 `project_instructions_get`·`project_instructions_update`(`PATCH /projects/{id}/instructions`) | #119 저장소 하네스 분리, LADO 규칙 | #138 에서 막았다: LADO 모드 프로젝트에서 에이전트 호출(caller 헤더, 세션·토큰 호출자)이 지시문을 바꾸면 세 라우트(`PATCH /projects/{id}/instructions`, `PUT /projects/{id}/config`, `PUT /projects/{id}`)가 403 `LADO_INSTRUCTIONS_REQUIRE_USER` 로 거절하고, 오케스트레이터 지시문이 upstream 안내보다 앞선다고 적는다(TDD §1.2). 사람(데스크톱·원격 기기)의 변경은 upstream 그대로이고, 그 변경을 LADO 규칙 버전·감사·presence 로 옮기는 일은 #119 몫이다. #119 에서 저장소 하네스 분리가 루트 `CLAUDE.md`·`AGENTS.md` 를 이 지시문(`agentRules`·`orchestratorRules`)의 표지 블록(`<!-- lado:repo-split <분리 id> <경로> begin/end -->`)으로 옮긴다. 쓰기는 HTTP 가 아니라 LADO 내부 경로 `project.Service.SetInstructions` 라 #138 의 403 과 겹치지 않고, upstream 리뷰어는 지시문을 받지 않으므로 LADO 리뷰어 섹션이 블록을 싣는다(HARNESS §9.9, adr/0022) |
| #9816 `51bca68404` | Connectors 탭에서 Claude Code·Codex 의 MCP 서버를 각 CLI(`claude mcp …`, `codex mcp …`)로 보고 더하고 지운다(`/agents/{agent}/mcp-servers`) | #14 로컬 설정 채택, #119 | #140 에서 정리했다([upstream-overlap.md](upstream-overlap.md) 3.1절): 연결(이미 동작). 탭이 더한 서버는 LADO 스캔에 새 로컬 설정(`new_local`)으로 나타나고, 채택해야 LADO 세션에 들어간다. #162 에서 탭(`HarnessConnectorsPanel.tsx` 의 `LadoAdoptedServers`, 로컬 호스트의 Claude·Codex 만)이 채택한 서버를 읽기 전용 묶음(이름·버전·Global 켜짐)으로 보이고, 도구별 안내 한 줄(Claude 는 채택한 서버만, Codex 는 `config.toml` 서버에 채택 서버를 더해 받음)과 로컬 설정을 여는 버튼을 단다. 채택한 원본은 탭 목록에서 빠지므로 이 묶음이 차이를 보인다. 원격 MCP 로그인은 복사하지 않고 원래 로그인 폴더(`mcpOAuth`)를 함께 쓴다: Linux 에서 probe(`ladosetup/mcp_login_probe_test.go`, `AO_LADO_SETUP_PROBE=1`)로 린 홈에 닿음을 확인했고, macOS·Windows·Codex 는 확인하지 못함(3.1절). #119 에서 저장소 `.mcp.json` 서버는 이 에이전트 MCP 가 아니라 AO Connectors 의 프로젝트 커넥터(`ProjectID`)로 옮긴다: 에이전트 MCP 는 사용자 전역 CLI 설정이라 프로젝트 범위가 없다. 커넥터 규칙 검사는 upstream 패키지 안 LADO 파일 `service/connectors/lado_validate.go` 가 맡는다 |
| #9043 `5215016390` | "에이전트끼리 스킬 공유" 설정: 에이전트가 읽지 않는 사용자 스킬을 세션별 폴더로 복사해 붙인다(`session_manager/skill_bridge*.go`) | #14 로컬 설정 채택, #119 | #140 에서 막았다([upstream-overlap.md](upstream-overlap.md) 3.2절): LADO 가 띄운 세션(client request id `lado:`)에서는 설정이 켜져 있어도 스킬을 복사하지 않고 색인 프롬프트도 넣지 않는다(`session_manager/lado_skill_bridge.go`). 사람이 연 세션과 오케스트레이터는 upstream 그대로다. #119 에서 저장소 스킬·에이전트·명령은 스킬 공유가 아니라 LADO 프로젝트 항목(`lado_setup_items.project_id`)으로 옮겨 그 프로젝트 LADO 세션의 Claude Code 홈에만 넣는다: 스킬 공유는 사용자 홈만 읽는 전역 기능이라 프로젝트 범위가 없고, LADO 세션에서는 꺼져 있다 |
| #8701 | 워크스페이스 등록이 비저장소 폴더를 기록하지 않고 복사도 없앴다. 로컬 파일은 `.worktreeinclude`(gitignore 된 일반 파일만, 세션 쪽에서도 무시되는지 다시 봄)로 가져온다 | #22 작업 공간 자산 | #137 에서 풀었다: 등록 행이 없는 워크스페이스는 루트 저장소가 무시하는 최상위 비저장소 폴더를 복사하고 세션 루트에서도 무시되는지 다시 본다. 폴더 복사가 워크트리 생성 안에서 먼저 돌고 `symlinks`(발견에서 빠짐)·`.worktreeinclude`(이미 있는 파일은 건너뜀)가 뒤에 돈다. 기존 워크스페이스는 등록 행만 복사한다 |

### #130 뒤 LADO 게이트 밖 경로 (#138)

- **채팅 턴 설정의 모델 변경**: LADO 실행(계획 워커·정원사 포함)에서 `SetTurnSettings` 와 모델 config option 은 다른 모델을 409 `LADO_EXECUTION_FIXED` 로 거절한다. effort·승인 모드는 지금 규칙대로다(TDD §6.4). 화면이 거절 이유를 보이지 않아 모델 선택이 조용히 되돌아가던 문제는 #155 에서 고쳤다: 거절은 `details.change: "model"` 을 싣고, 화면은 설정 바·작성창 오류 줄에 `lado.error.modelFixed` 를 다음 모델 선택이나 세션 이동까지 보인다(TDD §6.4, §1.2 `useConversation.ts` 줄).
- **세션 포크**: LADO 설정 홈을 거쳐도 원본 기록을 찾는다(회귀 테스트만 더함, 코드 변경 없음). 사본 정리(`forkNativeSessionFile`)는 base 설정 폴더로 찾아 upstream 계정 홈 동작과 같다(범위 밖). LADO 모드 프로젝트의 포크는 `LADO_TASK_REQUIRED` 로 거절된다.
- **지시 MCP·`ao project set-config`**: 에이전트 호출은 LADO 모드에서 `LADO_INSTRUCTIONS_REQUIRE_USER` 로 거절한다. 사람의 변경·감사 기록은 #119 몫이다.
- **루프백으로 사람 이름의 메시지·요청 응답 (#143)**: LADO 모드 프로젝트의 워커에게 사람 메시지(`/send` 의 `userAuthored`, `/conversation/messages`·`steer`·`steer-or-send`·편집·대기열 편집)와 요청 응답(`approvals|inputs/{requestId}/resolve`, 오케스트레이터 MCP `pending_respond`)은 데스크톱 앱 main 이 서명한 `X-LADO-Desktop` 표식이 있을 때만 들어간다. 없으면 403 `LADO_HUMAN_INPUT_REQUIRES_APP` 과 감사 `worker.human_input_refused` 다(TDD §6.3, ADR 0002 개정). 경로가 그 워커를 직접 적은 요청은 플래그 없는 `/send`, relay 표시 이름 주장, coordination 전달 id 흉내도 같은 규칙을 받는다. 남긴 경로: `ao lado relay`(`/api/v1/lado/relays`)·보고 relay·웹훅·데몬 nudge(경로가 워커를 적지 않음), 오케스트레이터 대상·LADO 모드 꺼진 프로젝트·리뷰 대화(`ResolveForOwner`)·사이드 대화. 막지 못한 것: TUI 워커의 `/mux` 키 입력과 `tmux send-keys`, 오케스트레이터 대화에 심은 사람 메시지(relay 근거), 모바일은 LADO 워커에 보내거나 답할 수 없음(후속). #129 Ask API(`/api/v1/lado/asks/answer`)는 `Manager.SendWithOptions`(AuthoredByUser)·`chat.Service.Resolve`·`ResolveInput` 을 요청 ctx 로 불러 추가 코드 없이 같은 규칙을 받는다. Ask 에 워커를 경로에 직접 적는 새 라우트가 생기면 `ladopresence.DirectSession` 의 경로 목록에 더해야 한다. upstream 훅: `httpd/router.go` 미들웨어 한 줄, `service/chat/service.go`(Resolve·ResolveInput)·`history.go`(EditMessage)·`queue.go`(EditQueuedTurn) 맨 앞 한 줄씩, `frontend/src/main.ts` 의 import·설치 호출(TDD §1.2). upstream 이 셸 세션에 `onBeforeSendHeaders` 리스너를 더하면 LADO 서명기를 대신해 사람 입력이 막히므로, 동기화 때 확인한다.

#251(upstream `ba67de7e3d`)에서 새로 생긴 시작·입력·병합 경로를 하나씩 확인했다. 굵은 글씨가 경로이고, 막는 코드를 더한 것은 거절 테스트 이름을 적는다.

- **MCP over HTTP (#12048)**: `/mcp/s/{id}/ao`·`/mcp/side/{hostId}/ao` 의 도구는 stdio 와 같은 `daemonClient` 로 데몬 라우트를 부르고 caller 헤더만 넣으므로 게이트가 그대로 걸린다(코드 변경 없음). `LADO_TASK_REQUIRED`·`LADO_INSTRUCTIONS_REQUIRE_USER`·`LADO_HUMAN_INPUT_REQUIRES_APP` 이 두 경로에서 같은 오류와 caller 로 나온다: `mcpserver/relay_test.go` `TestLadoRefusalsMatchOverHTTPAndStdio`
- **턴 중 모델 바꾸고 이어 가기 (#11994)**: `POST /conversation/switch-and-continue` 는 메시지 게이트(사람 입력 #143 포함)를 먼저 묻고, 같은 에이전트 안에서 바꿀 때는 턴을 멈추기 전에 모델·권한 모드·config option 을 `SetTurnSettings` 와 같은 게이트로 묻는다. 데스크톱 표식이 그 워커를 직접 지목하는 경로에도 넣었다(`ladopresence/desktop.go`): `service/chat/lado_gate_test.go` `TestLadoGateRefusesSwitchAndContinueBeforeTheTurnStops`
- **Codex 목표 (#11232)**: `POST /conversation/goal`(시작)과 `PATCH`(active 로 재개)는 에이전트가 혼자 그 목표로 일하게 하므로 메시지로 보고 게이트를 묻는다. 멈춤·지우기는 묻지 않는다: `TestLadoGateRefusesAGoalBeforeTheAgentWorksOnIt`
- **새 작업 화면의 미리 띄운 에이전트 (#11816)**: `PUT /task-preparations/{id}/agent` 가 보내기 전에 에이전트를 띄우던 것을, 준비의 프로젝트로 스폰 게이트를 물어 LADO 가 거절하면 띄우지 않는다(`session_manager/task_agent.go`). 보내기는 원래 게이트를 지난다: `session_manager/lado_gate_test.go` `TestLadoGateKeepsAPreparedTaskFromStartingItsAgentEarly`
- **데스크톱 종료 뒤 재개 (#10008)**: `resume_after_quit.go` 의 sweep 이 게이트 없는 내부 `resumeAgentWithMode` 를 바로 불러, 실행이 멈춘(`LADO_EXECUTION_FIXED`) LADO 세션도 다시 띄웠다. 재개와 오케스트레이터 재시작 앞에 `authorizeLadoRestore` 를 묻고, 거절이면 표식을 지운다. "이어서" 메시지는 `Send` 게이트를 지난다. `version_refresh.go` 의 같은 내부 호출은 병합 전부터 있던 것이다: `TestLadoGateKeepsTheResumeAfterQuitSweepFromRestartingAStoppedSession`
- **Cloud walled session (#12207)**: `POST /cloud-spawns` 는 `cloudSpawn` → `startSession` → `Manager.Spawn` 이라 스폰 게이트를 지난다(코드 변경 없음)
- **`spawn --host` (#12706)**: 이 데몬은 `--host` 호출을 `caller.RefuseHost` 로 모두 `HOST_NOT_RESOLVED` 거절한다. `cli/cloud_host.go` 는 Cloud 쪽 세션을 만들어 이 기기의 LADO 프로젝트에 닿지 않는다(코드 변경 없음)
- **세션 이동 (#13062·#13103·#12575)**: 기기 이동·Cloud 이동·대기열 이동은 `PrepareTransfer`(`authorizeLadoTransfer`)를 지나고, 받는 쪽은 `ReceiveTransfer` → `Manager.Spawn` 이다. 프로젝트째 이동은 세션마다 같은 경로이고 `POST /projects/{id}/move` 는 관리 라우트다(코드 변경 없음)
- **서비스 키의 subagent (#12438)·임시 브라우저 워커 (#12552)**: 앞의 것은 Cloud 계약만 바꿨고, 뒤의 것은 `POST /sessions` 의 새 필드라 스폰 게이트를 지난다(코드 변경 없음)
- **관리자 병합 (#11950 PR 화면 버튼, #12441 `ao pr merge --admin`)**: `request.Admin` 은 준비 검사와 merge queue 만 건너뛰고 LADO 병합 게이트 두 번(저장된 PR, 호스트에서 다시 읽은 PR)은 그대로 묻는다(코드 변경 없음): `service/pr/lado_merge_gate_test.go` `TestMergeAsksTheGate/an_admin_merge`
- **첨부를 단 `ao send`·`ao spawn` (#13306)**: 파일 명령 미들웨어가 multipart 요청을 같은 라우트(`/sessions`, `/cloud-spawns`, `/send`, `steer-or-send`)의 요청으로 풀어 넘기므로 #143 표식·스폰·Send 게이트가 그대로다. `SendWithDeliveryState` 는 첨부를 놓기 전에 게이트를 묻는다(코드 변경 없음)
- **+ 메뉴의 코딩 에이전트 시작 (#12859)**: `POST /shell-terminals` 의 `agent` 는 사람 셸에 에이전트 명령을 쳐 넣을 뿐이고 세션을 만들지 않으며, 셸에 입력을 넣는 HTTP 경로가 없다. 병합 전 `reopen` 의 `resumeAgent` 와 같은 성격이라 그대로 둔다
- **리뷰한 PR 직접 실행 (#12728)**: 지시문 문구만 바뀐 것이라 게이트와 상관없다. Chat 의 오래된 Claude Code 거절(`minimumClaudeChatVersion` 2.1.327)은 `ChatAgentVersionError` 문구("... is too old for Chat. Update ...")가 LADO 실패 이유로 그대로 남는다

## 격리 절차 기록 (병합 뒤, 통합 20·21단계)

병합 전 절차를 그대로 되풀이했다. 다른 점: `run-after/` 를 스냅숏에서 새로 복사했고, `lab-inner.sh` 는 워크트리만 이 통합 워크트리(`agent-orchestrator-fork-344`)로 바꾼 사본(`tools/lab-inner-344.sh`)을 썼다. Go 는 1.27.4 다. 시작 전 사본에 216 행(is_applied=1)이 있음을 확인했다.

**격리 데몬(병합 빌드)**

- 첫 기동은 upstream 마이그레이션(213~215·시각 번호들)과 `auto_vacuum` 전환 `VACUUM` 때문에 기동 18:41:55.8 → `daemon listening` 18:49:40.9(7분 44초, 14.25 GB DB, 한 번만). 디스크는 DB 크기만큼 더 필요하다. 그 뒤 오케스트레이터 대화의 ACP 시작 줄까지 3.2초.
- 멈춘 뒤:
  - `goose_db_version` 188 → 308행. 216 행이 지워졌고 213~215, `20261020131539535`, `20261028124744441`, `20261128072745042`, `20261208081618535` 가 적용됐다.
  - turn 색인은 `_turn_lineage` 만 있다(`_turn_sequence` 0).
  - `lado_goose_db_version` 23행 그대로. `lado_` 표에 `ao_timestamp_` 트리거 0. `PRAGMA auto_vacuum`=2.
  - `VerifyLadoAuditChain`=0(감사 이벤트 10,824행).
- **lado_ 덤프 차이 42줄 — 모두 (가) 격리·환경·시간 탓, (나) 실제 차이 0.**
  - `lado_audit_events` 2행: 정원사 `garden_requested` → `garden_failed`(spawn_failed). 병합 전과 같은 유형.
  - `lado_orchestrator_notices` 6행: `account_released:*`. 병합 전과 같은 유형.
  - `lado_session_watch` 6행: 스냅숏 뒤 실제 대화 파일이 자라 다시 읽음.
  - `lado_verifications` 4행: 네트워크 없이 재계산. 한 실행은 실제 저장소 origin 이 스냅숏(16:23) 뒤 17:52 에 앞으로 가서 `base_overlap`·`base_advanced` 가 됐다.
  - `lado_execution_reviews` 4행 `cancelled_at`: 시계가 스냅숏보다 2.5시간 뒤라 LADO 의 멈춘 리뷰 라운드 취소(stalledRound)가 돌았다. upstream 리뷰 상태 기계(`IsActive`)와 함께 동작한다.
  - 증거 읽기 경고: 사본에 artifacts 폴더를 복사하지 않았다.
- 기동 로그의 `cleanup: workspace teardown failed` 542줄은 upstream `ReconcileWorkspaceCleanup` 이 끝난 세션 중 폴더가 없는 것의 git 등록을 정리하려 한 것이다. 격리에서는 관리 루트 밖이라 거절됐다. LADO 데이터가 아니다. 실제 데몬은 첫 기동 때 같은 정리를 한 번 한다.
- 대화 API(점검표 42행): 0.079·0.066·0.070초, 응답 2,479,396바이트, `statusReadiness`=ready.

**격리 앱(병합 빌드)**

- 기동: forge 시작 19:00:04.18 → listening 19:00:08.72(4.5초), ACP 시작 줄 19:00:11.86(7.7초).
- 첫 실행에 upstream 안내 창("이제 프로젝트를 클릭하면 오케스트레이터가 열립니다")이 뜬다. `계속 보드 열기` 로 닫았다.
- 화면 순서와 캡처(`captures/after/`): 4 → 28 → 13 → 16 → 18(일반·LADO 일반·규칙·로컬 설정·실행·채팅 기록) → 10(계획 보기, 승인 확인 창). 모두 병합 전과 같은 항목이 보인다. 10행은 처음에 `ORIGIN_FORBIDDEN` 이었고 "통합 검수" 5번으로 고친 뒤 확인 창이 떴다. 승인하지 않고 앱을 멈췄다.
- 앱 실행 뒤 덤프 차이는 데몬 단독과 같은 유형이다(검증 재계산만 값이 다름).
- upstream 의 `session_artifacts` 채우기 마이그레이션(`20261109094334974`) 때문에 Artifacts 화면에 `lado/` 아래 파일 638개가 보인다. 표시만의 문제이고 LADO 데이터는 그대로다.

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
- 병합 뒤 측정은 `run-after/` 를 새로 만들어 스냅숏을 복사해 썼다.
- **통합이 PR(#131)을 연 뒤 `snapshot/`·`run-before/`·`run-after/`(실제 데이터 사본)를 지웠다.** 남은 것은 `captures/`(병합 전후 캡처, 실제 데이터가 보여 저장소·PR 에 올리지 않음)와 `tools/` 다. 격리 실행이 실제 `/tmp` 에 남긴 `ao-brd-*` 링크도 지웠다.

### 도구 (커밋하지 않는 임시 코드의 원문)

<details>
<summary><code>lab-inner.sh</code>(#214 판. <code>LAB_BIN</code> 으로 다른 데몬 바이너리를 줄 수 있다)</summary>

```bash
#!/bin/bash
# Isolated lab (#214). usage: unshare -rmnp --fork --mount-proc lab-inner.sh <R> daemon|app|check <repo>
set -e
R="$1"; MODE="$2"; REPO="$3"
LAB=/var/tmp/ao-sync-lab
REALHOME=$HOME
WT=$REALHOME/.ao/data/worktrees/agent-orchestrator-fork/<이 세션>
ip link set lo up
mount --bind $REALHOME/.ao $REALHOME/.ao && mount -o remount,bind,ro $REALHOME/.ao
mount --bind $REALHOME/project $REALHOME/project && mount -o remount,bind,ro $REALHOME/project
mount --bind $WT $WT && mount -o remount,bind,rw $WT
mount -t tmpfs tmpfs /tmp/tmux-1000
# Unix sockets are not covered by the network namespace: hide Docker and the session bus.
for s in /run/docker.sock /run/user/1000/bus; do [ -e $s ] && mount --bind /dev/null $s; done
umask 077
{
  echo "== isolation check $(date '+%F %T %Z') mode=$MODE run=$R"
  echo "lab mode: $(stat -c '%a %n' $LAB) / $(stat -c '%a %n' $R)"
  echo "devices: $(ip -o link | awk -F': ' '{print $2}' | tr '\n' ' ')"
  for u in https://api.github.com https://1.1.1.1 https://gitlab.com; do
    rc=0; curl -sS -m 5 -o /dev/null $u 2>&1 || rc=$?; echo "connect $u -> curl exit $rc"
    [ $rc -ne 0 ] || { echo "ISOLATION FAILED: $u reachable"; exit 7; }
  done
  touch $REALHOME/.ao/.lab-probe 2>&1 && { echo "ISOLATION FAILED: ~/.ao writable"; exit 7; } || echo "~/.ao is read-only"
  [ "$(stat -c %a $LAB)" = 700 ] && [ "$(stat -c %a $R)" = 700 ] || { echo "ISOLATION FAILED: mode"; exit 7; }
  [ "$(ip -o link | awk -F': ' '{print $2}' | tr -d '\n')" = lo ] || { echo "ISOLATION FAILED: devices"; exit 7; }
  echo "isolation ok"
} >> $R/logs/isolation.log 2>&1
[ "$MODE" = check ] && exit 0
echo $$ > $R/lab.pid
exec env -i LD_PRELOAD=/var/tmp/ao-sync-lab/tools/noinotify.so ${AO_ALLOWED_ORIGINS:+AO_ALLOWED_ORIGINS=$AO_ALLOWED_ORIGINS} ${LAB_BIN:+LAB_BIN=$LAB_BIN} HOME=$R/home AO_DATA_DIR=$R/data AO_RUN_FILE=$R/running.json TMUX_TMPDIR=$R/tmux \
  AO_DEV_ELECTRON_DIR=$R/electron AO_PORT=3312 DISPLAY=:0 XAUTHORITY=/run/user/1000/gdm/Xauthority \
  PATH=$REALHOME/.nvm/versions/node/v24.21.0/bin:$REALHOME/.ao/desktop/toolchain/go/bin:$REALHOME/.local/bin:/usr/bin:/bin \
  TZ=Asia/Seoul LANG=ko_KR.UTF-8 TMPDIR=$R/tmp \
  bash -c '
    cd '"$REPO"'/frontend
    if [ "'"$MODE"'" = daemon ]; then
      exec ${LAB_BIN:-./daemon/ao} daemon > '"$R"'/logs/daemon.log 2>&1
    else
      exec npx electron-forge start -- --no-sandbox --remote-debugging-port=9333 > '"$R"'/logs/forge.log 2>&1
    fi'
```

</details>

<details>
<summary><code>noinotify.c</code>(<code>gcc -shared -fPIC -o noinotify.so noinotify.c</code>)</summary>

```c
#define _GNU_SOURCE
#include <sys/eventfd.h>
#include <sys/inotify.h>
#include <stdatomic.h>
#include <stdint.h>
static atomic_int wd = 1;
int inotify_init1(int flags){ int f=0; if(flags&IN_NONBLOCK) f|=EFD_NONBLOCK; if(flags&IN_CLOEXEC) f|=EFD_CLOEXEC; return eventfd(0,f); }
int inotify_init(void){ return eventfd(0,0); }
int inotify_add_watch(int fd,const char*p,uint32_t m){ return atomic_fetch_add(&wd,1); }
int inotify_rm_watch(int fd,int w){ return 0; }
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
