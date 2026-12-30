# 2026-12-30 LADO 역할 지시문 대조·기능 현황·실패 사례 규칙 초안 — 통합 (#278)

- 이슈: [#278](https://github.com/LJY981008/agent-orchestrator-fork/issues/278)
- 계획: 리비전 3(`lado-plan-5179633f`). 파트 일곱(instructions, features, waiting-notices, case-store, case-run, issue-drafts, screen)을 통합 브랜치에 합친 뒤 17~19단계를 통합 워커가 했다.
- 결정 기록: [adr/0020](../LJY-PRD/adr/0020-rule-change-proposals.md)(실패 사례·수단·이슈 초안·교정 근거), [adr/0027](../LJY-PRD/adr/0027-skill-use-and-upkeep.md)(보관 위치 한 문장, 역할 대조). 설계: TDD §1.2·§5.1·§5.12·§13, HARNESS §8·§9.4·§12.

## 무엇이 바뀌었나

- 모든 역할의 지시문이 `domain.LadoRecordPlaces()` 한 문장으로 보관 위치(스킬, 지식 노트, `/clear` 메모)를 받는다. 이슈 쓰기 거절은 `domain.LadoIssueWriteAlternative()` 로 대신할 일을 알린다.
- `ao lado features` 와 `GET /api/v1/lado/projects/{projectId}/features` 가 LADO 기능 열네 개의 켜짐·대기·재료를 센다. 오케스트레이터는 주 1회 대기 알림과, 꺼진 기능의 재료가 5·10·20… 에 닿을 때 알림을 받는다.
- 규칙 초안은 실패 사례(누가, 무엇을 요청받고, 무엇을 했고, 무엇이 맞았나)와 가장 강한 수단을 고른다. 워커 지시가 아니면 이슈 초안이 되고, 승인하면 이슈 하나를 만들고 계획을 한 번 요청한다. 개발자가 대화에 쓴 교정을 가린 뒤 근거로 읽는다. 비평은 넷, 호출은 실행당 최대 다섯이다.

## 통합 검수

파트를 합친 뒤 서로, 그리고 계획 전체와 맞춰 봤다. 본 것: 같은 일을 두 번 한 곳, 이름·경로·화면 위치 어긋남, 배선이 빠져 조용히 꺼지는 곳, 낡은 주석, 계획 밖 경로.

| # | 어긋남 | 어느 파트 사이 | 고친 것 | 커밋 |
|---|---|---|---|---|
| 1 | 대기 알림과 기능 현황이 규칙 초안 설정을 "Project settings › LADO" 로 가리켰다. 실제로는 Settings › Rules › Rule proposal runs 에 있다(스킬 제안과 자가 개선만 프로젝트 설정) | waiting-notices·features ↔ screen | `ladonotify/waiting_text.go` 와 `ladofeatures` 의 설정 위치 문자열 | `e9ca757f80` |
| 2 | `ladoproposal/service.go`·`domain/lado_rule_proposal.go` 주석이 비평 셋이라고 했다 | case-run ↔ case-store | 비평 넷(`strongest` 포함)으로 | `e9ca757f80` |
| 3 | `PromptSource` 를 두 번 만드는데(`wireLadoGate`, `wireLadoSetup`) 뒤의 것에 `Automations` 가 없어, 워커 권한 자동화가 읽기 전용 절을 받았다(#164 이후의 기존 빈틈) | instructions ↔ 공유 배선 | `ladoSetupDeps.automations` 와 daemon.go 의 `automations: ladoGate`, `TestLadoSetupWiringGivesAWorkerAutomationItsSection` | `f47ab65dea` |
| 4 | 기능 현황 서비스와 알림의 `Waiting` 이 데몬에 이어지지 않았다. 알림 루프가 `wireLadoWork` 안에서 시작하는데 `ladoAsk` 는 그 뒤에 만들어졌다 | features ↔ waiting-notices | `wireLadoAsk` 를 `wireLadoWork` 앞으로 옮기고 `wireLadoFeatures`, `ladoWorkDeps.features`, `ladoFeatureWaiting` 어댑터, `APIDeps.LadoFeatures` | `f47ab65dea` |
| 5 | 지시문과 `using-ao` 안내가 이름 붙인 `ao lado …` 명령이 실제 명령 트리에 있는지 본 검사가 없었다 | instructions ↔ features(CLI) | `cli/lado_instructions_test.go` `TestLadoInstructionsNameRealCommands`(없는 명령을 넣으면 실패함을 확인) | `a27c8eb548` |
| 6 | `ladologwatch/service_test.go` 의 `var _ controllers.LadoLogWatchService` 가 import cycle 을 만들었다. 같은 단언이 `daemon/lado_log_watch_wiring.go` 에 있다 | case-run ↔ 기존 | 단언 한 줄을 지움. 계획의 affected_paths 밖 경로 | `9f6e6fea97` |
| 7 | 생성 파일(`openapi.yaml`, `schema.ts`, sqlc `gen/`)이 파트마다 낡은 base 위에서 만들어졌다 | 모든 파트 | 최신 base 를 병합한 뒤 `npm run sqlc`, `npm run api` 로 한 번에 다시 만듦 | 생성 파일 커밋 |
| 8 | 비평 `checkable` 렌즈의 화면 이름이 옛 질문("diff 로 지켰는지 알 수 있나")이었다. 이 렌즈는 이제 검사가 읽는 것만으로 막을 예와 통과할 예를 가르는지 묻는다. 격리 화면에서 stop_check 카드의 비평을 보고 찾았다 | case-run ↔ screen | 열 개 언어의 `lado.ruleProposals.lens.checkable` 값과 그 값을 쓰는 컴포넌트 테스트 한 줄 | `bcaf942565` |

### #285 함께 고침

개발자 지시로 [#285](https://github.com/LJY981008/agent-orchestrator-fork/issues/285)를 이 PR 에서 고쳤다. 주 1회 대기 알림의 주(`waitingKey`)를 UTC 가 아니라 데몬이 도는 PC 의 시간대로 나눈다(`ladonotify.Deps.Local`, 없으면 `time.Local`, `ladowatch` 와 같은 방식). 서울이면 월요일 0시에 새 주가 시작한다. 알림에 저장하는 시각은 그대로 UTC 이고, 재료 알림·주 1회·1시간 간격은 그대로다. `TestWaitingWeekFollowsThePCTimeZone` 이 서울 시간대를 주입해 일요일 23:59 와 월요일 0:00 이 다른 주인지, 해가 바뀌는 주(2026-W53 → 2027-W01)도 맞는지, 저장 시각이 UTC 인지 본다. 고치기 전 코드로 돌리면 실패한다.

같은 일을 두 번 한 곳은 없었다. 지시문의 바이트 상한(`plan_text_size_test.go`)은 파트 instructions 가 잰 값 그대로 통과한다.

## 확인

`.claude/skills/verify/SKILL.md` 절차로 격리 데이터(`/tmp/aov.*`, 실제 `~/.ao` 아님)에서 이 브랜치의 데몬과 dev-web 을 띄워 봤다.

- **API.** `GET /api/v1/lado/projects/ao-demo/features` 는 LADO 모드가 꺼졌을 때 `features: []`, 켠 뒤 기능 열넷을 돌려준다. 없는 프로젝트는 404 `PROJECT_NOT_FOUND`. 실패 사례를 넣은 뒤 꺼진 `rule_proposals` 의 `material` 이 6(리뷰 코멘트 여섯)이 됐다.
- **CLI.** 격리 데몬에 `ao lado features --project ao-demo` 가 표를 내고, 없는 프로젝트는 exit 1 과 `PROJECT_NOT_FOUND`.
- **지어낸 사례 네 개로 손 실행.** 커밋하지 않은 임시 시드 테스트로 넣었다(실행 뒤 지움). 리뷰 코멘트는 사례마다 두 작업의 PR 에, "영어로 답함" 은 두 작업 대화의 개발자 교정으로. 실제 Claude(설치된 앱의 ACP 런타임을 `AO_ACP_RUNTIME_DIR` 로 가리킴)로 돌렸다. 모델 결과라 통과 조건은 아니다.

| 사례 | 결과 | 고른 수단 | 뺀 더 강한 수단과 이유 |
|---|---|---|---|
| 마이그레이션 번호 충돌 | 이슈 초안, 비평 넷 모두 hold | `workflow_check`(PR 이 더한 번호를 최신 base 의 목록과 비교) | `tool_gate`: push 명령에 번호가 안 보이고 push 뒤의 병합도 못 본다. `stop_check`: 답변 글만 본다 |
| 비밀값 커밋 | 이슈 초안, 비평 넷 모두 hold | `workflow_check`(PR 모든 커밋의 추가 줄에서 토큰 형식·비밀 이름에 넣은 리터럴) | `tool_gate`: 파일 내용이 명령에 없다. `stop_check`: 커밋된 파일을 못 본다 |
| 영어로 답함 | 이슈 초안, 비평 넷 모두 hold, 관련 규칙 `git.commit.message.korean` | `stop_check`(코드·경로·로그를 뺀 설명 문장의 한글 비율) | `tool_gate`: 훅은 도구 호출 전에만 돌고 답변 내용을 못 본다 |
| 취향 차이(이름 `items`) | 초안 없음 | — | 첫 실행은 후보 상한 3 에 걸려 셋만 냈다. 상한을 5 로 올려 다시 돌리자 남은 두 신호만 읽고 `{"candidates":[]}` 로 답했다(호출 1). 거절 이유는 답 형식에 자리가 없어 남지 않는다 |

  첫 시도는 격리 데이터에 ACP 런타임이 없어 `failed`(호출 1, 오류를 실행 기록에 남김)였다.
- **화면.** Settings › Rules 의 규칙 초안 카드를 같은 데이터로 main 의 화면 파일과 이 브랜치의 것으로 찍었다. main 은 이슈 초안을 "New rule · An instruction to workers" 와 Approve 로 보이고, 대화 교정을 "Verification failed" 로, `strongest` 비평을 이름 없이 보인다. 이 브랜치는 "Issue · Check before an answer ends · Worker", 실패 사례, 바꿀 것, 검사가 보는 것(막을 예·통과할 예), 뺀 수단, "Your chat message" 근거, 비평 넷과 "File issue" 대화창을 보인다. 이 확인에서 렌즈 이름 어긋남(검수 8행)을 찾았다.
- **승인.** "File issue" 는 누르지 않았다. 빈 제목으로 보낸 approve 요청은 설계대로 초안 제목을 쓰고 자리표시자 저장소 `example/ao-demo` 에 이슈를 만들려다 GitHub 404 로 409 `LADO_ISSUE_NOT_CREATED` 를 받았고, 초안은 `pending` 으로 남았다. 아무것도 만들어지지 않았다.
- 콘솔 오류는 mock 데이터의 `docs-site` 404, 막힌 클라우드 API, 클라우드 로그인 없는 `cloud-billing` 쿼리뿐이다.

### 전체 검사

`umask 022`, `env -i HOME PATH LC_ALL=C.UTF-8 TZ=UTC TMPDIR=<755 폴더>` 로 돌렸다(기계의 umask 0002·워커 셸 env 탓 실패를 피하는 기존 방법).

- `npm run lint` 의 `go test ./...`: 356개 패키지 ok. 실패는 `internal/agentlaunch` `TestLoginShellEnvKeepsThePinFirst` 와 `pkg/agentcreds` 두 건뿐이고, `origin/main` 의 임시 워크트리에서도 같게 실패한다(이 브랜치와 무관). 그래서 lint 스크립트가 건너뛴 golangci-lint v2.14.0 을 따로 돌려 `0 issues`.
- 계획의 test_commands 1~3 의 패키지(domain, ladotask, ladoqueue, cli, ladofeatures, ladonotify, ladoproposal, storage/sqlite/..., httpd/..., daemon)는 위 실행에서 모두 ok.
- 프런트엔드 `npm run typecheck` 통과, `npm test` 1381 파일·26630 테스트 통과(6 skip), `npm run lint:design` 통과.
- `npm run sqlc`, `npm run api` 를 다시 돌려도 차이 없음. `node scripts/check-doc-links.mjs` 통과. `node scripts/lado-upstream-sync-check.mjs --pr 288` 통과.
