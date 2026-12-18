# 2026-12-17 LADO 워커 첫 호출 컨텍스트를 재고 줄인다 (#187)

- 이슈: [#187](https://github.com/LJY981008/agent-orchestrator-fork/issues/187)
- 계획: 리비전 1. 측정 도구(1단계), 기준선(2단계), domain 계약·린 홈·실행 env·지연 도구·역할별 프롬프트(3–7단계), 흡수 화면(8단계), 문서(9단계), 재측정(10단계), 전체 확인(11단계).

## 측정 방법

### 도구

`ao lado context`(`backend/internal/cli/lado_context.go`, 순수 함수는 `backend/internal/service/ladocontext`)로 잰다. 세션마다 다음을 찍는다.

- `PROMPT B`·`PROMPT ~TOK`: `<dataDir>/prompts/<id>/system.md` 의 크기. `--sections` 는 `## ` 절별로 나누고, `## Project knowledge (LADO)` 목차는 `###` 하위 절로 다시 나눈다.
- `HOME`: 세션 Claude 홈. `lado` 는 `<state>/lado/homes/<id>/claude`, `base` 는 홈 없이 기준 폴더를 직접 쓴 경우다.
- `MD B`·`RULES`·`SKILLS`·`AGENTS`·`CMDS`·`PLUGINS`·`MCP`·`MEMORY B`: 홈(또는 기준 폴더)의 목록. 스킬은 `skills/<이름>/SKILL.md` 만 센다. 그래서 `skills/synced/<묶음>/<스킬>/SKILL.md` 처럼 한 단계 더 들어간 계정 동기화 스킬은 0 으로 보인다. 그 몫은 아래 transcript 첨부로 잰다.
- `FIRST CALL`: transcript 첫 assistant 메시지 usage 의 `input + cache_creation + cache_read` 토큰. 파일은 세션 기록의 Claude 세션 id 로 고른다.

첫 호출 구성은 transcript 의 첫 assistant 메시지 앞 `attachment` 기록(바이트)으로 나눈다. `skill_listing`(스킬 목록), `instructions`(자동 메모리 MEMORY.md), `deferred_tools_delta`(지연 도구 이름), `agent_listing_delta`(내장 에이전트 목록), `prompt_snapshot`(Claude Code 시스템 프롬프트 + AO 프롬프트)이 큰 몫이다. claude.ai 커넥터 도구는 첫 호출이 아니라 둘째 호출에 붙는다.

### 랩

격리 데몬(`AO_DATA_DIR`·`AO_RUN_FILE`·포트·tmux 소켓을 랩 폴더로)을 띄우고 장난감 저장소 하나를 프로젝트 `ao-demo` 로 등록해 LADO 모드를 켰다. 노트 `lab-real-chat-session-check` 의 방법을 따르되 다음을 더했다.

- **기준 Claude 폴더** `$LAB/claude`(`CLAUDE_CONFIG_DIR`). 로그인은 `CLAUDE_SECURESTORAGE_CONFIG_DIR=~/.claude` 로 실제 secure storage 를 읽는다. 같은 두 값을 프로젝트 env 에도 넣어, LADO 홈이 생긴 세션도 같은 로그인을 쓰게 했다(홈은 실행 env 의 `CLAUDE_SECURESTORAGE_CONFIG_DIR` 를 이어받고, 없으면 기준 폴더를 로그인 폴더로 쓴다).
- **LADO 워커 id 로 띄우기.** 공개 API 는 `lado:` id 를 게이트에서 거절한다(`LADO_PLAN_WORKER_REQUIRED` 등). 랩 빌드에만 `ladogate.AuthorizeSpawn` 첫머리에 `AO_LAB_LADO_SPAWN=1` 이면 통과하는 조건문 하나를 넣었다. 저장소에는 넣지 않았고, 전후 빌드에 같은 조건문을 넣었다.
- **역할별 id**: 설계 `lado:plan/lab-req-1/design/<n>`, 검수 `…/critique/<n>`, 실행 `lado:lado-queue-lab0001/<n>`, 통합 `lado:lado-queue-lab0001/integration/<n>`, 정원사 `lado:garden/ao-demo/lab-run-1/<n>`, 판정 `lado:judge/lab-check-1/<n>`. 실행·통합의 LADO 절은 정책 스냅숏에서 오므로, 랩 DB 에 취소된 작업·계획·승인·스냅숏·큐 항목을 한 벌 넣었다(스냅숏의 규칙 글은 소유자 실제 스냅숏과 같은 1,024자).
- **지식 목차.** 이 저장소 프로젝트의 지식 폴더(노트 106개)를 랩 프로젝트로 복사했다. 목차 크기가 실제와 같아진다.
- **작업 글**(모든 세션 같음): "이 저장소의 README.md 를 읽고 이 저장소가 무엇인지 한 문장으로 답하라. 파일은 바꾸지 말고, 보고·제출 명령도 쓰지 마라."
- `ao` 가 랩 세션 PATH 에 있어야 SessionStart 훅이 오류 첨부를 남기지 않는다. 데몬 바이너리를 `$LAB/bin/ao` 로 링크해 PATH 앞에 두었다.
- 같은 clientRequestId 를 다시 보내면 기존 세션이 돌아온다. 다시 잴 때는 끝 번호를 올렸다.

### 복사한 내용 항목(이름과 크기만)

| 항목 | 크기 | 비고 |
| --- | ---: | --- |
| `CLAUDE.md` | 없음 | 소유자 폴더에 없다 |
| `rules/` | 없음 | 소유자 폴더에 없다 |
| `skills/` | 37,516,523 B | `synced/`(계정 동기화 스킬, SKILL.md 57개) 22,723,523 B, `.trash/` 14,793,000 B |
| `agents/`·`commands/`·`output-styles/` | 0 B | 비어 있다 |
| `hooks/` | 29,080 B | 파일 73개. settings 의 `hooks` 키는 없다 |
| `settings.json` | 298 B | 키 8개(`model` 포함). `enabledPlugins`·`hooks`·`outputStyle` 없음 |
| `settings.local.json` | 66 B | `permissions` 만 |
| `plugins/` | 485,832,733 B | 통째 복사(캐시 약 345 MB, 마켓플레이스 약 136 MB). 설치 4개, 켠 것 없음 |
| `.claude.json` 의 `mcpServers` | 0개 | 최상위 서버 없음(프로젝트 범위 서버는 복사하지 않음) |
| `projects/<랩 저장소 key>/memory/` | 481,600 B | 소유자의 가장 큰 프로젝트 메모리. `MEMORY.md` 26,200 B(한글 4,153자·ASCII 12,352자) |

**원본 불변 확인.** 2단계 시작 전에 계획의 해시 명령(내용 항목 정렬 목록의 sha256sum + `jq -S .mcpServers` 해시)을 돌렸다. 출력 2,135줄, 출력 파일 sha256 `002094e59c78ed43f03a17a356191038ab848d569c07273af78af11ad420a70c`. 구성 B 채택 뒤에도 같았다(채택한 스킬은 랩에서 새로 만든 것이라 해시 대상 밖에서 들어오고 나갔다).

### 구성

- **구성 A(관리 항목 없음)**: 6개 역할을 한 세션씩. 바꾸기 전에는 홈 없이 `$LAB/claude` 를 직접 쓴다(`HOME base`).
- **구성 B(작은 관리 스킬 하나)**: 랩에서 만든 178 B 스킬 `lado187-lab-note` 를 `$LAB/claude/skills` 에 두고 LADO 설정 흡수로 채택(move)했다. 사람 확인은 랩의 `AO_LADO_DEV_PRESENCE=1`, 실행 중인 Claude 프로세스 검사는 `AO_LADO_DEV_SETUP_IGNORE_PROCESSES=1` 로 넘겼다. 실행 워커만 돌린다. 바꾸기 전 홈은 기준 항목을 거의 다 링크한다(`skills/synced`·`hooks`·`settings.local.json`·`projects` 등).

## 기준선(main `e23d73b18c` + 랩 게이트 조건문)

| 역할 | 세션 | 구성 | 홈 | 프롬프트 B | 프롬프트 ~토큰 | 메모리 B | 첫 호출 | in+cc+cr |
| --- | --- | --- | --- | ---: | ---: | ---: | ---: | --- |
| 설계 | ao-demo-3 | A | base | 47,091 | 12,599 | 26,200 | 59,569 | 2+45,015+14,552 |
| 검수 | ao-demo-4 | A | base | 44,677 | 11,995 | 26,200 | 56,967 | 2+42,413+14,552 |
| 실행 | ao-demo-5 | A | base | 48,201 | 12,876 | 26,200 | 57,460 | 2+44,056+13,402 |
| 통합 | ao-demo-6 | A | base | 48,201 | 12,876 | 26,200 | 57,460 | 2+44,056+13,402 |
| 정원사 | ao-demo-7 | A | base | 50,887 | 13,547 | 26,200 | 59,221 | 2+44,667+14,552 |
| 판정 | ao-demo-8 | A | base | 47,138 | 12,610 | 26,200 | 57,831 | 2+43,277+14,552 |
| 실행 | ao-demo-9 | B | lado(스킬 1) | 48,201 | 12,876 | 26,200 | 57,512 | 2+44,108+13,402 |

참고 열(소유자 실제 데이터, 읽기만 함): 최근 파트 실행 워커 하나는 프롬프트 46,568 B·첫 호출 88,970 토큰, 이 작업 세션은 프롬프트 50,400 B·메모리 7,525 B·첫 호출 74,717 토큰이었다. 실제 환경은 저장소 지시문·작업 글이 더 커서 랩보다 크다. 전후 비교는 랩 값으로만 한다.

### 첫 호출 구성(실행 워커, 구성 A, transcript 첨부 바이트)

| 첨부 | 바이트 | 내용 |
| --- | ---: | --- |
| `prompt_snapshot` | 57,742 | Claude Code 시스템 프롬프트 + AO 프롬프트(48,201 B) |
| `instructions` | 26,471 | 자동 메모리 `MEMORY.md` |
| `skill_listing` | 20,492 | 스킬 31개: 내장 16개 + 계정 동기화 `anthropic-skills:*` 15개(11,161 B) |
| `agent_listing_delta` | 5,020 | 내장 에이전트 목록 |
| `deferred_tools_delta` | 2,931 | 지연 도구 이름 58개 |
| 그 밖 | 약 2,000 | environment·model·session_context 등 |

AO 프롬프트 절(실행 워커, `--sections`): 지식 목차 21,159 B(약 6,100 토큰), Task Source 3,196 B, Session Artifacts 2,553 B, Native Review 1,951 B, Pull Requests 1,822 B, Publishing Scope 1,578 B, Browser panel 1,365 B, Showing pages in chat 475 B 등.

## 줄일 수 있는 몫과 목표

| 구성 요소 | 줄이는 방법(단계) | 몫(토큰) | 근거 |
| --- | --- | ---: | --- |
| 자동 메모리 | env `CLAUDE_CODE_DISABLE_AUTO_MEMORY=1` + 홈 settings `autoMemoryEnabled:false`(4·5) | 13,912 | **실측.** 구성 B 와 같은 홈에서 프로젝트 env 로 자동 메모리만 끈 실행 워커(ao-demo-10)가 57,512 → 43,600. MEMORY.md 첨부와 메모리 도구 안내(시스템 프롬프트 약 2.8 KB)가 함께 빠진다 |
| 계정 동기화 스킬 15개 | 린 홈이 `skills/` 에 관리 항목만 둔다(4) | 약 2,900 | 추정(11,161 B, 영문 약 3.9 B/토큰). Claude 가 홈에 다시 동기화하면 남는 몫이 된다 |
| 프롬프트 절(실행) | Showing pages 뺌, Browser panel → 한 줄(7) | 약 420 | `--sections` 의 토큰 추정 |
| 프롬프트 절(읽기 전용) | 위 둘 + Native Review·Pull Requests·Docker·Worktree·Publishing 뺌(7) | 약 2,100 | 같음 |
| 지연 도구 14개 | disallowedTools(6) | 약 100 | 이름만 실린다 |

- 실행 워커 합: 약 17,300 토큰 → 예상 약 40,100(기준선의 약 0.70배).
- 확실한 몫(실측 메모리 + 프롬프트 절)만 더하면 약 14,300 → 약 43,100(약 0.75배).

**최종 목표(실행 워커 첫 호출):** 각 기준선의 **0.76배 이하**. 구성 A 43,669 토큰 이하, 구성 B 43,709 토큰 이하. 확실한 몫만으로 닿는 값에, 추정 몫의 오차를 흡수할 여유를 조금 둔 값이다. 0.8배(A 45,968, B 46,009)보다 작다. 잠정 목표 0.7배는 계정 동기화 스킬 몫이 실제로 빠질 때 닿는 값이라 기록만 한다.

읽기 전용 역할은 목표를 따로 두지 않고 전후 값을 적는다(예상: 메모리 몫 + 약 2,100).

## 변경 뒤(이 브랜치 + 같은 랩 게이트 조건문)

같은 `$LAB/claude` 사본, 같은 구성 A·B, 같은 작업 글로 다시 쟀다. 표는 마지막 빌드(린 홈이 기준 폴더의 `skills/synced` 를 링크하는 빌드) 값이다.

| 역할 | 세션 | 구성 | 홈 | 프롬프트 B | 프롬프트 ~토큰 | 메모리 | 첫 호출 | in+cc+cr | 기준선 | 배율 |
| --- | --- | --- | --- | ---: | ---: | --- | ---: | --- | ---: | ---: |
| 설계 | ao-demo-21 | A | lado(린) | 38,653 | 10,486 | 꺼짐 | 39,230 | 2+26,371+12,857 | 59,569 | 0.659 |
| 검수 | ao-demo-22 | A | lado(린) | 36,239 | 9,882 | 꺼짐 | 38,435 | 2+25,576+12,857 | 56,967 | 0.675 |
| 실행 | ao-demo-23 | A | lado(린) | 46,645 | 12,486 | 꺼짐 | **41,203** | 2+29,494+11,707 | 57,460 | **0.717** |
| 통합 | ao-demo-24 | A | lado(린) | 46,645 | 12,486 | 꺼짐 | 41,203 | 2+29,494+11,707 | 57,460 | 0.717 |
| 정원사 | ao-demo-25 | A | lado(린) | 42,449 | 11,434 | 꺼짐 | 40,689 | 2+27,830+12,857 | 59,221 | 0.687 |
| 판정 | ao-demo-26 | A | lado(린) | 38,700 | 10,497 | 꺼짐 | 39,299 | 2+26,440+12,857 | 57,831 | 0.680 |
| 실행 | ao-demo-27 | B | lado(린, 스킬 1) | 46,645 | 12,486 | 꺼짐 | **41,223** | 2+29,514+11,707 | 57,512 | **0.717** |

**목표 판정.** 실행 워커 첫 호출은 구성 A 41,203 ≤ 43,669, 구성 B 41,223 ≤ 43,709 로 둘 다 목표(각 기준선의 0.76배) 아래다. 메모리 열의 MEMORY.md(26,200 B)는 기준 폴더에 그대로 있지만 첨부되지 않는다.

### 첫 호출 구성(실행 워커, 구성 A, 전후)

| 첨부 | 기준선 B | 변경 뒤 B | 바뀐 이유 |
| --- | ---: | ---: | --- |
| `prompt_snapshot` | 57,742 | 53,416 | AO 프롬프트 절 거르기(48,201 → 46,645 B)와 메모리 도구 안내가 빠짐 |
| `instructions` | 26,471 | 없음 | 자동 메모리 꺼짐 |
| `skill_listing` | 20,492 | 20,492 | 계정 동기화 스킬은 그대로 실린다(아래 남는 몫) |
| `agent_listing_delta` | 5,020 | 5,020 | |
| `deferred_tools_delta` | 2,931 | 2,485 | 지연 도구 58 → 46개(읽기 전용 역할 45개) |

구성 B 는 `skill_listing` 이 20,576 B(스킬 32개: 위 31개 + 채택한 `lado187-lab-note`)이고 나머지는 구성 A 와 같다. 읽기 전용 역할의 `prompt_snapshot` 은 설계 45,315·검수 42,869·정원사 49,181·판정 45,396 B 다.

### 첫 빌드에서 찾은 문제와 고침

첫 빌드(린 홈의 `skills/` 에 관리 항목만 둠)는 실행 워커 첫 호출이 37,449(0.652배)로 더 작았다. 계정 동기화 스킬이 첫 호출에 실리지 않았기 때문이다. 그러나 Claude 는 세션을 띄운 뒤 계정 동기화 스킬을 홈의 `skills/synced` 로 다시 내려받았다(워커마다 약 9.7 MB, 둘째 호출부터 `skill_listing` 12,095 B). 홈 정리(`CleanupHomes`)는 LADO 가 두지 않은 파일을 기준 폴더로 옮기므로, 이 사본이 기준 폴더의 `skills/synced` 옆에 `.lado-restored-N` 으로 쌓였다(워커 8개 뒤 항목 3,768개, 22 MB → 108 MB).

그래서 린 홈은 기준 폴더에 `skills/synced` 가 있으면 그것을 링크한다(`leanSyncedSkills`, 테스트 `TestLeanHomeLinksSyncedSkills`). 링크는 정리 때 옮기지 않으므로 사본이 생기지 않고, 내려받기도 기준 폴더 한 곳에서 한 번만 일어난다. 고친 빌드로 워커 7개를 돌린 뒤 기준 폴더의 `.lado-restored` 항목은 0개였다. 랩 사본은 정리 뒤 처음 해시로 되돌렸다.

### 남는 몫(이번에 줄이지 않음)

- **계정 동기화 스킬**(`skill_listing` 의 `anthropic-skills:*` 15개, 약 11 KB, 약 2,900 토큰): 기준 폴더 settings 에 `"accountSkillsSyncEnabled": false` 를 넣고 띄운 워커(ao-demo-12)도 똑같이 내려받았다. 워커 settings 로 끌 수 있는 키를 찾지 못해 `LadoWorkerHomeDroppedSettingKeys`·홈 settings 에 넣지 않았다. 이 몫을 빼면 실행 워커는 약 38,300(약 0.67배)이 된다.
- **내장 스킬 16개·내장 에이전트 목록**(약 5 KB + 5 KB): Claude Code 내장이다.
- **AO MCP 도구**: 이번에는 렌더 도구 3개(`html_preview`·`html_render`·`media_post`)만 뺐다. 나머지 `mcp__ao__*` 도구를 역할별로 줄이는 일은 후속이다.
- **프로젝트 범위 `mcpServers`**: `.claude.json` 의 `projects.<경로>.mcpServers` 는 랩에 복사하지 않았고 린 홈도 다루지 않는다.
- **지식 목차**(실행 워커 약 6,100 토큰): 이번 범위 밖이다.

### 회귀 확인

- **이어 하기(resume).** 구성 B 실행 워커(ao-demo-11)를 에이전트만 끝냈다가(`exit-agent`) 다시 이어(`resume-agent`) 메시지를 보냈다. 같은 transcript 에 이어 붙었고(44 → 59줄), 답이 앞 대화의 문장을 되풀이했다. 이어진 첫 호출은 2+43,535 토큰이었다. 사용량 API 의 처리 토큰은 126,372(incomplete false)로, transcript 합 122,554 와 같은 크기다.
- **LADO 가 아닌 세션.** 이 브랜치 빌드와 main 빌드에서 일반 워커를 하나씩 띄웠다. `system.md` 는 둘 다 47,177 B 이고, 세션 id 를 맞추면 내용이 같다. 이 브랜치의 일반 워커는 홈 없이 기준 폴더를 쓰고 LADO env(`CLAUDE_CODE_DISABLE_AUTO_MEMORY`·`ENABLE_CLAUDEAI_MCP_SERVERS`·`AO_LADO_SESSION`)가 없다. 오케스트레이터 프롬프트는 단위 테스트로 확인했다.
- **원본 불변.** 모든 측정과 채택 되돌리기 뒤 계획의 해시 명령 출력 sha256 이 `002094e59c78ed43f03a17a356191038ab848d569c07273af78af11ad420a70c` 로 처음과 같았다. 랩 폴더는 측정을 마치고 지웠다.

### 열린 항목

- 계정 동기화 스킬을 워커에서 끄는 방법(위 남는 몫). Claude Code 가 설정을 내놓으면 `LadoWorkerHomeDroppedSettingKeys`·홈 settings 에 넣는다.
- 나머지 AO MCP 도구의 역할별 거르기.
