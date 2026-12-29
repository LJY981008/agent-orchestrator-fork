# bypass 세션에서 승인을 묻는 원인 조사 (#196 단계 1)

이슈 #196 은 2026-12-01~16 에 Ask 탭에 쌓인 승인 66건 가운데 46건이 bypass-permissions 세션에서 나왔다고 적었다. 이 문서는 그 원인을 가설 H1~H4 로 나눠 확인한 결과다.

- 경로는 따로 적지 않으면 `backend/internal/` 아래다. 줄 번호는 #196 routine-core 브랜치(main `36aaa2b428` 기준)다.
- 프로젝트 이름은 가렸다. 승인이 나온 세 외부 프로젝트를 A·B·C 로, 이 저장소를 `fork` 로 적는다. 세션 이름도 같은 글자로 바꿨다(예: `A-1571`).
- 데이터는 실제 DB(`~/.ao/data/ao.db`)를 **읽기 전용**(`mode=ro`)으로 읽었다. 쓰기는 하지 않았다.

## 결론

- **"bypass 세션에서 46건"은 대부분 잘못 붙은 이름표다.** 승인이 나온 그 시점의 실제 ACP 모드는 bypass 가 아니었다.
  - 46건 가운데 41건은 실행 워커 8개에서 나왔다. 8개 모두 **accept-edits 로 시작했다.** 계획이 `permission_ceiling: accept-edits` 를 적어 스냅숏의 `agent.permissionMode` 가 accept-edits 였다. 세션 행(`sessions.session_permissions`)도 accept-edits 다.
  - 대화 행(`conversations.approval_mode`)만 나중에 bypass-permissions 로 바뀌었다. 이 값은 "다음 턴" 설정이다. 그런데 실행 워커는 지시문 하나를 긴 턴 하나로 끝낸다. 8개 모두 턴이 1개다. 그래서 bypass 는 한 번도 적용되지 않았다.
  - 나머지 5건은 실행 워커가 아니라 프로젝트 A 의 오케스트레이터 채팅(프로젝트 범위 대화)에서 나왔다. 이 대화는 이 계획의 범위 밖이다. 원인은 미확정이다(아래 H1 참고).
- **진짜 bypass 로 시작한 실행 워커는 묻지 않았다.** 12월에 세션도 대화도 bypass-permissions 인 LADO 실행 대화가 460개 있다. 이들에서 나온 승인은 0건이다.
- **통합 단계 22 결정:** `acp/conversation.go` 와 `service/ladosetup/home.go` 는 고치지 않는다.
  - applyTurnSettings 는 턴마다 저장된 모드를 그대로 적용한다. 모드를 뒤집지 않는다(H1 아님).
  - LADO 홈 설정에 ask 규칙이 없다(H3 아님).
  - accept-edits·auto 로 도는 실행 워커의 승인은 #196 의 자동 허용(`ladoroutine`)이 줄인다.
  - 후속 과제(이 계획 밖): 턴 도중에 승인 모드를 바꾸면 "다음 턴부터"라는 것을 Chat 화면이 알려 주지 않는다. 실행 워커는 다음 턴이 거의 없어 바꾼 모드가 끝내 적용되지 않는다. 화면 안내나 즉시 적용(ACP `session/set_mode` 를 턴 도중에 보냄)은 upstream 동작을 바꾸므로 따로 이슈로 다룬다.

## 66건의 모드 분포

| 대화 행 모드 | 세션 행 모드 | 실제 턴 모드 | 대화 수 | 승인 수 |
| --- | --- | --- | --- | --- |
| bypass-permissions | accept-edits | accept-edits (턴 1개, 바뀐 값은 적용 안 됨) | 8 (A 3·B 2·C 3) | 41 |
| bypass-permissions | 없음(프로젝트 채팅) | 미확정 | 1 | 5 |
| accept-edits | accept-edits | accept-edits | 1 | 11 |
| auto | auto | auto (Claude Code 의 auto 판정이 물음) | 7 | 9 |
| **합계** | | | **17** | **66** |

실행 워커 8개: `A-1378`(1)·`A-1571`(16)·`A-1620`(8)·`B-1050`(1)·`B-1069`(8)·`C-60`(1)·`C-78`(3)·`C-79`(3). 괄호는 승인 수다.

같은 기간의 LADO 실행 대화 전체(세션의 `client_request_id` 가 `lado:lado-queue-` 로 시작):

| 대화 행 모드 | 세션 행 모드 | 대화 수 | 그중 승인이 나온 대화 |
| --- | --- | --- | --- |
| bypass-permissions | bypass-permissions | 460 | 0 |
| bypass-permissions | accept-edits | 8 | 8 |
| auto | auto | 139 | 7 |
| accept-edits | accept-edits | 1 | 1 |

## 가설별 확인

### H1 모드 뒤집힘 — 아님 (실행 워커), 미확정 (프로젝트 채팅 5건)

**가설.** `acp/conversation.go` applyTurnSettings 가 턴마다 모드를 다시 적용하면서 bypass 를 낮은 모드로 되돌린다.

**확인 방법.**

1. 코드를 읽었다.
   - 턴은 `SendTurn`(`adapters/chatdriver/acp/conversation.go:716`)에서 시작한다. 이때 `applyTurnSettings`(`:733` 호출, `:945` 정의)가 `msg.Settings.Approval` 을 `session/set_mode` 로 보낸다.
   - 그 값은 컨트롤러가 저장한 대화 설정이다(`service/chat/controller.go:2087` turnSettings → `Approval: current.ApprovalMode`).
   - 화면의 승인 모드 선택은 `PATCH /api/v1/sessions/{id}/conversation/settings` 를 부른다(`frontend/src/renderer/hooks/useConversation.ts:1814`). 이것은 `service/chat/service.go:3359` SetTurnSettings → `controller.go:2076` SetSettings 로 **기록만** 한다. 함수 주석도 "the running turn keeps whatever it was dispatched with, and the choice takes effect on the next one" 이다.
   - LADO 게이트 clamp(`service/ladogate/gate.go:431`)는 규칙 상한보다 높은 값만 내린다. 이 실행들의 규칙 상한은 bypass-permissions 라 clamp 가 일어나지 않았다.
   - 뒤집는 코드는 auto 를 제공하지 않는 모델에서 auto → default 로 내리는 한 곳뿐이다(`conversation.go` applyTurnSettings 안). bypass 는 건드리지 않는다.
2. DB 를 읽었다.
   - 실행 워커 8개 모두 `sessions.session_permissions = accept-edits` 다. 스냅숏(`lado_policy_snapshots.snapshot_json`)도 `agent.permissionMode = accept-edits`, `permissionCeiling = bypass-permissions` 다. 실행 워커는 `ladoqueue/dispatch.go:354` stageAgentConfig 로 `agent.permissionMode` 를 받아 시작한다. 계획이 상한을 적으면 그 값이다(`ladopolicy/resolve.go:300` taskMode).
   - 8개 모두 `turn.started` 가 1개다. 승인은 그 한 턴 안에 있다(예: `A-1571` 은 02:33:00 턴 시작, 승인 02:33:07~03:17:18 16건).
   - `A-1378` 은 턴 시작 5초 뒤에 `cd … && grep …` 읽기 명령으로 승인을 물었다. bypass 는 Bash 를 묻지 않는다. 같은 시기 진짜 bypass 실행 460개도 묻지 않았다. 그러므로 그 턴은 accept-edits 였다.
   - 대화 행이 언제 bypass 로 바뀌었는지는 남아 있지 않다. 데몬 로그(`daemon.log*`)는 2026-12-17 부터만 있다. 턴별 모드를 담는 표도 없다(`conversation_turns` 에 모드 열 없음). 사람이 Ask 를 보고 화면에서 bypass 로 바꾼 것으로 보이지만 확인하지 못했다.
3. 프로젝트 A 의 오케스트레이터 채팅(5건).
   - 대화 행은 bypass-permissions, 턴 3,558개다. claude-in-chrome MCP 도구 호출 9,548건 가운데 승인이 나온 것은 2026-12-10 00:34~00:35 한 턴의 5건뿐이다.
   - 앞 턴(00:24)과 뒤 턴(00:36)은 같은 도구를 승인 없이 썼다. ACP 호스트 재시작(`controller.state`·`mcp.servers` 이벤트)도 없었다. 그 한 턴만 다른 모드로 돈 것으로 보인다. 그러나 턴별 모드 기록도 그날 로그도 없어 **미확정**이다. 오케스트레이터 승인 정책은 이 계획의 범위 밖이다.

**결과.** 실행 워커에서는 **아님**. 모드가 뒤집힌 것이 아니라, 처음부터 accept-edits 였고 바꾼 값이 다음 턴을 기다리다 적용되지 않았다. 프로젝트 채팅 5건은 **미확정**.

**재현 명령.**

```sh
# 승인이 나온 대화마다 대화 행 모드·세션 행 모드·턴 수·승인 수
python3 - <<'EOF'
import sqlite3
c = sqlite3.connect("file:" + __import__("os").path.expanduser("~/.ao/data/ao.db") + "?mode=ro", uri=True)
for cid, sid, mode, perm in c.execute("""
    select distinct c.id, c.session_id, c.approval_mode, s.session_permissions
    from conversation_activities a join conversations c on c.id = a.conversation_id
    left join sessions s on s.id = c.session_id
    where a.kind = 'approval' and a.created_at >= '2026-12-01' and a.created_at < '2026-12-17'"""):
    turns = c.execute("select count(*) from conversation_provider_events where conversation_id=? and method='turn.started'", (cid,)).fetchone()[0]
    asks = c.execute("select count(*) from conversation_provider_events where conversation_id=? and method='approval.requested'", (cid,)).fetchone()[0]
    print(sid, mode, perm, "turns", turns, "approvals", asks)
EOF

# LADO 실행 대화 전체의 모드 짝
sqlite3 "file:$HOME/.ao/data/ao.db?mode=ro" "
  select c.approval_mode, s.session_permissions, count(*)
  from conversations c join sessions s on s.id = c.session_id
  where s.client_request_id like 'lado:lado-queue-%' and c.created_at >= '2026-12-01'
  group by 1, 2"
```

랩 재현(아직 돌리지 않음, 통합 때 선택): 격리 데몬(노트 lab-real-chat-session-check)에서 계획 상한 accept-edits 로 실행 워커를 띄운다. 첫 승인이 뜬 뒤 화면에서 bypass 로 바꾼다. 같은 턴의 다음 Bash 명령(`npm test`)이 다시 승인을 묻는지 본다. 기대: 묻는다. 대화 행은 bypass 로 바뀌지만 그 턴은 accept-edits 로 계속된다.

### H2 bypass 미제공·clamp — 아님

**가설.** ACP 세션이 bypassPermissions 모드를 제공하지 않아 default 로 떨어지거나, LADO 게이트가 bypass 를 낮춘다.

**확인 방법.**

- 진짜 bypass 실행 460개가 승인 0건이다. Claude Code 가 bypassPermissions 를 제공하지 않았다면 이들도 물었을 것이다. 또 applyTurnSettings 는 제공되지 않은 모드에 대해 default 로 떨어뜨리는 경로가 auto 에만 있다. bypass 를 제공하지 않으면 `session/set_mode` 가 오류를 내고 턴이 실패한다.
- 게이트 clamp 는 스냅숏의 `permissionCeiling` 보다 높을 때만 내린다(`service/ladogate/gate.go:431`, `:555` aboveCeiling). 8개 실행의 상한은 bypass-permissions 였다. 시작 모드 accept-edits 는 clamp 가 아니라 계획이 고른 값이다(`ladopolicy/resolve.go:300` taskMode 는 계획 값이 상한 이하면 그대로 쓴다).

**결과.** 아님.

**재현 명령.**

```sh
# 실행 워커의 스냅숏: 시작 모드와 상한
sqlite3 "file:$HOME/.ao/data/ao.db?mode=ro" "
  select q.dispatched_session_id,
         json_extract(p.snapshot_json, '$.agent.permissionMode'),
         json_extract(p.snapshot_json, '$.permissionCeiling')
  from lado_queue_entries q join lado_policy_snapshots p on p.id = q.policy_snapshot_id
  where q.dispatched_session_id in ('<세션 id>', '<세션 id>')"
```

### H3 Claude Code 자체의 bypass 예외·사용자 훅의 ask — 아님 (이 데이터에서)

**가설.** bypass 에서도 Claude Code 가 보호 디렉터리(.git·.claude 등) 쓰기를 묻거나, 사용자·LADO 훅이 `ask` 를 돌려준다.

**확인 방법.**

- 41건 실행 워커 승인의 명령을 모두 보았다. 대상은 읽기·빌드·테스트·ao 명령·CI 조회 curl·커밋 등이다. `.git`·`.claude` 안 파일 쓰기는 없다.
- LADO 훅은 `deny` 만 돌려준다(push guard 등, 노트 worker-permission-mode-map). `internal/cli` 에서 `"ask"` 를 내는 곳은 Cursor 권한 훅(`cli/hooks.go:1204`)뿐이다.
- 스냅숏에 든 claude-code `permissions` 설정 항목(LADO 셋업)은 `allow`·`additionalDirectories` 만 있고 `ask` 가 없다.
- #187 이후 LADO 워커는 린 홈으로 떠서 개인 `~/.claude` 훅을 물려받지 않는다.
- 진짜 bypass 실행 460개가 승인 0건이므로, 이 기간에 bypass 예외가 승인을 만든 사례는 없다.

**결과.** 이 데이터에서는 아님. Claude Code 의 보호 디렉터리 예외 자체는 남아 있으므로, bypass 워커가 `.git`·`.claude` 를 쓰면 물을 수 있다. 이것은 의도된 동작으로 두고 자동 허용 목록에도 넣지 않는다.

**재현 명령.**

```sh
# LADO 셋업의 claude-code permissions 항목에 ask 규칙이 있는지
python3 -c "
import json, sys
d = json.load(open(sys.argv[1]))
print(sorted(d.get('permissions', d).keys()))
" ~/.ao/data/lado/blobs/<sha256 앞 2자>/<sha256>
grep -rn '"ask"' backend/internal/cli/*.go | grep -v _test
```

### H4 Codex — 아님 (코드), 데이터 없음

**가설.** bypass 로 띄운 Codex 가 approval policy·sandbox 인자 때문에 묻는다.

**확인 방법.**

- 66건은 모두 Claude Code(ACP) 승인이다. 12월 LADO 실행 대화 608개도 모두 claude-code 다. Codex 승인 데이터는 없다.
- 코드: `adapters/chatdriver/codexappserver/driver.go:853` approvalSettings 는 accept-edits·auto 를 `on-request` + `workspace-write` 로, 그 밖(bypass 포함)을 `never` + `danger-full-access` 로 보낸다. 읽기 전용은 `never` + `read-only` 다(`:892` launchApprovalSettings). bypass Codex 는 승인을 묻지 않는다.
- accept-edits·auto Codex 는 `on-request` 라 묻는다. 이것은 #196 codex-policy 파트의 자동 허용이 다룬다.

**결과.** 코드상 아님. 실제 데이터는 없어 관찰로는 확인하지 못했다.

**재현 명령.**

```sh
grep -n "func approvalSettings" -A10 backend/internal/adapters/chatdriver/codexappserver/driver.go
sqlite3 "file:$HOME/.ao/data/ao.db?mode=ro" "
  select s.harness, count(*) from conversations c join sessions s on s.id = c.session_id
  where s.client_request_id like 'lado:lado-queue-%' and c.created_at >= '2026-12-01' group by 1"
```

## #196 에 주는 뜻

- 66건의 실제 원인은 "bypass 가 안 먹음"이 아니라 "실행 워커가 accept-edits·auto 로 돈다"이다. accept-edits·auto 에서 Bash 명령은 묻는다. 그래서 자동 허용 판정기(`internal/ladoroutine`)가 맞는 해법이다.
- 계획 설계자가 `permission_ceiling: accept-edits` 를 적는 일이 줄면 승인도 준다(#171 이후 양식은 "사람이 각 명령을 봐야 할 때만" 적게 한다). 이 문서의 8개 실행 계획이 상한을 적은 이유는 계획 파일이 지워져 확인하지 못했다.

## timeout 판정 (#263)

LADO 는 무거운 명령을 `ao lado heavy -- timeout 600 ./gradlew test` 처럼 시간 제한을 안쪽에 넣어 돌리라고 가르친다(#257). 자동 허용 판정기는 `timeout` 을 통째로 허용하지 않고, 언제나 안쪽 명령으로 판정한다(`backend/internal/ladoroutine/rules_timeout.go`).

- `timeout [옵션]... <시간> <명령>` 은 `<명령>` 만 썼을 때와 허용·분류·이유가 같다. 단독이든 `ao lado heavy --` 안이든 같고, 프로젝트 추가 명령도 안쪽 명령에 맞춘다. 추가 명령 `./gradlew test` 가 있으면 `timeout 600 ./gradlew test` 는 허용, `timeout 600 ./gradlew publish` 는 묻는다.
- 허용 옵션: `-s`/`--signal`, `-k`/`--kill-after`, `--foreground`, `--preserve-status`, `-v`/`--verbose`. 첫 위치 인자 뒤는 옵션으로 보지 않는다(GNU `timeout` 과 같다). 그 밖의 옵션(`--help`, 줄임 `--sig=` 포함)은 묻는다.
- 시간 형식: 시간과 `-k` 값은 숫자와 선택 단위 `s`·`m`·`h`·`d` 만 받는다(`^\d+(\.\d+)?[smhd]?$`). `inf`·`1e3`·`5x` 는 묻는다. 신호 값은 영문자·숫자·`+`·`-` 만 받는다.
- 시간·옵션 값에 변수(`$AO_SESSION_ID`)나 `$(cat <<'EOF' …)` 치환이 들어가면 묻는다. 치환의 본문은 글자 그대로 읽혀 `5` 처럼 보일 수 있기 때문이다.
- 돌릴 명령이 없으면 묻는다. 안쪽이 셸(`bash -c …`)이거나 허용 목록 밖이면 안쪽 명령의 이유로 묻는다.
- 맨 명령과 다른 꼴 두 가지: `timeout 5 cd docs` 는 묻는다(`cd` 는 셸 내장이라 `timeout` 이 실행할 수 없다). `timeout 5 FOO=1 go test` 도 묻는다(`timeout` 뒤의 `FOO=1` 은 변수 대입이 아니라 프로그램 이름이다). `CI=1 timeout 5 go test` 는 바깥 변수 검사를 그대로 받는다.
- GNU coreutils 꼴만 읽는다. Windows 의 `timeout /t 5` 는 명령을 감싸지 않는 대기 명령이라, `/t` 가 시간 형식에 맞지 않아 묻는다.
- 4겹까지만 벗긴다. `timeout` 을 다섯 번 겹치면 묻는다.
- 파이프: here-document 를 읽는 조각은 파이프로 받는 명령이 `ao` 일 때만 허용되고, 이때 받는 명령은 `timeout` 과 `ao lado heavy [--]`(`ao --dry-run` 포함)를 벗긴 안쪽으로 본다. `cat <<'EOF' | timeout 60 ao lado knowledge write …` 는 허용, `cat <<'EOF' | ao lado heavy -- head -1` 은 맨 꼴 `cat <<'EOF' | head -1` 처럼 묻는다.
- `timeout 600 ao lado heavy -- …` 처럼 차례 기다림까지 시간에 넣는 순서는 훅(`lado_heavy_guard.go`)이 거절한다. 판정기는 안쪽 명령만 본다.
