# 2026-12-08 Claude Code 2.1.339 계정 전환 질문 — 재현과 차단 (#120)

> 이슈 #120 · 승인 계획 2판(sha256 6308534c5216) · 실측 2026-12-10(KST) · 브랜치 `orchestrator/account-dialog/root`

## 요약

- **재현됨.** 다른 계정이 시작한 대화를 터미널(PTY)에서 `--resume` 하면 2.1.339(와 2.1.341)는 "This session belongs to another account" 질문을 띄우고, 기본 선택(`Exit Claude Code`)에 커서를 둔 채 사람 입력이 올 때까지 멈춘다(3분 넘게 관찰). `claude -p` 와 ACP 어댑터(SDK) 재개는 질문 없이 이어진다.
- **변수를 켜면** PTY 도 질문 없이 입력 대기로 가고, 같은 대화(같은 session id, 복사본 없음)를 현재 로그인으로 잇는다. transcript 에 기록된 시작 계정은 바뀌지 않는다. 그래서 AO 의 native id 추적 경로 (1)~(5)는 영향받지 않는다.
- **코드:** 모든 Claude Code 시작(`applyLadoSetupHome`)과 AO 리뷰어(`applyLadoReviewerEnv`)에 `CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG=1` 을 넣었다(`domain.LadoClaudeFixedLaunchEnv`).
- **넘김:** 사이드 대화는 값을 받지 못한다 → #138. 계정 한도와 upstream 자동 계정 이동의 정리 → #140(관찰만 적음).

## 랩 구성

- 바이너리: `~/.local/share/claude/versions/2.1.339`(이슈 버전)를 경로로 직접 실행. 확인용으로 2.1.341 도 같은 방식으로 실행.
- 폴더: `/tmp/lado120-lab/home` 을 `CLAUDE_CONFIG_DIR` 로(실제 `~/.claude.json` 의 복사본 + 랩 작업 폴더 신뢰 표시), 로그인은 `CLAUDE_SECURESTORAGE_CONFIG_DIR=~/.claude` 로만 닿게 했다(S01 방식, 자격 증명 복사·링크 없음). 실행기는 `env -i` 로 워커 셸의 `CLAUDE_*`·`AO_*` 변수를 모두 뺐다. tmux 는 별도 소켓 `-L lado120`.
- 계정: `ao account ls`(읽기만)에 Claude 계정은 이 컴퓨터 로그인(`device-claude`) 하나뿐이라, 계획의 대안대로 **랩 transcript 의 계정 표식만** 바꿨다. 실제 계정 폴더·로그인은 건드리지 않았다.
- 계정 표식(공개 저장소라 sha256 앞 8자리만): 현재 로그인 accountUuid `cf5489b9` / organizationUuid `6296f977`, `claude auth status --json` 의 email `54b89bac`. 바꾼 표식 accountUuid `cf4c4732` / organizationUuid `ecbad705`(가짜 UUID).

## 재현

### 바이너리 문자열 근거 (2.1.339)

코드는 바이트코드라 분기를 직접 읽을 수는 없고, 문자열 표에서 다음을 찾았다(`grep -a -b`).

- 변수 이름은 env 이름 목록에 한 번 나온다: 오프셋 98502337 `…CLAUDE_CODE_DESKTOP_WORKFLOW_LIMIT_WAITCLAUDE_CODE_DISABLE_ACCOUNT_DIALOGCLAUDE_CODE_DISABLE_ADAPTIVE_THINKING…`.
- 질문 문구(오프셋 108462747 부근): `Continue this session as` · `Continuing this conversation in a new account shares its history, including the files that Claude read, with that account. Its organization's admins may be able to read it.` · `Using ` · `Started as ` · `Continue, and don't ask again for ` · `Change login` · `Continued as the account that started it` · `Could not save the account dialog's "don't ask again" choice` · `tengu_session_owner_move_approved` · `. The original stays with `.
- 무엇을 기록·비교하나: transcript 항목 이름 `ownerAccountUuid`·`ownerOrganizationUuid`·`accountChoice`(98823540 부근), 전역 설정 키 `session_owner_profile`·`session_owner_login`·`knownAccounts`·`approvedAccountMoves`(99127916 부근), 이벤트 `tengu_session_owner_ask_shown`·`tengu_session_owner_sign_in_unreadable`.
- 실제 랩 transcript 의 첫 줄은 `{"type":"session-owner","accountUuid":…,"organizationUuid":…,"sessionId":…,"via":"login"}` 이고 턴마다 다시 쓰인다. 질문은 이 값과 현재 로그인을 비교한다(이 값만 바꿨더니 질문이 떴다).
- 문자열만으로는 변수가 켜졌을 때의 분기를 확정할 수 없었다(복사본 문구 `The original stays with` 와 `Continued as the account that started it` 가 둘 다 있다). 그래서 아래 실측으로 확정했다.

### 랩 절차

1. 대화 만들기: `cl.sh -p --model haiku 'ok 라고만 답해' --output-format json` → session id `2e0c91c4-14d1-4392-aa21-2be4500ee3b1`, 결과 `ok`, 종료 코드 0.
2. 랩 transcript 의 `session-owner` 3줄의 accountUuid·organizationUuid 를 가짜 값으로 바꿨다(원본은 랩 백업).

### (a) tmux PTY — `claude --model haiku --resume 2e0c91c4-…` (변수 없음)

09:10:5x 에 띄우고 09:11:31 에 capture-pane(email 은 `<email>` 로 가림):

```text
 ▐▛███▛█   Claude Code v2.1.339
▝▜██████▀  Haiku 5.5 · Claude Ultra
 ▝▝   ▝▝   /tmp/lado120-lab/work
❯ ok 라고만 답해
● ok
────────────────────────────────────────────────────────────────
  This session belongs to another account
  Started as    another account
  Logged in as  <email>
  ❯ Exit Claude Code
    Change login
    Copy to <email> and continue
  Enter to confirm · Esc to exit
```

- 질문 뜸: 예. 선택지는 나가기 / 로그인 변경 / `<현재 로그인>` 으로 복사하고 계속. **기본 선택은 `Exit Claude Code`** — 사람 없는 세션에서 누군가 Enter 를 보내면 세션이 끝난다.
- 멈춤: 예. 09:14:21 에도 같은 화면, 프로세스(pid 1852039) 살아 있음 — 3분 넘게 입력을 기다렸다. 안전 규칙대로 키를 보내지 않고 `tmux kill-session` 으로만 끝냈다.
- 같은 확인을 2.1.341 로 했을 때도 같은 질문(`enter to confirm · esc to exit`, 소문자만 다름).

### (b) `timeout 60 claude -p --model haiku --resume 2e0c91c4-… 'ok 라고만 답해' < /dev/null` (변수 없음)

- 출력 `ok`, stderr 없음, **종료 코드 0**, 09:11:06 → 09:11:08(2초).
- 질문 없음, 멈춤 없음. 새 transcript(복사본) 없이 같은 파일에 이어 썼고, 새로 쓴 `session-owner` 도 가짜 시작 계정(`cf4c4732`) 그대로였다. 요청은 현재 로그인으로 나갔다(`api-request-route` 의 credential 이 `login`).

### Chat(ACP) 실측

격리 데몬 대신 AO 가 배포한 ACP 런타임(`~/.ao/desktop/releases/94b3da790245/resources/acp-runtime`, `@agentclientprotocol/claude-agent-acp` 0.70.0)을 S01 처럼 직접 띄워 `initialize` → `session/resume {sessionId: 2e0c91c4-…}` → `session/prompt "ok 라고만 답해"` 를 보냈다(`CLAUDE_CODE_EXECUTABLE` = 2.1.341).

- 변수 없음: `session/resume` 성공, 돌려준 sessionId 같음, `stopReason: end_turn`, 텍스트 `ok`, 2.0초. 권한·질문 요청 없음.
- ACP(SDK) 경로는 질문을 띄우지 않는다. AO 의 activity 표시는 격리 데몬을 띄우지 않아 **미확인**이다(ACP 가 멈추지 않으므로 Chat 쪽에서 막힐 표시도 생기지 않는다).

### 판정

**불일치 재현됨(질문 화면 capture-pane 있음).** 멈추는 곳은 터미널(PTY) 세션 — 터미널 워커·오케스트레이터·LADO 계획 워커(터미널일 때)·AO 리뷰어(native resume) — 이다.

## 끈 뒤

같은 불일치 대화(`2e0c91c4-…`, 기록된 시작 계정 `cf4c4732`)에 같은 두 명령을 `CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG=1` 만 더해 다시 돌렸다.

### (a) tmux PTY — 변수 있음

15초 뒤 capture-pane: 질문 없이 입력 대기(`❯`). 질문이 없음을 확인한 뒤 `ok 라고만 답해` 를 보냈고 응답이 왔다:

```text
❯ ok 라고만 답해
  ⎿  1 agent type available
  ⎿  2 skills available
● ok
✻ Baked for 0s · done 9:14 AM
────────────────────────────────────────────────────────────────
❯
────────────────────────────────────────────────────────────────
  ⏵⏵ auto mode on (shift+tab to cycle)
```

- 질문: 없음. 멈춤: 없음(사람 입력 없이 입력 대기에 이름). 2.1.341 로도 같았다.

### (b) `-p` — 변수 있음

`timeout 60 env EXTRA_ENV=CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG=1 cl.sh -p --model haiku --resume 2e0c91c4-… 'ok 라고만 답해' < /dev/null` → 출력 `ok`, stderr 없음, **종료 코드 0**. 질문·멈춤 없음(변수 없을 때와 같음).

ACP 도 변수 있게 한 번 더: `session/resume` 같은 id, `end_turn`, `ok`, 1.7초.

### 어느 계정·어느 대화로 이어지나

- 계정: **현재 로그인**. 변수를 켠 `claude auth status --json` 의 email 해시 `54b89bac`, orgId 해시 `6296f977`(현재 로그인과 같음). 요청 route 는 모두 `login`.
- 대화: **같은 대화, session id 유지**(`2e0c91c4-…`). 모든 실행 뒤 랩 projects 폴더에는 그 파일 하나뿐이고(128줄, sessionId 1개), 복사본(새 id)은 생기지 않았다.
- transcript 의 시작 계정: `session-owner` 6줄 모두 처음 바꾼 표식(`cf4c4732`/`ecbad705`) 그대로 — 변수를 켜도 "이 대화는 A 가 시작했다"는 기록은 남고, 질문만 건너뛴다. 그래서 같은 대화를 다음에 변수 없이 열면 다시 질문이 뜬다(AO 시작은 늘 변수를 넣으므로 해당 없음).

### session id 경로별 확인

id 가 바뀌지 않으므로 아래 경로는 모두 그대로 동작한다. 코드로 짚은 근거:

1. **터미널 훅의 agentSessionId 갱신**: id 가 같아 SessionStart(resume) 훅이 보고하는 id 도 같다 — 갱신할 것이 없다. 잡힘.
2. **일반 Chat 재개의 ControllerReady**(`session_manager/chat_spawn.go` 787 부근): `metadata.ProviderConversationID = started.ProviderConversationID` — ACP 실측에서 `session/resume` 이 같은 id 를 돌려줬으므로 같은 값을 저장한다. 잡힘.
3. **가져온 대화 재개**(`chat_spawn.go` 748): id 가 다르면 `ErrChatResumeFailed` — id 가 같으므로 실패하지 않는다. (복사본이었다면 의도된 실패였을 것이다.)
4. **TUI→Chat 핸드오프**(`chat_handoff.go` 22): `transition.NativeConversationID == rec.Metadata.ProviderConversationID` 일 때만 이어짐 — 둘이 같은 id 로 남는다. 잡힘.
5. **계정 이동**(`agent_account.go` `StartAccountTransition` → `interface_transition.go`): `AccountMove()` 는 같은 `NativeConversationID` 를 새 계정으로 `startTransitionTarget` → `relaunchSessionWithPolicyAndGeneration`(터미널은 `prepareWorkspace` manager.go:4718, Chat 은 `PrepareControllerEnv`)으로 다시 띄운다. 이것이 바로 질문이 뜨는 경우(다른 계정에서 같은 transcript resume)이고, 값이 그 길목에서 들어가므로 터미널 대상도 멈추지 않는다. id 그대로라 `NativeConversationID` 가 유효하다. upstream 사용 한도 자동 이동(`service/chat/account_handoff.go` 200·299)도 같은 `StartAccountTransition` 을 부른다. 잡힘.

- **터미널 세션 포크**(`session_manager/terminal_fork.go`): 포크 시작은 `manager.go` 1823 에서 `prepareWorkspace`(→ `applyLadoSetupHome`)를 지난 뒤 같은 `env` 로 `fork.PrepareTerminal`(1890, `ForkTarget.Env: env`)을 부른다 — **길목을 지난다**. 복사한 transcript 의 `session-owner` 도 원본 그대로라, 다른 계정으로 포크해도 값 덕분에 멈추지 않는다.

결론: 결정 1 의 멈춤 조건 (가)·(나)·(다)에 해당하지 않는다 — 값을 넣어도 종료·실패하지 않고, id 가 바뀌지 않으며, 불일치를 재현했다.

## 계정 한도

- LADO 계정 한도(#92)의 지문은 transcript 가 아니라 `claude auth status --json` 의 현재 로그인(email)에서 만든다(`agentaccounts/fingerprint.go`). 변수를 켠 세션도 현재 로그인으로 요청하므로(위 실측), 지문이 가리키는 계정과 세션이 실제 쓰는 계정이 어긋나지 않는다. `account_changed` 해제(`ladowatch/accounts.go` `releaseLimits`)는 그대로 동작한다.
- `SparesSessionsBefore`(`accounts.go` 182): `account_changed`·`manual` 해제 뒤에는 해제 전에 만든 세션(`CreatedAt < ReleasedAt`)이 한도를 내도 다시 걸지 않는다. 이 규칙은 "옛 세션은 옛 로그인으로 돌 수 있다"는 가정이다. 그런데 로그인을 바꾼 뒤 재시작·resume-agent·계정 이동으로 **다시 띄운** 옛 세션은 이제 새 로그인으로 돌면서 AO 의 `CreatedAt` 은 옛날 그대로라, 그 세션이 새 계정에서 낸 한도는 기록되지 않는다. 2.1.339 이전에도 질문 없이 똑같이 이어졌으므로 이 작업이 새로 만든 어긋남은 아니고(질문이 그 세션들을 멈춰 가리던 것을 원래대로 되돌림), 2.1.339 이후 변수 없이는 그 세션들이 아예 멈춰 있었다. 정리(재시작 시각 기준 판단 등)와 upstream 자동 계정 이동과의 역할 정리는 **#140 몫**으로 관찰만 남긴다.
- 기존 동작 확인: `cd backend && go test ./internal/service/ladowatch/... ./internal/service/agentaccounts/...` 통과(바꾼 코드 없음).

## 나머지 변경

1. **도구 입력을 바꾸는 훅**: 저장소 전체에 `updatedInput` 을 내는 코드는 없다(grep 0건). AO 가 설치하는 Claude 훅(`adapters/agent/claudecode/hooks.go` `GetAgentHooks` → 워크스페이스 `.claude/settings.local.json`)은 모두 `ao hooks claude-code <event>` 이고, 출력은 `cli/hooks.go` 의 `permissionDecision`(PreToolUse deny, Artifact 안내)·`decision.behavior`(PermissionRequest)·`additionalContext`(SessionStart, PostToolUse)뿐이다. LADO 계획 워커 훅(`cli/lado_plan_worker.go`)도 `permissionDecision` 만 낸다. LADO 홈 `settings.json`(이 세션의 것)에는 `hooks` 키가 없다. 2.1.339 문구: "an action that a hook changes is refused once … Hooks that only allow or block actions aren't affected." → **AO·LADO 훅은 해당 없음.**
2. **auto mode 경고**: AO 는 프로젝트 권한 `auto`(`claudecode.go` `permissionConfigEnum`, `--permission-mode auto`)와 LADO `permission_ceiling: auto` 일 때 auto 로 띄운다. 2.1.339 문구: "Auto mode's built-in safety check ends by …", "Auto mode switched to its built-in safety check for this session", "After that, an action that a hook changes is refused once". 랩 TUI 는 `auto mode on` 으로 떴지만 이 경고는 화면에 없었다(조직·게이트웨이 조건에서만 뜨는 안내로 보인다). 경고는 정보성이고 질문이 아니라 세션을 멈추지 않는다. 후속 거리: 경고가 뜨는 조직에서 auto 상한의 LADO 워커가 승인 질문으로 바뀌는지는 그 조건의 계정으로 다시 봐야 한다.
3. **Linux 시작 조건**: 이 컴퓨터 `/proc/sys/vm/overcommit_memory` = `0`, 워커 셸 `ulimit -d` = `unlimited`, 데몬(pid 651961, `ao daemon`) `/proc/<pid>/limits` 의 Max data size·Max address space = `unlimited`. tmux 안에서 `claude --version` → `2.1.341 (Claude Code)`, 종료 코드 0. 바이너리의 allocator 가 `/proc/sys/vm/overcommit_memory` 를 읽는다(문자열 6076159). **이 컴퓨터는 해당 없음.** `vm.overcommit_memory=2` 나 작은 `ulimit -d` 서버에서는 따로 확인해야 한다(후속 거리).
4. **`applyLadoSetupHome` 을 지나지 않는 Claude 시작 — 사이드 대화**: upstream `service/chat/side.go` 는 `branchLaunchConfig`(`history.go` 1003)가 돌려준 **등록된** `StartConfig` 를 복사해(`cloneStartConfig`, side.go 534~) 시작하고 `PrepareControllerEnv` 를 부르지 않는다. 새로 띄운 Chat 의 등록 `Env` 는 `prepareWorkspace` 를 지나 값이 있지만, 재개된 Chat(`chat_spawn.go` 690~ `StartChat{Env: env, PrepareControllerEnv: …}`)은 등록 `Env` 가 `applyLadoSetupHome` 을 지나지 않고 컨트롤러만 `launchEnv` 로 뜬다. 그래서 **재개된 Chat 에서 연 사이드 대화는 값(과 LADO 설정 홈·compact window)을 받지 못한다.** 사이드 대화는 ACP 로 돌아 위 실측대로 질문 자체가 뜨지 않으므로 이 작업의 멈춤 위험은 없다. 이 길은 LADO 게이트 밖 시작이라 **#138 로 넘긴다.** 터미널 세션 포크는 3단계에서 길목을 지나는 것으로 확인돼 넘길 것이 없다.

## 바꾼 것

- `backend/internal/domain/lado_account_dialog.go`: `LadoClaudeAccountDialogEnv`, `LadoClaudeFixedLaunchEnv(harness)`(Claude Code 만 `{변수: "1"}`, 아니면 nil, 매번 새 map).
- `backend/internal/session_manager/lado_setup_home.go`: '훅 셋 nil' 조기 반환 바로 뒤, `getRecord` 앞에서 `setProtectedEnv` 로 넣는다(기록을 못 읽어도 값은 있다). 훅이 하나도 없는 Manager(upstream 테스트)는 그대로다.
- `backend/internal/review/lado_env.go`: `applyLadoReviewerEnv` 가 env nil 검사 뒤, 소스 nil·오류 반환 앞에서 고정 값을 넣는다(Windows 대소문자 접기는 `setLadoReviewerValues` 로 묶음).
- 테스트: `domain` `TestLadoClaudeFixedLaunchEnv`; `session_manager` `TestApplyLadoSetupHomeAccountDialog{TerminalStart,ChatResume,AgentSwitch,MissingRecord,OverridesProjectEnv,NotForCodex}`; `review` `TestLadoReviewerEnvAccountDialog{Claude,WithoutSource,SourceError,NotForCodex}`. 코드 변경을 빼고 돌리면 Codex 대조 두 개를 뺀 8개가 실패하는 것을 확인했다.
- `docs/LJY-PRD/TDD.md`: §1.2 `review/launcher.go`·`lado_setup_home.go` 행, §5.7 Account dialog 문단.

## 랩에서 생긴 일

- 2.1.339 를 PTY 로 띄운 실행(09:14)에서 Claude 자동 업데이트가 돌아, 실제 설치에 `~/.local/share/claude/versions/2.1.341` 이 생기고 `~/.local/bin/claude` 링크가 2.1.340 → 2.1.341 로 바뀌었다(09:14:49). 개발자의 일상 Claude 도 시작할 때 같은 자동 업데이트를 하므로 되돌리지 않았고, 그 뒤 랩 실행기에는 `DISABLE_AUTOUPDATER=1` 을 넣었다. AO 데몬이 캐시한 경로(`~/.local/bin/claude`)는 그대로라 시작에는 영향이 없다. 2.1.341 에서도 질문과 변수 동작이 같음을 확인했다.
- 실제 `~/.claude`·`~/.claude.json`·`~/.ao` 데이터와 로그인은 바꾸지 않았다. 질문 화면에는 키를 보내지 않았다.
