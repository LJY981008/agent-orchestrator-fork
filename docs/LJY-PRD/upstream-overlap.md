# upstream 과 겹치는 LADO 기능 (#140, #214, #251)

둘째 동기화(#214)에서 정한 것은 [5절](#5-둘째-동기화-214--95c23fa-까지)에, 셋째 동기화(#251)에서 정한 것은 [6절](#6-셋째-동기화-251--ba67de7-까지)에 있다. 아래 1~4절은 #140 의 조사이고, 3.3절(커넥터 중계와 슬랙)만 #253 에서 더했다.

첫 upstream 동기화(#130, [upstream-sync.md](upstream-sync.md))로 들어온 upstream 기능 가운데 LADO 기능과 역할이 겹치는 네 쌍을 실제 코드(main `d7c39fe228`)로 조사했다. 이 문서는 쌍마다 다음을 적는다.

- upstream 동작과 LADO 동작
- 조사 결과(충돌·중복·빈틈과 근거 `file:line`)
- 결정(유지·대체·연결)과 이유
- 고친 것과 테스트 이름
- 후속

경로는 따로 적지 않으면 `backend/internal/` 아래다. 줄 번호는 #140 PR 의 통합 브랜치 기준이다.

## 1. 사용 한도 — upstream 계정 이동·전환·자동 재개(#9053·#9130·#9387·#9804·#9403·#9027·#8137) ↔ LADO 계정 한도(#92)

### 1.1 계정 이동(#9053·#9130, 설정 accountHandoff)

**upstream 동작.**

- 설정이 켜져 있으면 데몬의 1초 루프(`daemon/daemon.go:1922`)가 `service/chat/account_handoff.go:95` `HandoffUsageLimitedTurns` 를 부른다. 이 함수는 모든 채팅 세션(LADO 워커 포함)의 한도 턴을 잡는다.
- `session_manager/agent_account.go:28` `StartAccountTransition` 으로 같은 하네스·모델의 다른 등록 계정으로 옮긴다. 등록 계정이 없는 기기 로그인 세션은 옮기지 않는다.
- 이동이 completed 되면 곧바로 재시도 턴을 만든다. 재시도 턴의 `RetryOfTurnID` 가 원래 실패 턴을 가리킨다.
- LADO 게이트는 이 이동을 일부러 통과시킨다(`session_manager/lado_gate.go:178-185`). 승인된 하네스·모델이 그대로이기 때문이다.

**LADO 동작(고치기 전).** 감시(`service/ladowatch`)는 1분 틱에 세션의 "최신 턴"이 한도 실패일 때만 한도를 기록했다. 키는 그 시점의 세션 계정이었다.

**조사 결과 — 충돌.**

- (a) 흔한 경우: 틱 전에 재시도 턴이 생겨 계정 A 의 한도가 아예 기록되지 않는다. 그러면 LADO 는 A 로 새 워커를 띄우고, 그 워커가 다시 한도에 걸린다.
- (b) 드문 경우: 이동 completed 와 재시도 생성 사이 1~2초 틈에 틱이 오면, 이동한 계정 B 에 한도가 잘못 기록된다.

**결정: 연결.** LADO 워커에도 upstream 이동을 쓰고, LADO 기록이 이동을 따라가게 고친다.

**이유.** 이동은 승인된 하네스·모델을 바꾸지 않으므로 게이트 통과가 맞다. 남은 문제는 "어느 계정이 한도인가"의 기록뿐이고, 그것은 LADO 쪽에서 고칠 수 있다.

**고친 것** (`service/ladowatch/moves.go`, `watch.go`, `service.go`, `daemon/lado_watch_wiring.go`):

- 선택 의존성 `Deps.Moves`(`GetLatestSessionInterfaceTransition`, nil 이면 옛 동작)와 `Conversations.TurnByID` 를 더했다. 데몬은 둘 다 store 를 넣고 컴파일 단언을 둔다.
- 흔한 경우(`watchMovedLimit`):
  - 조건: 최신 턴이 재시도 턴이고, 원래 턴이 failed 이며 한도 메시지를 읽는다. 원래 턴의 끝(seen)이 watch 행 `LimitSeenAt` 보다 1초 넘게 뒤다(아직 기록 안 함). 최신 전환이 seen 뒤에 completed 된 계정 이동이다.
  - 동작(`recordMovedLimit`): 이동 전 계정(`SourceAccountID`) 키로 계정 한도 행과 알림을 쓴다. 감사 `lado.limit_detected` 에 `movedFrom`·`movedTo` 를 남긴다.
  - watch 행은 `LimitSeenAt` 만 바꾼다. 세션은 이미 새 계정에서 돌므로 limited 로 두지 않고, 세션 알림·재개도 없다. 다음 틱에 같은 턴을 다시 기록하지 않는다.
- 1~2초 틈 경우(`recordLimit`): seen 뒤에 completed 된 계정 이동이 있으면 `SourceAccountID` 로 귀속한다. 이때는 최신 턴이 아직 실패 턴이라 보통 멈춤처럼 기록된다. watch 행이 limited 가 되고 `Stops` 가 하나 늘며 limited 알림이 한 번 간다(위 흔한 경우의 "limited·세션 알림·재개 없음"과 다르다). 재개는 일어나지 않는다. 몇 초 뒤 재시도 턴이 돌면 쉬는 중이 아니고, 재시도가 끝나면 `limitLifted` 가 limited 를 푼다.
- 재시도도 B 에서 한도로 실패한 경우(upstream 은 `account_handoff.go:279-280` `stayOnAccount` 로 B 에 남는다): `watchLimit` 이 재시도 턴이면 한도 분기보다 먼저 `watchMovedLimit` 를 불러 A 를 기록한다. 그 뒤 재시도 자신의 멈춤이 지금처럼 B 에 기록되고 세션은 limited 가 된다(PR #163 리뷰에서 찾음).
- 이동 없는 재시도(upstream 자동 재개)는 새 한도를 만들지 않는다. 전환을 읽지 못하면 경고 로그를 남기고 옛 동작으로 둔다.
- B 에서 재시도가 completed 되면 지금처럼 현재 키(B)만 `turn_completed` 로 푼다. A 는 리셋·계정 바뀜·수동 해제까지 남는다.

**테스트** (`service/ladowatch`):

- `TestLimitBeforeAnAccountMoveIsRecordedOnTheOldAccountOnceTheRetryRuns`
- `TestLimitAfterAnAccountMoveIsRecordedOnTheAccountThatHitIt`
- `TestLimitBeforeAnAccountMoveIsRecordedWhenTheRetryHitsALimitToo`
- `TestLimitAfterAnEarlierAccountMoveStaysOnTheCurrentAccount`
- `TestARetryWithoutAnAccountMoveRecordsNoNewLimit`

**한계.** 재시도 뒤 틱 전(1분 안)에 사람이 새 메시지를 보내 최신 턴이 바뀌면 이 귀속을 놓친다. 그때 A 는 다음에 A 에서 한도에 걸린 세션이 기록한다.

### 1.2 에이전트·모델 전환(#9387·#9804·#9403)

**upstream 동작.**

- 채팅의 다른 에이전트·모델 전환(#9387·#9804)이 있다.
- 다른 모델·effort 로 복원하는 `RestoreWithSettings`(#9403, `session_manager/manager.go:3888`)가 있다.

**LADO 동작.**

- 채팅 전환은 `service/chat/provider_switch.go` 에서 막는다(`LADO_EXECUTION_FIXED`).
- TUI·cold 전환은 `authorizeLadoProviderSwitch`(`session_manager/lado_gate.go:186`)에서 막는다.

**조사 결과 — 빈틈.** `RestoreWithSettings` 는 다른 모델로 복원할 때도 `AuthorizeRestore` 만 물었다. `service/ladogate/gate.go:324` 는 시간 초과·취소만 막으므로, 승인된 모델이 복원으로 바뀔 수 있었다.

**결정: 유지(LADO 게이트가 우선).**

**이유.** 승인된 모델은 계획 승인의 일부다. 복원으로 모델을 바꾸는 것도 전환과 같은 실행 변경이다.

**고친 것.**

- `session_manager/lado_gate.go` 에 `authorizeLadoRestoreModel` 을 더했다. 모델이 비지 않고 저장된 모델과 대소문자 무시로 다르면 `authorizeLadoExecutionChange` 를 묻는다. effort 만 바뀌는 복원은 전환 규칙처럼 묻지 않는다.
- `manager.go:3932` 에 한 줄 훅을 넣었다. 자리는 `resolveRestoreSettings` 직후, 아무것도 쓰기 전이다. 거절되면 세션은 terminated 이고 저장된 모델이 그대로 남는다.

**테스트.** `TestRestoreOnAnotherModelAsksTheLadoGate`(`session_manager/lado_gate_test.go`). 기존 `TestRestoreAsksTheLadoGate` 도 그대로 통과한다.

### 1.3 자동 재개(#9027·#8137)

**upstream 동작.**

- 무장된 한도 턴을 리셋 시각에 다시 보낸다. 리셋이 이르면 당긴다.
- 계정 이동이 실패하거나 여유 계정이 없으면 `armUsageLimitFallback`(`service/chat/account_handoff.go:489`)이 LADO 워커 턴도 무장한다.

**LADO 동작.** `resumeIfDue`(`service/ladowatch/watch.go`)는 다음 조건에서만 이어 가기 메시지를 보낸다: 리셋+5분 뒤이고, 워커가 쉬는 중이며, 최신 턴이 한도 실패다.

**조사 결과 — 중복 없음.**

- upstream 재시도 턴이 돌면 LADO 는 쉬는 중이 아니다.
- 그 턴이 끝나면 `limitLifted` 가 한도 상태를 지운다.
- LADO 메시지가 먼저 가면 upstream 은 "superseded" 로 재시도를 거절한다(`service/chat/usage_limit.go:299`).

**결정: 둘 다 유지.** upstream 이 먼저 재개하고, LADO 는 무장되지 않은 턴의 안전망이다.

**이유.** 두 길은 같은 턴을 두 번 보내지 않는다. 그리고 LADO 재개는 upstream 이 무장하지 않은 한도 턴도 덮는다.

**맞춘 것.** LADO 가 리셋 시각을 메시지에서 읽지 못해 추정할 때(`Guessed`)는 upstream 이 턴에 남긴 `turn.UsageLimit.ResetsAt` 를 쓴다. 둘 다 포인터라 nil 을 확인하고, 값이 seen 뒤일 때만 쓴다(`service/ladowatch/moves.go` `readLimit`).

**테스트.**

- `TestUpstreamRetryAfterTheLimitLiftsWithoutALadoResume`
- `TestGuessedResetTakesTheTurnsUsageLimitReset`
- `TestGuessedResetWithoutAUsageLimitStaysGuessed`

**후속.** [#161](https://github.com/LJY981008/agent-orchestrator-fork/issues/161) — 반영함(1.4 절).

### 1.4 새 워커·계획 워커의 시작 계정(#161)

**고치기 전.** `ladowatch.LaunchAccountLimit` 은 harness 의 기본 계정(없으면 기기 로그인)의 LADO 한도만 봤다. 이동 설정(accountHandoff)이 켜져 있고 다른 등록 계정에 여유가 있어도 새 워커와 계획 워커는 `account_limited` 로 리셋까지 기다렸다. 실행 중인 워커는 1.1 절대로 다른 계정에서 이어 갔다. 같은 설정이 두 가지로 동작한 셈이다.

**결정과 이유.**

1. **바로 시작한다.** 설정이 켜져 있고 같은 provider 의 다른 등록 계정에 그 모델의 여유가 있으면, 새 워커와 계획 워커를 그 계정으로 바로 시작한다. 설정이 꺼져 있으면 지금처럼 기다린다.
   - 설정을 켠 것은 "한도에 걸리면 다른 계정으로 이어서 해도 된다"는 뜻이고, 실행 중인 LADO 워커는 이미 그렇게 움직인다.
   - 대기는 한도에 걸린 계정으로 시작해 시도 횟수를 버리지 않으려는 것이다. 다른 계정으로 시작해도 이 목적이 지켜진다.
   - 새 설정은 만들지 않는다. 같은 질문에 스위치가 둘이면 서로 어긋난다.
2. **계정은 upstream 이동과 같은 규칙으로 고른다.** `agentaccounts.LaunchTarget` 은 `HandoffTarget` 과 같은 `handoffRoom`·`mostRoom` 을 쓴다. 로그인이 확인되고 한도를 읽을 수 있는 등록 계정 가운데 그 모델의 여유가 가장 큰 계정이다. 기기 로그인, 토큰 계정, 제거 중 계정은 대상이 아니다.
   - 다른 점은 하나다. LADO 한도 기록이 살아 있는 계정을 후보에서 뺀다(`exclude`). provider 의 사용량 표시가 늦어도 LADO 가 방금 한도를 본 계정으로 다시 시작하지 않게 하려는 것이다. 로그인이 바뀐 계정의 기록은 기존 `accountChanged` 로 먼저 푼다.
   - 기본 계정이 토큰 계정이면 upstream 처럼 옮기지 않는다. 기본이 기기 로그인이면 등록 계정으로 옮길 수 있다.
   - harness 와 model 은 계획 승인 때(계획 워커는 프로젝트 설정에서) 정한 값 그대로다. 바뀌는 것은 `SpawnConfig.AgentAccountID` 뿐이다. 이 모델의 여유가 있는 계정이 없으면 모델을 바꾸지 않고 기다린다.
3. **모든 계정이 한도이면 지금처럼 기다린다.** 이유 코드는 `account_limited` 그대로이고, 표시하는 리셋 시각은 기본 계정의 것이다.
   - 여러 계정의 리셋 시각 가운데 가장 이른 것을 보여 주지 않는다. LADO 는 한도를 본 계정의 시각만 안다.
   - 고르기가 오류나 시간 초과(20초)로 끝나면 경고 로그를 남기고 기다린다. 한도에 걸린 기본 계정으로 시작하지 않는다.
   - 설정이 켜진 때의 새 한도 알림은 "여유 있는 다른 계정이 없으면 새 워커 대기"라고 말한다(`domain.LadoNoticeAccountLimitedHandoffIn`). 알림을 만들 때 계정을 조회하지 않아도 늘 맞는 문장이다. 꺼진 때의 문구는 그대로다.
4. **감사와 보드.** `lado.limit_detected`·`lado.limit_released` 는 지금처럼 한도에 걸린 계정을 가리킨다.
   - 다른 계정으로 시작했을 때만 시작 감사 기록에 `account`(시작한 계정 키)와 `limitedAccount`(한도에 걸린 기본 계정 키)를 더한다. 대상은 `execution.dispatched`, `part.dispatched`, `part.merge_dispatched`, `integration.dispatched`, `resolve.dispatched`, `part_review.started`, `plan_worker.started`, `plan_worker.critic_spawned`, 판정자 시작 기록이다. 정원사와 분석 워커는 시작 감사 기록이 없어 Info 로그만 남긴다.
   - 보드는 바꾸지 않는다. `account_limited` 는 실제로 기다리는 작업에만 보인다.

**고친 것.**

- `service/agentaccounts/service.go`: `HandoffTarget` 의 후보 읽기·고르기를 `handoffRoom`·`mostRoom` 으로 빼고, 세션 없이 쓰는 `LaunchTarget(ctx, harness, model, exclude)` 를 더했다. `HandoffTarget` 의 시그니처와 동작은 그대로다.
- `service/ladowatch/launch.go`: `LaunchAccountLimit` 을 `LaunchAccount(ctx, harness, model, now)` 로 바꿨다. 결과는 `domain.LadoLaunchAccount{AccountID, Limit, Limited}` 다.
  - 순서는 기본 계정의 한도 → 설정 → 기억한 결과나 `LaunchTarget` 이다. 한도가 없으면 더 하는 일이 없다.
  - 고른 결과("없음" 포함)를 harness+model 별로 1분 기억하고, 같은 키의 동시 요청은 한 번만 조회한다. 잠금을 쥔 채 조회하지 않는다. 기억한 계정은 쓸 때마다 LADO 한도를 다시 보고, 한도면 버리고 다시 고른다.
  - 선택 Deps `Handoff`·`LaunchTargets` 가 nil 이면 옛 동작과 같다.
- `service/ladoqueue`: `launchHold` 에 고른 계정과 한도 계정 키를 더했다. 단일(`dispatch.go`), 파트·파트 병합·통합(`parts.go` 의 `startRunWorker`), 충돌 해결(`resolve.go`), 파트 리뷰(`part_review.go` 의 `startReview`)가 그 판정의 계정으로 시작한다. 판정은 시작마다 한 번이고, 시작 함수는 판정을 인자로 받는다. `launchHolds` 캐시의 키는 harness+model 이다.
- `service/ladotask`: 설계자·검수자(`planworker.go`), 판정자(`completion.go`), 정원사(`garden.go`), 분석 워커(`self_analyst.go`)의 대기 판정이 단계 모델로 고르고, 고른 계정을 시작에 넘긴다(`planworker_hold.go` 의 `planHold`).
- `daemon/daemon.go`·`lado_plans_wiring.go`·`lado_wiring.go`·`lado_watch_wiring.go`: `settingsSvc` 를 `ladoWorkDeps.handoff` 로, `agentAccountSvc` 를 `ladoWatchLaunchTargets` 로 ladowatch 에 연결하고 컴파일 단언을 뒀다.

**테스트.**

- `service/agentaccounts`: `TestLaunchTargetPicksMostRoomBesideTheDefault`. 기존 `HandoffTarget` 테스트는 고치지 않고 통과한다.
- `service/ladowatch`: `TestLaunchAccountStartsOnAnotherAccountWithRoom`, `TestLaunchAccountWaitsWithoutAnotherAccount`, `TestLaunchAccountWaitsWithTheMoveOff`, `TestLaunchAccountWithoutALimitPicksNothing`, `TestLaunchAccountWaitsWhenThePickFails`, `TestLaunchAccountWaitsWhenThePickTimesOut`, `TestLaunchAccountRemembersThePickForAMinute`, `TestLaunchAccountDropsARememberedAccountAtItsLimit`, `TestLaunchAccountPicksOnceForLaunchesAtOnce`, `TestLimitNoticeWithTheMoveOn`.
- `domain`: `TestLadoNoticeAccountLimitedHandoffIn`, `TestLadoLaunchAccountMoved`.
- `service/ladoqueue`: `TestASingleWorkerStartsOnTheAccountThePickChose`, `TestPartsMergeAndIntegrationWorkersStartOnThePickedAccount`, `TestAResolveWorkerStartsOnThePickedAccount`, `TestAPartReviewerStartsOnThePickedAccount`.
- `service/ladotask`: `TestPlanWorkersStartOnThePickedAccount`, `TestACompletionJudgeStartsOnThePickedAccount`, `TestAGardenerStartsOnThePickedAccount`, `TestASelfAnalystStartsOnThePickedAccount`.
- `daemon`: `TestWireLadoWorkGivesTheWatchTheAccountMove`, `TestLadoWatchLaunchTargetsComeFromTheAccounts`, `TestDaemonGivesLadoTheAccountMoveSetting`.

**한계.**

- 고른 뒤 시작 전에 그 계정이 로그아웃되면 시작이 실패하고 기존 재시도 규칙이 처리한다. 기억 시간은 1분을 넘지 않는다.
- 사용량 표시가 늦어 고른 계정이 곧 한도에 걸릴 수 있다. 실행 중 한도는 1.1 절의 감시와 upstream 이동이 처리하고, LADO 한도가 기록되면 다음 선택에서 빠진다.
- 같은 처리 한 번에 시작하는 워커는 같은 계정으로 몰린다. 계정별 분산은 범위 밖이다.
- 조회가 느리면 대기열 처리가 최대 20초 늦어진다. 기본 계정이 한도이고 설정이 켜진 때만, 모델마다 1분에 한 번 정도다.

## 2. 알림 — upstream 웹훅(#9855) ↔ LADO 알림 outbox

**upstream 동작.**

- 웹훅(`webhook/webhook.go`)은 AO 알림 허브의 구독자다. agent_finished·failed·stopped 같은 세션 이벤트를 사용자가 저장한 URL 로 보낸다.
- 큐는 막지 않는 64칸이고(`webhook.go:227` `queue`), 넘치면 버리고 경고 로그를 남긴다.

**LADO 동작.**

- LADO 알림(`lado_orchestrator_notices`)은 `service/ladonotify` 가 쉬는 오케스트레이터 대화로만 보낸다(TDD §5.1).
- 생산자는 ladonotify 자신과 ladowatch·ladologwatch·ladodbchange 다.

**조사 결과.**

- 빈틈: LADO 사건이 웹훅 수신기(봇·루틴)에 닿지 않는다.
- 기존 버그: ladologwatch 의 세 알림은 `CreatedAt` 을 비운 채 저장됐다. 사건·재발은 `service/ladologwatch/incident.go:599·674`, 로그 출처 끊김은 `service.go:879` 다. 0 시각은 하루 지난 것으로 읽혀, ladonotify `keep()`(`service/ladonotify/service.go:371`)가 첫 send 에 버린다. 즉 운영 로그 사건 알림이 오케스트레이터에도 닿지 않을 수 있었다.

**결정: 연결.** 오케스트레이터 한 줄 알림은 유지한다. 그것이 개발자에게 전하는 길이다. 같은 알림을 웹훅에도 `type: lado_notice` 로 보낸다.

- 웹훅은 사용자가 저장했을 때만 보낸다.
- 휴대폰 push·데스크톱 알림에는 넣지 않는다. 그쪽은 AO 알림 기록과 소음 판단이 따로 필요하다.

**이유.** 웹훅은 upstream 이 이미 만든 바깥 연결이다. 새 이벤트 종류 하나만 더하면 기존 종류·필드를 바꾸지 않고 LADO 사건을 같은 수신기로 보낼 수 있다(external_api 는 더하기만 한다).

**고친 것.**

- `webhook/lado_notice.go` `(*Dispatcher).LadoNotice` 를 더했다. payload 는 `id: lado-notice-<알림 id>`, `type: lado_notice`, `title`(알림 한 줄), `projectId`, `createdAt` 이고 기존 큐로 넣는다. id 로 수신기가 중복을 거를 수 있다.
- `service/ladonotify`:
  - `Deps.Webhook` 을 더했다(nil 이면 보내지 않음).
  - `Tick` 이 collect 뒤 waiting 목록을 한 번 읽어 `forward` 와 `send` 에 함께 쓴다. 그래서 다른 서비스가 직접 넣은 알림도 send 가 표시·버리기 전에 웹훅을 한 번 지나간다.
  - 기준은 시각이 아니라 알림 id 커서다. 시작 뒤 첫 Tick 의 최대 id 를 커서로 두고 그 위의 알림만 id 순서로 보낸다. 생산자가 시각을 어떻게 넣든 빠지지 않고, 재시작 전 알림은 다시 보내지 않는다.
- 배선: `daemon/lado_plans_wiring.go` `ladoWorkDeps.webhook`, `daemon/lado_wiring.go` 의 `ladonotify.New` 에 전달하고 컴파일 단언을 둔다. `daemon/daemon.go` 의 `ladoWorkDeps` 리터럴에 `webhook: webhooks` 한 줄을 넣었다(TDD §1.2).
- 기존 버그: store `AddLadoOrchestratorNotice`(`storage/sqlite/store/lado_notice_store.go`)가 빈 `CreatedAt` 을 `OccurredAt` 으로, 둘 다 비면 지금으로 메운다. 생산자 세 곳이 아니라 store 한 곳에서 막아 앞으로 생길 생산자도 덮는다. 이미 저장된 0 시각 행은 고치지 않는다(이미 버려졌거나 하루 안에 버려진다).

**테스트.**

- `TestSendsALadoNoticeAsItsOwnType`(`webhook`)
- `TestNoticesGoToTheWebhookOnce`, `TestNoticesFromBeforeTheStartDoNotGoToTheWebhook`, `TestNoticesOtherServicesQueuedGoToTheWebhook`(CreatedAt 이 빈 알림 포함), `TestWithoutAWebhookNoticesStillGoToTheOrchestrator`(`service/ladonotify`)
- `TestLadoNoticeWithoutCreatedAtTakesItsOccurredAt`(`storage/sqlite/store`)

**한계.** 큐가 64를 넘치면 upstream 규칙대로 버린다. 커서는 프로세스 메모리에 있어, 재시작 직전 Tick 뒤에 들어온 알림은 웹훅으로 가지 않는다. 오케스트레이터 알림은 그대로 간다.

## 3. 로컬 설정 — Connectors 탭(#9816)·스킬 공유(#9043) ↔ 로컬 설정 채택(#14)

### 3.1 Connectors(#9816)

**upstream 동작.** 컴퓨터 자체 로그인의 원래 설정 위치에 쓴다.

- Claude: `claude mcp add -s user` 로 `~/.claude.json` 에 쓴다(`service/agentmcp/agentmcp.go:192-194·263`).
- Codex: `~/.codex/config.toml` 에 쓴다.

**LADO 동작.**

- LADO 스캔(`service/ladosetup/scan_claude.go`·`scan_codex.go`)이 이 위치를 읽는다.
- 기준선에 없는 항목은 `new_local` drift 로 보여 준다(`service/ladosetup/drift.go:113`).
- LADO 세션이 받는 서버는 도구마다 다르다(#162 에서 바로잡음).
  - Claude: LADO 워커는 늘 린 홈을 받고, 사용자 `mcpServers` 는 채택해야 들어간다(HARNESS §9.4, #187).
  - Codex: 실제 `CODEX_HOME` 을 그대로 쓰고 채택 서버를 `-c` 나 스레드 설정으로 더할 뿐이다(`service/ladosetup/codex.go`). 채택하지 않은 `config.toml` 서버도 세션에 들어간다.
  - 사람이 연 세션과 오케스트레이터는 두 도구 모두 폴더의 서버와 채택 서버를 함께 받는다.

**조사 결과.** 충돌은 없다. Connectors 로 더한 서버는 LADO 로컬 설정 화면에 새 로컬 설정으로 나타나고, 프레즌스·감사를 거쳐 채택한다. 빈틈은 두 가지였다(#162 에서 정함).

- 탭 목록이 계정 폴더 기준이라 LADO 세션이 실제로 쓰는 채택 목록과 다르다. 채택을 확정하면 원본 항목이 `~/.claude.json`·`config.toml` 에서 빠지므로(`service/ladosetup/adopt.go`) 채택한 서버는 탭에서 사라진다. 이것이 가장 큰 오해 지점이었다.
- 원격 MCP 로그인이 LADO 홈에 닿는지 확인하지 않았다. 린 홈의 `CLAUDE_SECURESTORAGE_CONFIG_DIR` 은 원래 로그인 폴더를 가리키고(`service/ladosetup/home_lean_test.go:60`), Claude 의 MCP 토큰은 로그인 저장소의 `mcpOAuth` 키에 있다(`pkg/agentcreds/keychain_test.go:91`). 그래서 "닿는다" 는 가설이었고, 아래 probe 로 쟀다.

**결정 (#162).**

**(가) 탭은 쓰기 가능하게 두고, 채택 목록과 차이를 함께 보인다.**

- 이유: LADO 를 쓰지 않는 세션에는 이 탭이 여전히 맞는 설정 화면이고, 탭에서 더한 서버는 이미 `new_local` drift 로 잡힌다. 막으면 upstream 과 갈라지고 얻는 것이 없다.
- 탭(`frontend/src/renderer/components/settings/harness/HarnessConnectorsPanel.tsx` 의 `LadoAdoptedServers`)이 그 도구의 채택 `mcp_server` 를 읽기 전용 묶음 "LADO 가 채택한 서버" 로 보인다. 이름·버전·Global 켜짐 여부만 보이고 삭제·로그인 버튼은 없다. 값은 Global 기준이고 프로젝트별 켜짐은 로컬 설정에서 본다고 적는다. 채택 서버가 없으면 묶음은 숨는다.
- 도구별 안내 한 줄은 채택 항목이 없어도 보인다. Claude 린 홈은 첫 채택 전에도 적용되므로, 탭에서 서버를 막 더하고 아직 채택하지 않은 사람에게 이 안내가 가장 필요하다. 채택 항목이 있을 때만 보이면 그 사람에게 닿지 않는다. 탭 자체가 개발자 모드에서 설치된 Claude·Codex 에만 보여 잡음은 작다.
  - Claude: "LADO 작업 세션은 이 목록 중 채택한 서버만 받습니다. 이 탭에서 더한 서버는 채택해야 들어갑니다."
  - Codex: "Codex 세션은 이 목록을 그대로 쓰고, 채택한 서버를 더해 받습니다. 채택해야 버전이 고정됩니다."
- Claude 의 프로젝트 범위 서버(`projects.<path>.mcpServers`)는 채택하지 않아도 린 홈에 남는다(HARNESS §9.4 의 "Remaining shares"). 그래서 화면 문구를 "이 목록 중" 으로 한정하고, 예외는 이 문서에만 적는다.
- 원격 호스트(`hostId`)나 다른 도구의 탭에서는 LADO 조회도 표시도 하지 않는다. LADO 설정은 이 컴퓨터의 Claude·Codex 에만 있다. 조회(`GET /api/v1/lado/setup/inventory`)는 별도 쿼리라 실패해도 묶음만 숨고 기존 목록과 서버 추가는 그대로 동작한다.

**(나) 채택은 탭에서 바로 열지 않고 로컬 설정으로 보낸다.**

- 안내 줄 옆 버튼 "로컬 설정 열기" 가 `openGlobalSettings("localSetup")` 을 부른다. 그 화면에 스캔·drift·충돌 경고·프레즌스·감사가 있는 채택 창이 이미 있다.
- 이유: 탭에 채택 창을 또 두면 프레즌스와 감사 경로가 둘이 되어 한쪽만 고쳐질 위험이 생긴다. 얻는 것은 클릭 한 번이다.

**(다) 원격 MCP 로그인은 복사하지 않고 원래 로그인 폴더를 함께 쓴다(연결).**

- 설계 결정이다. 실제로 닿는 것은 **Linux(파일 저장소)에서 확인**했다(아래 표). macOS·Windows 는 **확인하지 못함**이다. macOS 의 Keychain 항목 이름도 `CLAUDE_SECURESTORAGE_CONFIG_DIR` 을 먼저 따른다는 코드 근거가 있으나(`pkg/agentcreds/keychain.go:82-93`, `keychain_test.go:23`) AO 쪽 코드일 뿐, macOS 의 Claude 로 잰 것은 아니다.
- 복사하지 않는 이유: 갱신 토큰을 두 곳에 두면 한쪽이 갱신할 때 다른 쪽이 무효가 될 수 있고, Claude 는 링크된 자격 증명 파일에 쓰기를 거부한다(HARNESS §9.4 의 측정). probe 의 L5 도 갱신된 토큰이 원래 로그인 파일에 저장되고 홈에는 로그인 파일이 생기지 않음을 보였다.
- 로그인이 없거나 만료되면 LADO 세션 채팅의 커넥터 메뉴에서 로그인하도록 탭 묶음 아래에 안내한다(이미 있는 세션 로그인 경로). L4 에서 한 워커 홈에서 한 로그인이 다음 워커 홈에서도 쓰였다.
- 채택한 서버의 헤더 등 설정을 바꾼 새 버전은 Claude 로그인 저장소에서 다른 서버로 잡혀 다시 로그인해야 한다(L3). `mcpOAuth` 항목의 키가 서버 이름과 설정 해시(`<name>|<hash>`)라서다. 이전 로그인은 지워지지 않고 남는다.
- Claude 계정 세션은 로그인 폴더가 계정마다 달라 MCP 로그인도 계정마다 따로다. 한 계정에서 로그인한 서버는 다른 계정의 세션에서 다시 로그인해야 한다.
- Codex 는 **확인하지 못함**이다. 이 컴퓨터에 `codex` 바이너리가 없고, 계획대로 새로 설치하지 않았다. 그래서 `TestMCPLoginProbeCodex`(X0~X2)는 PR 에 넣지 않았다. 설계상 Codex 세션은 실제 `CODEX_HOME` 을 쓰므로 로그인 저장소도 그대로이나, 잰 것은 아니다.

**probe 결과.** `TestMCPLoginProbeClaude`(`service/ladosetup/mcp_login_probe_test.go`)는 루프백 `httptest` 가짜 OAuth MCP 서버(메타데이터·동적 등록·authorize·token·Bearer 를 요구하는 MCP)를 띄우고, 탭과 같은 `agentmcp.Service` 의 `StartSignIn`·`FinishSignIn` 으로 로그인한 뒤 실제 `Adopt`·린 `PrepareClaudeHome` 을 거쳐 실제 `claude mcp get` 의 상태와 서버가 받은 Bearer 를 잰다. `HOME`·Claude 폴더·`~/.claude.json` 은 모두 임시 폴더이고, 물려받은 `CLAUDE*`·`ANTHROPIC_*`·`CODEX_*` 변수를 지우고 `DISABLE_AUTOUPDATER=1` 을 넣는다. Linux 가 아니면 건너뛴다. 대조(L0·L2)가 성립하지 않으면 테스트가 실패해 L1 을 결론으로 쓰지 않는다. 관찰값은 L3·L5 까지 모두 단언이라 CLI 새 버전에서 동작이 바뀌면 다시 돌렸을 때 실패로 드러난다.

| 날짜 | OS | 버전 | 사례 | 관찰값 |
|---|---|---|---|---|
| 2026-12-22 | Linux (linux/amd64) | claude 2.1.354 (Claude Code) | L0 양성 대조: 계정 폴더 설정으로 로그인, 채택 전 `mcp get` | `✔ Connected`, 1번째 발급 Bearer 를 받음. 로그인 파일에 `mcpOAuth.remote{accessToken,clientId,discoveryState,expiresAt,issuer,redirectUri,refreshToken,serverName,serverUrl}` |
| 2026-12-22 | Linux (linux/amd64) | claude 2.1.354 (Claude Code) | L1: 채택 → 린 홈 → `mcp get` | `✔ Connected`, L0 과 같은 Bearer. 홈에 `.credentials.json` 없음 — **닿음** |
| 2026-12-22 | Linux (linux/amd64) | claude 2.1.354 (Claude Code) | L2 음성 대조: L1 에서 `CLAUDE_SECURESTORAGE_CONFIG_DIR` 만 뺌 | `! Needs authentication`, Bearer 없음·거절됨. 원래 로그인 파일은 그대로, 홈 로그인 파일에 갱신 토큰 없는 발견 항목만 생김 |
| 2026-12-22 | Linux (linux/amd64) | claude 2.1.354 (Claude Code) | L3: 헤더를 바꾼 새 버전으로 홈 다시 준비 | `! Needs authentication`, 거절됨 — **다시 로그인 필요**. 원래 로그인 항목은 남음(로그인 파일의 remote 항목 2개) |
| 2026-12-22 | Linux (linux/amd64) | claude 2.1.354 (Claude Code) | L4: 로그인 안 한 채택 서버에 린 홈 s-2 에서 로그인 → 다른 홈 s-3 에서 `mcp get` | `✔ Connected`, s-2 홈에 로그인 파일 없음, 원래 로그인 파일에 저장됨 — **다음 세션에도 쓰임** |
| 2026-12-22 | Linux (linux/amd64) | claude 2.1.354 (Claude Code) | L5: 수명 2초 access token 으로 L1 반복 | `✔ Connected`, 갱신 5→9회, 갱신으로 발급한 access token(7~10번)을 받음. 원래 로그인 파일에 최신 토큰, 홈에 로그인 파일 없음 — **갱신 토큰은 로그인 폴더에 저장** |
| 2026-12-22 | macOS·Windows | — | L0~L5 | 확인하지 못함(probe 는 Keychain 을 건드리지 않도록 Linux 에서만 돈다) |
| 2026-12-22 | — | — | X0~X2 (Codex) | 확인하지 못함(`codex` 바이너리 없음, 설치하지 않음, 테스트는 PR 에 넣지 않음) |

다시 재기(CI 는 환경 변수가 없어 건너뛰므로 CLI 버전을 올린 뒤 손으로 돌린다):

```sh
cd backend && AO_LADO_SETUP_PROBE=1 go test ./internal/service/ladosetup/ -run TestMCPLoginProbe -count=1 -v
```

사례마다 `RESULT | 사례 | OS | 버전 | 관찰값` 한 줄이 나오고, 위 표도 같은 열이다. probe 는 PATH 에서 처음 찾은 `claude` 를 쓴다. `mcp login` 이 없는 옛 판(예: npm 으로 깐 2.1.72)이 먼저 잡히면 L0 전에 `unknown command 'login'` 으로 실패하므로, `claude --version` 으로 잴 판을 먼저 확인한다.

**후속.** Connectors 탭에서 채택 서버에 바로 로그인하는 기능은 만들지 않았다. LADO 홈이나 `-c` 를 붙인 `mcp login` 이 필요해 로그인 코드가 바뀐다. #162 PR 에 제안으로 적었다.

**메모(#187): 린 홈은 사용자 커넥터를 넘기지 않는다.** LADO 워커는 첫 채택 전에도 늘 린 홈을 받고, 그 `.claude.json` 의 `mcpServers` 는 관리 서버만 담는다. 그래서 Connectors 로 더한 서버(`~/.claude.json` 사용자 범위)도 채택하기 전에는 LADO 워커에 가지 않는다. claude.ai 커넥터는 `ENABLE_CLAUDEAI_MCP_SERVERS=false` 로 막힌다. 프로젝트 범위 서버(`projects.<path>.mcpServers`)는 다시 쓰지 않아 남는 몫이다(HARNESS §9.4). 사람이 연 세션과 오케스트레이터는 그대로다.

### 3.2 스킬 공유(#9043)

**upstream 동작.**

- 설정 `app_settings.skill_sharing` 은 기본 꺼짐이다.
- 켜면 `session_manager/skill_bridge.go:68` `syncSkills` 가 사용자 원본 스킬 폴더에서, 에이전트가 못 읽는 스킬을 세션 폴더로 복사한다.
- `skillIndexPrompt`(`:167`)가 색인을 가리키는 프롬프트 절을 넣는다.

**조사 결과 — 충돌.** 켜면 채택하지 않은 사용자 스킬이 LADO 세션에 들어가 채택 규칙을 우회한다.

**결정: LADO 가 띄운 세션(client request id `lado:`)에서는 무시한다.** 사람이 연 세션과 오케스트레이터는 upstream 그대로 둔다.

**이유.** LADO 세션은 채택한 로컬 설정만 쓴다는 규칙(#14, TDD §9)이 우선한다. 사람이 연 세션에는 그 규칙이 없다.

**고친 것.**

- `session_manager/lado_skill_bridge.go` `ladoKeepsSkillsOut(rec)` = `domain.IsLadoWorkerClientRequestID`.
- `skill_bridge.go` 에 훅 두 줄을 넣었다.
  - `syncSkills`(`:77`): 이전 실행이 만든 세션 스킬 폴더를 지우고 돌아간다.
  - `skillIndexPrompt`(`:180`): 빈 문자열을 돌려준다.

**테스트.** `TestSkillSharingLeavesLadoSessionsOut`(`session_manager/lado_skill_bridge_test.go`).

**메모(#187): 린 홈은 사용자 스킬을 넘기지 않는다.** 스킬 공유를 무시하는 것에 더해, LADO 워커의 린 홈은 `skills/`·`agents/`·`commands/`·`output-styles/`·`hooks/` 에 관리 항목만 담고 최상위 `*.md`·`rules/`·플러그인 키를 넘기지 않는다. 그래서 사용자 원본 스킬은 공유 설정과 상관없이 채택해야만 LADO 워커에 간다. 계정 동기화 스킬(`anthropic-skills:*`)과 Claude Code 내장 스킬은 끄는 공개 설정이 확인되지 않아 남는 몫으로 둔다(HARNESS §9.4).

### 3.3 커넥터 중계(`service/connectors`) ↔ 받는 세션·슬랙 채널 제한·전송 승인(#253)

**upstream 동작.**

- `service/connectors` 는 `mcp-connectors.json` 의 서버를 프로젝트 범위에 맞는 모든 세션에 준다. `ForSession`·`admit` 은 프로젝트만 본다.
- OAuth 클라이언트는 동적 등록(DCR)으로만 만들고, 서버가 광고한 scope 를 모두 요청한다.
- `ServeProxy` 는 세션의 JSON-RPC 본문을 받은 그대로 상류에 넘긴다.

**조사 결과 — 부족.**

- 워커 세션도 프로젝트의 커넥터를 모두 받는다. 외부 계정으로 글을 쓰는 커넥터를 오케스트레이터에만 줄 수 없다.
- 슬랙 MCP 서버는 DCR 을 지원하지 않고 미리 등록한 앱의 client id 를 요구한다(ADR 0031 표).
- 채널 제한과 보내기 전 승인이 없다. 세션의 권한 모드에 따라 확인 없이 메시지가 나갈 수 있다.

**결정: upstream 구조를 그대로 두고 레코드에 `lado` 필드 하나와 공유 파일의 훅 줄만 더한다.** 필드가 없는 옛 커넥터는 지금처럼 모든 세션이 받고(`all`), HTTP 생성·제안 승인·가져오기로 만든 새 커넥터는 오케스트레이터만 받는다(`orchestrator`). 저장소 하네스 분리(#119)로 옮긴 커넥터는 워커가 쓰던 것이라 `all` 이다. 주소가 `slack.com` 이나 그 하위 도메인인 커넥터에는 채널 제한·도구 표·전송 초안을 늘 적용한다.

**이유.** 이슈가 "기존 커넥터는 지금 동작 유지, 새 커넥터는 오케스트레이터만" 을 요구한다. 채널 제한과 승인은 지시문이 아니라 중계에서 강제해야 권한 모드와 상관없이 지켜진다. upstream 이 같은 파일을 계속 고치므로 새 코드는 `lado_` 파일에 두고 공유 파일에는 호출 한 줄씩만 남긴다.

**고친 것.** 새 코드는 `service/connectors/lado_scope.go`·`lado_access.go`·`lado_slack_oauth.go`·`lado_slack_tools.go`(도구 표 데이터)·`lado_slack_policy.go`·`lado_slack_drafts.go` 에 있다. 공유 파일의 훅:

- `store.go`: `record.Lado *ladoRecord`(`json:"lado,omitempty"`).
- `types.go`: `Connector.Lado`, `Input.Receivers`·`Input.App`.
- `service.go`: `Service` 에 `ladoState` 를 넣고 `New` 가 `ladoInit` 을 부른다. `Create`·`update` 가 `ladoCreate`·`ladoUpdate` 를 부르고, `public(v ladoView)` 가 lado 값을 응답에 싣는다.
- `proxy.go`: `ForSession` 의 `ladoIsOrchestrator`·`ladoReceives`, `admit` 의 `ladoAdmits`, `ServeProxy` 의 `ladoSlackRelay` 와 응답 고치기 `ladoAnswers`.
- `oauth.go`: `handlerConfig` 의 `ladoSignIn`(PreregisteredClient·ScopeFilter), `FinishFromAddress` 의 `redirectFor`, `SignOut` 의 신원 지우기, `tokenSource` 의 `oauthClient`(슬랙 토큰 응답 변환).
- `probe.go`: `ladoProbed`(auth.test 신원), `ladoProbeListed`(막힌 도구 목록).
- `proposals.go`·`sources.go`: 새 커넥터에 `ReceiversOrchestrator`.
- `daemon/connectors_wiring.go`: 세션 종류를 읽는 `SetLadoSessionKind` 와 초안 기록 배선. `ladosetup/repo_split.go`: `ReceiversAll`. `controllers/connectors.go`: 생성에 `orchestrator`, 일반 API 는 받는 세션·채널을 바꾸지 못한다. 접근 설정과 초안 승인은 사람 확인 증명이 필요한 `/api/v1/lado/connectors` 아래에 있다(`controllers/lado_connectors.go`).

**테스트.** `TestAnOldFileWithoutLadoGivesTheConnectorToEverySession`, `TestAnOrchestratorConnectorReachesOnlyOrchestrators`, `TestNewConnectorPathsSaveTheirReceivers`, `TestAnUpdateKeepsTheLadoSettings`(`lado_scope_test.go`), `TestASlackAppSignsInWithoutRegistrationAndOnlyItsScopes`, `TestAConnectorWithoutAnAppStillRegistersItself`(`lado_slack_oauth_test.go`), `TestSlackRefusesWhatThePolicyDoesNotPassWithoutReachingSlack`, `TestSlackBodiesAreRebuiltAndKeepTheNegotiatedFields`, `TestAConnectorOffSlackKeepsItsBodiesAsTheyCame`(`lado_slack_policy_test.go`), `TestASendBecomesADraftAndGoesOutOnceWithItsArgumentsAfterApproval`(`lado_slack_drafts_test.go`), `TestWireConnectorsGivesOrchestratorConnectorsOnlyToOrchestrators`(`daemon/connectors_wiring_test.go`), `TestHTTPCreateSavesAConnectorForTheOrchestratorOnly`(`controllers/connectors_test.go`).

**후속.**

- 슬랙 도구 이름·인자·scope 는 실제 서버 목록으로 확인하기 전까지 ADR 0031 표에 미확인으로 남는다. 개발자가 막힌 도구 목록을 주면 `lado_slack_tools.go` 와 ADR 표를 고친다.
- upstream 이 세션별 커넥터 범위나 미리 등록한 OAuth 클라이언트를 더하면 `lado` 필드와 훅을 그쪽으로 옮길 수 있는지 다시 본다.
- 옛 버전의 앱이 파일을 다시 쓰면 `lado` 필드가 사라져 받는 세션이 `all` 로 돌아간다(`slack-connector.md` §7).

## 4. Ask — Workers "Needs you"(#9710) ↔ #129 Ask 목록

**upstream 동작.** `frontend/src/renderer/lib/worker-groups.ts:57` `classifyWorker` 는 오케스트레이터 자식 세션을 다음 상태일 때 `needs_you` 로 묶는다: needs_input, blocked, CI 실패, 변경 요청, 충돌, 시작 실패, capacity 대기.

**LADO 동작.**

- LADO 워커는 디스패처가 `ParentSessionID` 없이 띄우므로 이 목록에 나오지 않는다.
- LADO 의 대기 이유(계획 승인·통합 승인·`account_limited`·relay 확인)는 세션 상태가 아니라 LADO 카드 상태다.

**조사 결과.** 지금은 겹쳐 도는 코드가 없다. 대신 "Needs you" 묶음이 #129 가 하려던 일의 일부를 한다.

**결정(#129 계획 2판에서 정함): upstream 목록을 재사용한다([ADR 0019](adr/0019-ask-list.md)).** 새 패널을 만들지 않는다. inspector 모듈 탭에 `ask` 하나를 더하고, 본문은 upstream `OrchestratorChildrenSection` 에 선택 prop `source` 를 넘겨 그 프로젝트의 LADO 워커(실행·파트·merge·integration)를 그린다. 질문이 열린 워커는 status 를 `needs_input` 으로 넘겨 `classifyWorker` 가 손대지 않고 Needs you 로 묶고, 행 아래(`rowDetail`)에 질문 원문과 답 입력을 그린다. `worker-groups.ts` 는 고치지 않는다. 끝난 워커는 upstream 이 접힌 Done 으로 보내므로, 그 질문은 목록 위의 늘 펼친 'Worker ended' 절에 따로 그린다. LADO 카드 상태(계획·통합 승인, `account_limited`)는 Ask 에 넣지 않는다(보드 레인이 맡는다).

**이유.** 같은 일을 두 화면에서 하지 않는다. upstream 파일에는 이음새(`source` prop, 탭 id, 보고 Brief 훅)만 넣어 다음 동기화의 충돌을 줄인다.

## 5. 둘째 동기화 (#214) — 95c23fa 까지

upstream `117d16aa17..95c23fa329` 에서 LADO 와 겹치는 변경이다. 5.1~5.6 은 이슈 #214 가 결정을 물은 여섯 가지, 5.7 부터는 병합하면서 찾은 것이다. 줄마다의 훅은 TDD §1.2 "After the second upstream sync (#214)", 확인 결과는 [upstream-sync.md](upstream-sync.md) 의 점검표에 있다.

### 5.1 오케스트레이터 V2(`b3e24eb656`, `823083ab3b`) — V1 고정

- **upstream**: 앱 설정 `orchestrator_mode` 를 v2 로 바꾸면 지시문, 워커 보고 경로, 예약 워커(`daemon/routine_workers.go`)가 함께 바뀐다.
- **LADO**: 오케스트레이터가 계획 요청·승인 안내·통합 순서를 V1 지시문과 보고 경로 위에서 한다.
- **결정과 이유**: V1 로 고정한다. 화면만 감추면 저장값이나 API 로 켜진다. 설정이 앱에 하나뿐이라 LADO 를 쓰지 않는 프로젝트에서도 V2 는 켤 수 없다.
- **한 것**: `service/settings/lado_orchestrator_mode.go` 가 읽기에는 늘 v1, v2 로 바꾸기에는 409 `LADO_ORCHESTRATOR_V2_UNSUPPORTED` 로 답하고 저장값은 건드리지 않는다. 화면의 전환 행을 뺐다.
- **테스트**: `daemon/lado_orchestrator_mode_test.go`, `GeneralSettingsSection.test.tsx`.

### 5.2 병합된 세션 자동 보관(`c148944ee5`) — 받고 LADO 세션은 뺀다

- **upstream**: PR 이 병합되면 워커 세션을 닫는다. 기본값이 켜짐이고, 마이그레이션 `20261210073958715` 이 살아 있는 워커의 값도 켠다.
- **LADO**: 병합 뒤에도 후속 처리(DB 변경, 지식 노트, 완료 판정)가 있고, 끝난 워커는 `ladoqueue/finished.go`(#216)가 닫는다. LADO 의 '완료'는 저장값이 아니라 계산값이라 "완료를 기록한 뒤 보관"이라고 정할 시점이 없다.
- **결정**: 모든 보관 경로가 지나는 `canAutoArchiveOnPRMerge` 에서 LADO 세션을 뺀다. 마이그레이션이 이미 있는 행도 켜므로 세션을 만들 때만 끄는 것으로는 모자란다. 보통 워커는 upstream 기본값대로 보관된다.
- **테스트**: `lifecycle/lado_auto_archive_test.go`(병합·설정 켜기·7일 idle), `observe/scm/lado_archive_test.go`.

### 5.3 Claude in Chrome(`30306a64e3`) — 포크 설정 유지

- **upstream**: 앱 설정 하나로 Claude 세션에 `--chrome` 을 넘기고, 15초마다 값을 다시 보아 세션을 다시 띄운다.
- **LADO**: 세션 종류마다 값이 다르다(채팅 켬, LADO 워커 끔). `applyLadoLaunchEnv` 가 `CLAUDE_CODE_ENABLE_CFC` 를 정한다(TDD §5.6).
- **결정과 이유**: 포크 설정만 쓴다. 두 설정이 함께 있으면 어느 쪽이 이기는지 알 수 없다. upstream 카드를 감추고 데몬에서 그 배선을 뺐다. upstream 의 GET·PATCH API 는 남지만 읽는 곳이 없다.
- **테스트**: `session_manager/lado_upstream_chrome_test.go`, `daemon/lado_sync_wiring_test.go`.

### 5.4 브라우저 승인 제거(`f73d689de4`) — 받는다

- **upstream**: 브라우저 동작마다 묻던 승인과 `browser_approval` 알림을 없앴다.
- **LADO**: 지워진 코드를 쓰지 않는다. 워커의 격리 브라우저(#189)는 역할 표와 권한 상한으로 따로 막으므로 그대로다.
- **테스트**: 알림 표를 다시 만드는 `20261216132855659` 뒤에 다른 알림 행과 LADO 트리거가 남는지 `storage/sqlite/lado_migrate_upstream_sync_test.go` 가 본다.

### 5.5 상시 지침 축소(`dccedb13ee`) — 받고 LADO 규칙을 다시 얹는다

- **upstream**: 세션 상시 지침을 줄이고 절 제목을 바꿨다.
- **LADO**: 읽기 전용 세션에서 절을 제목으로 찾아 빼고(`ladoReadOnlyDroppedSections`), 몇 문장을 원문으로 찾아 바꾼다(`ladoSystemPromptGuard`). 원문이 바뀌면 오류 없이 빗나간다.
- **결정**: 새 제목과 문구로 맞췄다. 찾을 것이 upstream 원문에 없으면 실패하는 테스트를 둬 다음 동기화에서 바로 드러나게 했다.
- **테스트**: `session_manager/lado_worker_prompt_test.go`, `lado_prompt_test.go`.

### 5.6 사이드 대화 fork 삭제(`138733505c`) — upstream 으로 대체

- **upstream**: 사이드 대화를 닫을 때 제공자 쪽 fork 를 지우고, 이미 없으면 끝난 것으로 본다.
- **LADO**: #156 이 같은 문제를 재시도 간격과 "세션 없음은 완료" 규칙으로 고쳤었다.
- **결정**: 더 단순한 upstream 을 쓰고 `lado_side_cleanup.go` 를 지웠다. 점검표 72행은 '대체'다.
- **테스트**: `service/chat/side_cleanup_test.go`, `acp/lado_fork_delete_test.go`.

### 5.7 LADO 게이트 밖의 새 시작·이동 경로

| 새 경로 | 그대로 두면 | 한 것 | 테스트 |
|---|---|---|---|
| subagent 세션(`Manager.spawnSubagent`) | `ProjectID` 가 빈 채 게이트를 지나, 승인 없는 세션이 LADO 프로젝트에서 돈다 | 게이트를 분기보다 먼저 두고 부모 세션의 프로젝트로 판정한다. LADO 프로젝트에서는 모두 `LADO_TASK_REQUIRED` | `service/ladogate/lado_subagent_test.go`, `session_manager/lado_subagent_gate_test.go` |
| 세션을 다른 컴퓨터로 옮기기(`transfer.go`) | 작업 기록은 여기 남고 세션만 떠난다 | LADO 세션은 409 `LADO_SESSION_NOT_MOVABLE` | `session_manager/lado_transfer_gate_test.go` |
| 만든 PR 자동 claim(`ClaimCreatedPRs`) | 읽기 전용 세션이 PR 의 주인이 된다 | 읽기 전용 LADO 세션은 건너뛴다. 보고된 PR 연결(#71)과 겹치면 먼저 가진 쪽이 남는다 | `service/session/lado_created_pr_test.go` |
| 저장소 추가(`AddRepo`) | 프로젝트 루트가 데이터 폴더로 옮겨져 LADO 가 저장소를 찾지 못한다 | LADO 모드면 409. 이미 옮긴 프로젝트에서는 LADO 를 켤 수 없다 | `service/project/lado_add_repo_test.go`, `ladoproject/lado_root_moved_test.go` |

Claude Code 자체의 하위 에이전트는 이 경로를 쓰지 않으므로 영향이 없다.

### 5.8 PR 피드백 묶음(`d396910c09`, `5259875818`) ↔ 리뷰 코멘트 묶음 전송(#89)

- **upstream**: CI 실패·충돌·리뷰 코멘트를 `lifecycle/batch.go` 가 모아 보내고, 보내기 직전에 아직 맞는 내용인지 다시 본다. 4,000자를 넘으면 세션 폴더의 파일로 뺀다.
- **LADO**: #89 가 리뷰 코멘트만 묶었다. 고유 규칙은 답글 필터, 코멘트 상한, 빠진 코멘트 안내, 해결 안내다.
- **결정**: 묶음은 upstream 것을 쓰고, 고유 규칙은 항목을 만들 때 적용한다. 파일로 뺀 피드백이 LADO 검증의 `worktree_dirty` 가 되지 않게 그 폴더를 git 에서 숨긴다(포크 파일이었고, #251 에서 upstream 이 같은 일을 해 지웠다. 6.10).
- **테스트**: `lifecycle/lado_batch_rules_test.go`, `service/ladoverify/lado_overflow_feedback_test.go`.

### 5.9 그 밖

- **공유 채팅 호스트**(`e84e3e676a`): 고치지 않았다. LADO 의 세션별 홈이 풀의 키에 들어가 홈이 다른 세션은 나눠 쓰지 않는다. `persistenthost/lado_pool_home_test.go` 가 고정한다.
- **리뷰어 checkout**(`4e30b6636c`): SSH 포트가 붙은 자체 GitLab origin 이 다른 저장소로 판정돼 리뷰가 막혔다. `domain.LadoSameRemoteHost` 로 비교한다.
- **fresh session**(`0d0cb217f4`) ↔ `/clear`: 포크의 `/clear` 를 남겼다. 워커의 계획·지시 재확인 블록이 여기에 걸려 있다.
- **디자인 가드·lint**(`dfd8e44492`): 가드 테스트는 막는 검사라 LADO 화면의 글자·아이콘·모서리 class 를 허용 목록으로 바꿨다. lint 는 경고 모드라 기준선만 넣었다. 기준선에 넣을 수 없는 오류급 56건은 남아 있다(아래 후속).

### 5.10 후속

- 오케스트레이터 V2 에서 LADO 를 지원할지, LADO 프로젝트에서 subagent 를 허용할지는 정하지 않았다. 필요하면 이슈로 따로 정한다.
- 디자인 lint 의 오류급 56건: `ao/no-raw-button` 28, `lucide-react` 직접 import 25, `ao/motion-tokens` 3. 대부분 LADO 화면이다. upstream 이 `frontend.yml` 의 `--warn-only` 를 떼면 CI 가 막히므로 그 전에 고친다. #251 에서 떼어 고쳤다(6.6).

## 6. 셋째 동기화 (#251) — ba67de7 까지

upstream `95c23fa329..ba67de7e3d`(814개)에서 LADO 와 겹치는 변경이다. 5절의 결정은 모두 그대로다. 줄마다의 훅은 TDD §1.2 "After the third upstream sync (#251)", 확인 결과는 [upstream-sync.md](upstream-sync.md) 의 점검표 116~118행, 결정 배경은 [adr/0033](adr/0033-third-upstream-sync.md) 에 있다. 충돌을 풀며 맞춘 작은 자리는 upstream-sync.md 의 "따로 찾은 겹침과 고친 것"에 모았다.

### 6.1 채팅 세션의 훅 축소(`2302885d51`, #12045) — LADO 세션에만 복구

- **upstream**: 채팅(ACP) 세션은 TUI 용 훅이 필요 없다며 `PreToolUse` `^Artifact$` 하나만 설치한다.
- **LADO**: 워커 경로 제한, 읽기 전용 자동화, 오케스트레이터 명령 막기, 권한 요청 판정, 재확인 블록이 모두 `ao hook` 으로 돈다. 채팅으로 띄운 LADO 세션에서 훅이 빠지면 가드 다섯이 오류 없이 멈추고, 빌드와 단위 시험은 통과한다.
- **결정과 이유**: 가드가 읽는 값이 시작 환경에 있는 세션에만 되돌린다. 모든 채팅 세션에 되돌리면 upstream 이 줄인 시작 비용을 LADO 가 아닌 세션도 다시 낸다.
- **한 것**: `adapters/agent/claudecode/lado_chat_hooks.go`. LADO 표식 다섯(`AO_LADO_PLAN_WORKER`, `AO_LADO_WORKER`, `AO_LADO_READONLY_AUTOMATION`, `AO_LADO_WORKER_AUTOMATION`, `AO_LADO_ORCHESTRATOR`) 가운데 하나가 `1` 이면 매처 없는 `PreToolUse` 와 `PermissionRequest` 에, 재확인 파일이 있으면 `SessionStart` 에 명령을 채운다. 이벤트 목록은 upstream 채팅 목록 그대로다.
- **테스트**: `session_manager` `TestChatLaunchInstallsLadoGuardHooksForEveryLadoSession`, `TestLadoGuardHooksSurviveChatStartsAndBorrowingSubagents`.

### 6.2 `LoadOrchestratorMode` — 이것도 V1

- **upstream**: 세션 관리자가 새 읽기 함수 `LoadOrchestratorMode` 로 모드를 읽고, 시작 뒤 V2 오케스트레이터의 지시문을 다시 띄운다(`RefreshOrchestratorPromptsAfterStart`).
- **결정**: 5.1 의 V1 고정을 새 함수에도 건다. 재시작 고루틴은 받되 v2 가 아니면 돌지 않는다.
- **한 것**: `service/settings/lado_orchestrator_mode.go`.
- **테스트**: `daemon` `TestOrchestratorModeIsV1WhateverIsSaved`.

### 6.3 앱 전체 기본 권한·모델(`b6b1f9fd3e` #11698, #11664) — LADO 세션에는 넣지 않음

- **upstream**: 세션을 만들 때 앱 설정의 기본 권한 모드와 마지막으로 고른 모델·노력을 넣는다.
- **LADO**: 계획이 워커의 권한(#164)과 단계 모델(#103)을 정한다. 비어 있는 단계 모델은 "에이전트 기본값"이라는 뜻이다.
- **결정과 이유**: LADO 가 만든 세션(client request id `lado:`)은 건너뛴다. 넣으면 사람이 한 번 고른 bypass 권한이나 큰 모델이 모든 워커로 샌다.
- **한 것**: `session_manager/lado_gate.go` `ladoMadeSpawn`.
- **테스트**: `TestLadoSpawnKeepsItsModeAndModelOverSettingsDefaults`.

### 6.4 MCP over HTTP(`30e090c85c`, #12048) — 받고 거절이 같은지 고정

- **upstream**: 세션이 stdio 대신 데몬의 HTTP 로 `ao` MCP 서버를 쓴다. 호출자는 bearer 토큰의 세션이다.
- **결정**: 받는다. LADO 게이트는 같은 세션으로 판정하고, 세션을 알아내지 못하면 거절한다. 두 전송의 거절 코드가 같아야 한다.
- **테스트**: `mcpserver/relay_test.go` `TestLadoRefusalsMatchOverHTTPAndStdio`.

### 6.5 봇 은퇴(`3b3a6610b4`, #10732) — 따름

- **upstream**: 오케스트레이터 V2 봇을 지우고 마이그레이션 `20261219210000000_drop_bots` 가 표를 지운다.
- **결정**: 따른다. LADO 는 봇을 쓰지 않았고, 운영 DB 의 봇 행은 0 이라(읽기 전용으로 셈) 잃는 데이터가 없다. daemon 의 봇 배선도 함께 지웠다.
- **테스트**: `storage/sqlite/lado_migrate_upstream_sync_test.go` 의 #251 행(알림 표 재작성·봇 삭제·CHECK 재작성 뒤 LADO 트랙과 CDC 트리거가 남는다).

### 6.6 디자인 lint 가 막는 검사로(`24ef9557a9`, #12962) — LADO 코드를 고침

- **upstream**: `frontend.yml` 에서 `--warn-only` 를 뗐다. 5.10 후속이 걱정한 그 변경이다.
- **결정과 이유**: 예외나 경고 모드를 더하지 않고 LADO 화면을 고친다. 예외는 다음 동기화마다 다시 맞춰야 한다.
- **한 것**: raw `<button>` 을 `Pressable` 로, `lucide-react` 직접 import 를 `@/components/app-icons` 로 바꿨다(새 아이콘 `ArchiveRestore`·`FileDown`·`FolderInput`). `design-lint-baseline.json` 은 내리기만 했다(728→720). 5.10 의 오류급 56건은 이것으로 끝났다.
- **테스트**: `npm run lint:design`.

### 6.7 depguard 층 규칙 — 포트 주입

- **upstream**: golangci 의 depguard 가 service 가 store·adapter 를 import 하는 것을 막는다.
- **결정**: `.golangci.yml` 예외 목록을 늘리지 않고 의존을 주입한다.
- **한 것**: 채팅 승인 재생 표시(#105)를 `ports/lado_interaction_replay.go` 로, `ladosetup` 의 AO 훅 목록을 `Deps.AOHooks` 로, `ladotask` 의 "이슈 없음" 판정을 `Deps.IssueNotFound` 로 옮겼다.
- **테스트**: golangci-lint v2.14.0 0건.

### 6.8 앱을 닫아도 데몬 유지(`a939699819`, `b870e00ad2`, #12756·#12829) — 받음

- **upstream**: 데스크톱 앱을 닫아도 데몬이 계속 돈다.
- **LADO**: LADO 워커에 대한 사람 입력은 데스크톱 서명(`X-LADO-Desktop`, #143)이 있어야 한다.
- **결정**: 받는다. 앱 없이 도는 데몬에는 서명하는 쪽이 없으므로 사람 입력은 거절되고 감사에 남는다. 앱 기본값은 `keepDaemonAlive` 의 LADO 기본값을 따른다. 셸 세션의 `onBeforeSendHeaders` 리스너는 여전히 `installLadoDesktopOrigin` 하나다(`browser-identity.ts` 는 Browser panel partition 에만 단다).
- **테스트**: `TestHumanInputWithoutTheDesktopOriginIsRefusedAndAudited`, `TestDesktopRefusesWhatTheAppDidNotSign`.

### 6.9 LADO 게이트 밖의 새 입력·시작 경로

| 새 경로 | 그대로 두면 | 한 것 | 테스트 |
|---|---|---|---|
| 턴 중 모델 바꾸고 이어 가기(#11994) | 게이트를 거치지 않은 메시지가 LADO 워커에 들어간다 | `authorizeLadoMessage`·`authorizeLadoSameAgentSwitch` | `service/chat` `TestLadoGateRefusesSwitchAndContinueBeforeTheTurnStops` |
| Codex 목표(#11232) | 목표가 작업 지시로 워커에 들어간다 | `authorizeLadoGoal` | `TestLadoGateRefusesAGoalBeforeTheAgentWorksOnIt` |
| 미리 띄운 작업 에이전트(#11816) | 승인 전에 에이전트가 시작된다 | `ladoRefusesEarlyTaskAgent` | `session_manager` `TestLadoGateKeepsAPreparedTaskFromStartingItsAgentEarly` |
| 데스크톱 종료 뒤 재개(#10008) | 멈춘 LADO 세션이 다시 시작된다 | `authorizeLadoRestore` | `TestLadoGateKeepsTheResumeAfterQuitSweepFromRestartingAStoppedSession` |
| 데스크톱 직접 경로 두 개 | 서명 없는 사람 입력이 지나간다 | `ladopresence/desktop.go` `DirectSession` 에 `switch-and-continue`·`goal` | `ladopresence` `TestDirectSession` |

나머지 새 경로(MCP over HTTP, cloud walled session, `spawn --host`, 세션 이동, 서비스 키 subagent, 관리자 병합, 첨부를 단 `ao send`·`ao spawn` 등)는 기존 게이트를 지나는 것을 확인했고 코드는 바꾸지 않았다. 전체 목록은 upstream-sync.md "#130 뒤 LADO 게이트 밖 경로 (#138)" 절의 #251 목록에, 확인 명령은 점검표 117행에 있다.

### 6.10 첨부 폴더 숨김 — upstream 으로 대체

- **upstream**: `attachmentstore/agent_text.go` 의 `ignoreWorkspaceAttachments` 가 세션 폴더의 첨부 폴더에 `.gitignore` 를 쓴다.
- **결정**: 5.8 에서 포크가 더한 `lado_ignore.go` 와 같은 일이라 지웠다(R7 대체). `lado_ignore_test.go` 는 `worktree_dirty` 회귀 확인으로 남았다.

### 6.11 후속

- 5.10 의 첫 항목(오케스트레이터 V2 의 LADO 지원, LADO 프로젝트의 subagent)은 여전히 정하지 않았다.
- 채팅 훅(6.1)은 upstream 이 채팅 훅 목록을 다시 바꾸면 오류 없이 빗나갈 수 있다. 다음 동기화에서 `hooks.go` 의 Chat 분기가 `ladoChatHooks` 를 부르는지 먼저 본다.
## 통합 검수 (1~4절, #140)

세 파트(watch·session·notify)는 따로 돌았다. 통합 워커가 병합 결과를 계획과 서로 맞춰 본 결과는 다음과 같다.

- 이름·API: `ladowatch.Moves`·`Conversations.TurnByID`, `ladonotify.Webhook`·`webhook.Dispatcher.LadoNotice`, `ladoKeepsSkillsOut` 가 계획의 이름 그대로이고, 배선 단언과 맞는다.
- 겹침: ladowatch 한도 기록(watch)이 쓰는 알림은 store 의 CreatedAt 메우기(notify)를 지나고, 웹훅 id 커서(notify)를 거친다. 두 파트의 가정이 맞물린다.
- 중복 helper·같은 일을 두 번 하는 코드는 없다. 리셋 추정은 `readLimit` 한 곳에서만 `parseLimit` 을 부른다.
- 파트 경로 밖 변경은 없다.
- 고친 모순은 없다.

## 후속 (1~4절)

- [#161](https://github.com/LJY981008/agent-orchestrator-fork/issues/161) — 반영함: 이동 설정이 켜져 있고 다른 계정에 여유가 있으면 새 워커·계획 워커를 그 계정으로 바로 시작한다(1.4 절, `ladowatch.LaunchAccount`).
- [#162](https://github.com/LJY981008/agent-orchestrator-fork/issues/162) — 반영함: Connectors 탭이 채택 서버와 도구별 차이를 보이고 채택은 로컬 설정으로 보낸다. 원격 MCP 로그인은 복사하지 않고 원래 로그인 폴더를 함께 쓰며, Linux 에서 린 홈에 닿음을 확인했다. macOS·Windows·Codex 는 확인하지 못함(3.1절).
- #129 — 반영함: Ask 탭이 upstream Workers 목록을 재사용한다(4절, ADR 0019).
- 정하지 않은 것: LADO 알림을 휴대폰 push 에도 보낼지(이번에는 웹훅만).
