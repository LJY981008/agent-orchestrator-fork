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

같은 일을 두 번 한 곳은 없었다. 지시문의 바이트 상한(`plan_text_size_test.go`)은 파트 instructions 가 잰 값 그대로 통과한다.

## 확인

(19단계 결과를 여기에 적는다)
