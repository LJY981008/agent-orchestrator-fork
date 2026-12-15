# 2026-12-15 반복된 리뷰 지적·검증 실패에서 규칙 초안을 만든다 (#125, HAR-006)

- 이슈: [#125](https://github.com/LJY981008/agent-orchestrator-fork/issues/125)
- 계획: 리비전 2(upstream 동기화 #130 뒤 다시 확인한 판). 결정은 [adr/0020](../LJY-PRD/adr/0020-rule-change-proposals.md), 설계는 [TDD §5.12](../LJY-PRD/TDD.md), 쓰기 계약은 HARNESS §8 의 3번.
- 실행: LADO 가 파트 6개를 따로 워커로 돌리고(store·foundation 동시 → service-run·api → service-decide·frontend) 통합 브랜치 `lado/4ac83deb/b1047123/integration` 에 병합했다. 통합 워커가 파트 사이 검수, 문서(10단계), 데몬 배선·E2E(11단계), 전체 검사·PR(12단계)을 맡았다.

## 파트별 결과

| 파트 | 단계 | 커밋 | 내용 |
| --- | --- | --- | --- |
| store | 1–2 | `b22e7e86f2` | domain 계약 전부(제안·근거·반박·실행·설정·보기, 신호 키·해시, `ValidateLadoRuleCandidate`·`LadoRuleSignalsRepeat`, 오류·감사 상수), LADO 마이그레이션 0030, 쿼리, store(설정·제안 CAS·실행·hits·재료 읽기) |
| foundation | 3 | `d0b2e4936f` | `RunLadoBackgroundTask`(합성 id `lado-rules-<uuid>`)와 `chat_spawn.go` 사용량 건너뛰기 훅, `ladotask.StageAgent`, ladopolicy `CreateInput.RuleID`·`ProposalID`·`UpdateInput.ProposalID`·`LastProposalID` |
| service-run | 4 | `bb3d9ce01c` | `service/ladoproposal` 의 인터페이스·수집·프롬프트·실행(고정 순서, 초안 1 + 반박 3) |
| api | 6–7 | `0de014aaa8` | 라우트 7개, DTO, specgen operation |
| service-decide | 5 | `042401ebbe` | 승인·거절(뮤텍스, RuleID 멱등, retire stale·재시도 approved), 정리 후보, 보기(두 범위 영향), 루프·설정·지금 실행 |
| frontend | 8–9 | `ca7f88cdf4` | 설정 → 규칙 맨 위 카드 둘(제안 목록·승인·거절, 실행 설정·지금 실행·최근 실행), 오류 문구, 10개 locale |

## 통합 검수

파트들을 서로, 그리고 계획 전체와 맞춰 봤다. 데몬 배선 파일의 `var _` 단언으로 `*sqlite.Store` → `ladoproposal.Store`, `*ladopolicy.Service` → `Rules`, `*sessionmanager.Manager` → `Runner`, `*ladotask.Service` → `StageAgents`, `*ladoproposal.Service` → `controllers.LadoRuleProposalService` 가 모두 맞는 것을 확인했다. 실행 이유·거른 이유 문자열(domain 상수 ↔ DTO 설명 ↔ 화면 키), 오류 코드 6개(domain ↔ 컨트롤러 ↔ `lado-errors.ts`), 보기 필드(`impactProject`·`impactGlobal`·`target*` ↔ DTO ↔ `schema.ts` ↔ 화면)도 맞았다. 생성물을 만든 상태에서 `npm run frontend:typecheck` 가 통과했다.

같은 일을 두 번 한 것처럼 보였지만 그대로 둔 것:

- `RunOnce`(service-run)와 `begin`·`finish`(service-decide)는 둘 다 실행을 시작하지만, `begin` 이 `startRun`·`executeRun` 을 다시 쓰는 층이다. `RunOnce` 는 상한·진행 중 실행 확인이 없는 테스트·E2E 용 입구로 남는다.
- `enabledAt` 은 서비스(`SetSettings`)가 정하고 store 는 빈 값일 때 저장된 값을 지킨다. 같은 결과를 내는 두 겹이다.

고친 것:

1. **계획 밖 경로 변경**(foundation). `ladopolicy.Store` 에 더한 `LatestLadoAuditEvent` 가 affected_paths 밖의 `store/lado_audit_store.go` 에 있었고 `fmt.Errorf` 를 썼다. affected_paths 안의 `store/lado_rule_proposal_store.go` 로 옮기고 `internal/errors` 로 바꿨다. store 테스트 `TestLatestLadoAuditEventRuleProposal` 을 더했다.
2. **계획 밖 경로 변경**(store). 예약 번호 빈칸(0029) 때문에 `lado_migrate_test.go` 의 `TestReopenLeavesLadoTrackUnchanged` 를 파일 수로 세게 바꿨는데, main 에 #107 의 0029 가 들어와 빈칸이 없어졌다. 되돌렸고 원래 테스트가 통과한다.
3. **upstream 훅 표시**(foundation). `chat_spawn.go` 의 조건 한 줄에 `LADO fork:` 주석이 없었다. 다음 동기화에서 찾을 수 있게 더하고 TDD §1.2 에 적었다.
4. **번호**. 계획의 마이그레이션 0023·ADR 0016 은 main 에서 이미 쓰였다. LADO 가 예약한 마이그레이션 0030 을 쓰고, ADR 은 main 의 다음 번호 0020 으로 했다.

## 데몬 배선과 E2E (11단계)

- `daemon/lado_rule_proposal_wiring.go`: `wireLadoRuleProposals` 가 sqlite store·ladopolicy·세션 관리자(`Runner` 단언, 실패하면 경고 뒤 늘 실패하는 Runner)·ladotask·지식 pitfall 제목(`ladoknowledge.Index` 의 kind pitfall)·`ladolanguage.File.ResponseLanguage` 로 서비스를 만든다. `daemon.go` 는 `wireLadoStageAgents` 뒤에서 만들고, 채팅 보관 기간 뒤에서 `Start`, 그 `Wait` 뒤에서 `Wait`, `APIDeps` 에 넣는다.
- `TestLadoRuleProposalWiredEndToEnd`: 실제 sqlite store 와 API 로, upstream `UpsertPRReviewComment` 로 넣은 코멘트(GitHub node id 모양에서 답글 id 가 문자열로 앞서는 워커 답글, 봇 코멘트, 공급자 작성 시각)로 (a) 서로 다른 작업 두 PR → 제안 1건·호출 4번, (b) 한 PR → 0건·호출 0, (c) 같은 작업 두 PR(다중 저장소) → 0건·호출 0, (d) refute 로 끝난 판정 뒤 같은 코멘트 재관측 → 예약 실행 `no_new_signals`·호출 0, (e) 승인 → `GET /api/v1/lado/rules` 에 `lado-rule-from-<id>` 가 고친 이름으로 생기고 재결정은 409.

## 검사

(12단계 결과는 PR 본문에 적는다.)

## 남은 것

- 실제 앱에서 화면을 띄워 확인하지 않았다(데몬 배선 뒤 컴포넌트 테스트와 E2E 로 확인).
- 후속: revert·검증 이력(#126), 통합 전 개발자 수정, 역방향 리뷰 재실행, validator 규칙 제안, 프로젝트별 설정·CLI, 새 제안 알림(#140), PR 최상위 대화 코멘트, 봇 코멘트 재료.
