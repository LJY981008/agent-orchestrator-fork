# 2026-12-28 LADO 워커 병렬 상한과 무거운 실행 차례 — 측정 (#257)

- 이슈: [#257](https://github.com/LJY981008/agent-orchestrator-fork/issues/257)
- 계획: 리비전 2(`lado-plan-bbc307ef`). 6단계는 도구별로 병렬 수 환경 변수와 스코프의 `CPUQuota` 가 듣는지 재고, 효과가 확인된 변수만 7단계(워커 시작 env)에 넣는다.
- 결과: **`CPUQuota` 는 모든 경우에 쓰는 CPU 를 상한 안으로 묶었다**(상한 2에서 1.94~1.99코어). 계획대로 간다.
  워커 시작 env 에 넣는 변수는 `GRADLE_OPTS` 의 `-Dorg.gradle.workers.max=<상한>` 과 `GOMAXPROCS=<상한>` 두 개다.
  `GOFLAGS=-p`·`VITEST_MAX_WORKERS` 는 빼고, Playwright 는 쓸 변수가 없고, cargo 는 못 쟀다. 이유는 [결정](#7단계에-넣는-변수)에 있다.
- #264 후속(2026-12-29): 실행 워커마다 Gradle 데몬을 따로 두어 데몬이 워커 scope 안에서 뜨고, 두 번째 빌드가 같은 데몬을 다시 쓴다(8.5~9.8.1 일곱 버전). 결과는 [#264 측정](#264-워커-전용-gradle-데몬-측정)에 있다.
- 완료 측정(16단계): 3회 평균으로 실행 대기 프로세스 29%·압박 28%(기준 60%·80% 이하)는 통과했고, 모두 끝나는 시간은 **1.40배로 기준(1.25배 이하)을 넘었다**. 원인과 회차별 값은 [완료 측정](#완료-측정)에 있다.

## 측정한 PC

20코어 Linux, cgroup v2, systemd 255(사용자 매니저에 `cpu memory pids` 위임), 커널 7.0, OpenJDK 21.0.13, Go 1.27.4, Node 22.17.1.
측정 중 다른 LADO 워커가 돌고 있었다(1분 load 5~25). 그래서 실제 시간은 회차마다 흔들리고, 판정은 쓴 코어 수와 병렬 프로세스 수로 했다.

## 방법

도구와 원자료는 `/tmp/lado-measure/` 에 두었다(저장소에 넣지 않음).

- 모든 경우를 `systemd-run --user --scope` 로 만든 새 스코프에서 `taskset -c 0-3` 으로 묶어 돌렸다. 상한을 거는 경우는 스코프에 `-p CPUQuota=200%`(= `cpu.max` `200000 100000`, 상한 2)를 주었다.
- 스코프 안의 `measure.sh` 가 시작·끝의 스코프 `cpu.stat`(`usage_usec`, `throttled_usec`)을 읽고, 0.2초마다 `pgrep -fc` 로 병렬 프로세스 수의 최댓값을 센다.
  - `cores` = 스코프가 쓴 CPU 시간 ÷ 실제 시간. 상한 2 아래에서 2 이하면 상한이 묶은 것이다.
  - `procs` = 동시에 뜬 테스트 실행기·컴파일러·워커 프로세스 수의 최댓값.
- 작업
  - Gradle: `/tmp` 의 작은 Java 프로젝트. JUnit 4 테스트 클래스 8개가 각각 CPU 3초를 쓴다. 이슈의 상황처럼 `-I` init script 로 모든 `Test` 에 `maxParallelForks = 8` 을 켰다. `GRADLE_USER_HOME` 은 따로 두어 개발자의 데몬과 섞이지 않게 했다. 세는 프로세스는 `Gradle Test Executor`.
  - Go: 이 저장소의 `go build -a -o /dev/null ./internal/session_manager/`(GOCACHE 는 따로). 세는 프로세스는 `compile`.
  - vitest 5.1.2: 테스트 파일 8개가 각각 CPU 3초를 쓰는 `/tmp` 예제(이 저장소의 `frontend/node_modules` 를 씀). 세는 프로세스는 `vitest/dist/workers/forks`.
  - Playwright 1.60.0: 같은 모양의 `/tmp` 예제, `fullyParallel: true`. 세는 프로세스는 `workerProcessEntry`.

## 결과

### Gradle (9.8.1, 한 줄은 8.14.3)

| # | 경우 | procs | cores | 실제 시간 |
|---|---|---|---|---|
| g1 | 변수 없음, `--no-daemon` | 4 | 3.48 | 11.9초 |
| g2 | `GRADLE_OPTS=-Dorg.gradle.workers.max=2`, `--no-daemon` | 2 | 2.37 | 17.4초 |
| g3 | `CPUQuota=200%` 만 | 2 | 1.99 | 17.9초 |
| g4 | `CPUQuota=200%` + `GRADLE_OPTS` | 2 | 1.99 | 17.9초 |
| g5 | 스코프 안에서 새로 뜬 데몬 + `GRADLE_OPTS`(상한 없음) | 2 | 2.32 | 16.5초 |
| g6 | **스코프 밖에 이미 뜬 데몬**(20코어) + `CPUQuota=200%` | 2 | 0.16 | 13.5초 |
| g7 | g6 + `GRADLE_OPTS` | 2 | 0.16 | 12.8초 |
| g8 | 스코프 밖 데몬, 변수 없음(클라이언트 `taskset -c 0-3`) | 4 | 0.22 | 7.7초 |
| g9 | 스코프 밖 데몬 + `GRADLE_OPTS` | 2 | 0.18 | 12.8초 |
| g10 | 스코프 밖 데몬 + `GRADLE_OPTS`, 클라이언트도 코어 묶음 없음(20코어) | 2 | 0.22 | 13.2초 |
| g11 | `--max-workers=8` 인자 + `GRADLE_OPTS` | 8 | 3.59 | 11.9초 |
| g12 | 프로젝트 `gradle.properties` 의 `org.gradle.workers.max=8` + `GRADLE_OPTS` | 2 | 2.34 | 16.3초 |
| g13 | g12 + `CPUQuota=200%` | 2 | 1.99 | 18.2초 |
| g14 | Gradle 8.14.3 + `GRADLE_OPTS` | 2 | 2.34 | 17.9초 |
| g15 | Gradle 8.14.3, 변수 없음 | 4 | 3.55 | 11.6초 |
| g16 | `--max-workers=8` 인자 + `GRADLE_OPTS` + `CPUQuota=200%` | 8 이상 | 1.99 | 24.7초 |

- `org.gradle.workers.max` 는 `maxParallelForks` 를 묶는다. init script 로 8을 켜도 동시 테스트 실행기는 최대 워커 수를 넘지 않는다(g1·g2).
- 최대 워커 수는 **클라이언트**가 정해 데몬에 넘긴다. 그래서 스코프 밖에 이미 떠 있는 데몬에 붙은 빌드도 `GRADLE_OPTS` 를 따른다(g9·g10). 대신 그 빌드의 CPU 는 데몬 쪽에서 쓰여 스코프의 `CPUQuota` 가 묶지 못한다(g6·g7 의 cores 0.16). 이 경우는 변수가 유일한 상한이다.
- JDK 21 은 스코프의 `cpu.max` 를 읽어 유효 CPU 를 2로 본다(`java -XshowSettings:system` 의 `Effective CPU Count: 2`). 그래서 Linux 에서는 상한만으로도 기본 워커 수가 2가 된다(g3). Windows 의 잡 객체 상한과 macOS 에는 이런 인식이 없어 변수가 필요하다.
- `GRADLE_OPTS` 는 프로젝트 `gradle.properties` 보다 앞선다(g12). 명령줄 `--max-workers` 는 변수를 이기지만, 그때도 `CPUQuota` 가 CPU 를 묶는다(g11·g16).
- `--no-daemon` 이어도 JVM 설정이 다르면 한 번 쓰는 데몬이 뜨는데, 이 데몬은 스코프 안에 있어 상한을 받는다(g2·g4).

### Go 1.27.4

| # | 경우 | procs | cores | 실제 시간 |
|---|---|---|---|---|
| go1 | 변수 없음 | 5 | 3.64 | 23.4초 |
| go2 | `GOMAXPROCS=2` | 2 | 2.98 | 24.6초 |
| go3 | `GOFLAGS=-p=2` | (흔들림) | 3.30 | 25.4초 |
| go4 | `CPUQuota=200%` 만 | 3 | 1.98 | 43.0초 |
| go5 | `CPUQuota=200%` + `GOFLAGS=-p=2` | 3 | 1.98 | 43.3초 |
| go1b | 변수 없음(다시, 다른 워커 부하 큼) | — | 3.37 | 39.1초 |
| go3b | `GOFLAGS=-p=2`(다시) | — | 3.07 | 38.8초 |
| go2b | `GOMAXPROCS=2`(다시) | — | 2.67 | 47.4초 |
| go6 | `CPUQuota=200%` + `GOMAXPROCS=8`(워커가 올린 경우) | — | 1.94 | 64.7초 |

- `compile` 프로세스 수는 시작 때 짧게 뜨는 `compile -V=full` 조회가 섞여 흔들렸다(go3 의 19 등). 판정은 cores 로 했다.
- Go 1.25 이상은 `cpu.max` 를 읽어 `GOMAXPROCS` 를 정하므로, Linux 에서는 상한만으로 패키지 병렬 수(`-p` 기본값 = `GOMAXPROCS`)가 2가 된다(go4).
- `GOMAXPROCS=2` 는 쓰는 코어를 3.4~3.6 에서 2.7~3.0 으로 줄였다. 컴파일러 한 개가 여러 스레드를 쓰므로 2 아래로는 내려가지 않는다. `GOFLAGS=-p=2` 는 3.1~3.3 으로 효과가 더 작다.
- 워커가 `GOMAXPROCS` 를 올려도 `CPUQuota` 가 묶는다(go6).

### vitest 5.1.2

| # | 경우 | procs | cores | 실제 시간 |
|---|---|---|---|---|
| vt1 | 변수 없음 | 3 | 2.75 | 9.7초 |
| vt2 | `VITEST_MAX_WORKERS=2` | 2 | 2.12 | 13.0초 |
| vt3 | `CPUQuota=200%` 만 | 1 | 1.16 | 25.8초 |
| vt4 | `CPUQuota=200%` + `VITEST_MAX_WORKERS=2` | 2 | 1.98 | 13.7초 |
| vt5 | 설정 `fileParallelism: false`(직렬) | 1 | 1.16 | 25.6초 |
| vt6 | vt5 + `VITEST_MAX_WORKERS=2` | **2** | 2.12 | 12.9초 |

- vitest 의 기본 워커 수는 `os.availableParallelism() - 1` 이다. Node 22 의 `availableParallelism()` 은 `cpu.max` 를 읽어 2를 돌려주므로, 상한 2 아래에서는 워커가 1개가 되어 상한을 다 쓰지 않는다(vt3).
- `VITEST_MAX_WORKERS` 는 설정 해석이 끝난 뒤 `maxWorkers` 를 덮어쓴다(`vitest/dist/chunks/index.*.js`). 그래서 프로젝트가 `fileParallelism: false` 로 직렬로 돌리는 테스트까지 병렬로 바꾼다(vt6). 테스트 결과의 뜻이 바뀔 수 있어 넣지 않는다.

### Playwright 1.60.0

| # | 경우 | procs | cores | 실제 시간 |
|---|---|---|---|---|
| pw1 | 변수 없음 | 8 | 3.72 | 9.0초 |
| pw2 | `CPUQuota=200%` 만 | 8 | 1.95 | 18.3초 |
| pw3 | `PLAYWRIGHT_WORKERS=2`·`PW_TEST_WORKERS=2`(짐작한 이름) | 8 | 3.55 | 9.9초 |

- 기본 워커 수는 `os.cpus().length` 의 50%다(`playwright/lib/common/index.js` `resolveWorkers`). `os.cpus()` 는 affinity 도 `cpu.max` 도 보지 않아 이 PC 에서는 10이다. 워커 수를 정하는 환경 변수는 없다(pw3).
- 상한은 CPU 를 묶는다(pw2). 워커 수 자체는 줄지 않는다.

### cargo

이 PC 에 `cargo` 가 없어 못 쟀다. `CARGO_BUILD_JOBS` 는 넣지 않는다.

## 7단계에 넣는 변수

| 도구 | 넣는 것 | 근거 | 있는 값 |
|---|---|---|---|
| Gradle | `GRADLE_OPTS` 끝에 `-Dorg.gradle.workers.max=<상한>` | g2·g9·g10·g12·g14: 포크 수를 묶고, 스코프 밖 데몬에 붙은 빌드에도 듣는다 | 뒤에 덧붙인다. 같은 속성이 이미 상한 이하면 그대로 둔다 |
| Gradle | `GRADLE_OPTS` 끝에 `"-Dorg.gradle.daemon.registry.base=<data>/lado/gradle/<세션>"` (#264) | 워커마다 제 등록부를 써서 데몬이 워커 scope 안에서 뜨고 `CPUQuota` 를 받는다. 두 번째 빌드는 같은 데몬을 다시 쓴다([#264 측정](#264-워커-전용-gradle-데몬-측정)) | 세션·데몬 env 의 `GRADLE_OPTS`·`JAVA_OPTS`, 사용자·프로젝트의 `gradle.properties` 에 이미 있으면 이 옵션만 붙이지 않는다. 경로에 허용 목록 밖 글자가 있으면 두 옵션 모두 붙이지 않는다 |
| Gradle | `GRADLE_OPTS` 끝에 `-Dorg.gradle.daemon.idletimeout=900000` (#264) | 워커마다 데몬이 하나 생기므로 15분 쉬면 스스로 끝나 메모리를 오래 잡지 않는다(기본 3시간) | 위와 같이 따로 판정한다 |
| Go | `GOMAXPROCS=<상한>` | go2·go2b: 쓰는 코어가 줄고 `-p` 기본값도 따라 준다. Windows·macOS 에는 cgroup 인식이 없다 | 숫자가 이미 상한 이하면 그대로 둔다 |
| Go | `GOFLAGS=-p` 넣지 않음 | `-p` 기본값이 `GOMAXPROCS` 라 겹치고, 효과도 더 작다(go3·go3b) | — |
| vitest | 넣지 않음 — OS 상한만 | `VITEST_MAX_WORKERS` 가 직렬 설정을 덮어쓴다(vt6) | — |
| Playwright | 없음 — OS 상한만 | 쓸 변수가 없다(pw3) | — |
| cargo | 넣지 않음 | 못 잼 | — |

`GOMAXPROCS` 가 숫자가 아니면 건드리지 않는다. 있는 값은 세션의 env 맵에 있으면 그 값을, 없으면 데몬의 env 값을 본다. 실행 워커가 아닌 세션에는 표식도 변수도 넣지 않는다.

## 7단계 확인

`go test ./internal/ladopriority/ -run LadoCPULimitBindsARealScope -v` 로 이 PC 의 사용자 systemd 에서 확인했다. 상한 2 만 준 도우미 프로세스는 슬라이스를 지정하지 않은 스코프(`app.slice/ao-lado-worker-*.scope`)에 들어가고, `cpu.max` 는 `200000 100000` 이었다. 그 안에서 바쁜 고루틴 6개(`GOMAXPROCS=8`)가 2초 동안 쓴 CPU 는 벽시계의 2.05배였다(기준 2.2배 이하). 사용자 버스가 없으면 이 테스트는 건너뛴다.

## 한계

- 스코프 밖에 이미 떠 있는 Gradle 데몬에 붙은 빌드는 `CPUQuota` 를 받지 않는다. `GRADLE_OPTS` 의 최대 워커 수만 묶는다(g6·g9). #264 부터 실행 워커는 제 등록부를 써서 바깥 데몬에 붙지 않는다. 남은 경우는 상한과 우선순위가 모두 꺼진 워커, 등록부를 이미 정한 프로젝트, 명령에 `-D` 로 등록부를 적은 빌드다.
- vitest 는 Linux 상한 아래에서 워커가 `상한 - 1` 로 줄어 상한보다 덜 쓴다(vt3).
- Playwright 의 워커 수는 줄지 않는다. Linux·Windows 의 OS 상한이 CPU 만 묶는다.
- Windows 의 JVM·Node 는 잡 객체 CPU 상한을 코어 수로 보지 않는다. 그래서 Windows 에서는 변수가 도구의 병렬 수를 정하는 유일한 길이다. Windows 실제 기기 측정은 못 했다.
- Windows 에서 채팅 호스트나 감독 프로세스가 이미 다른 잡 안에 있으면 중첩 잡에 CPU 상한을 거는 호출이 거부될 수 있다. 그때는 메모에 실패로 남고 에이전트는 상한 없이 뜨며, 변수만 듣는다.

## 완료 측정

계획의 '완료 측정'대로 2026-12-28 17:03~21:43(KST)에 끔과 켬을 번갈아 3회씩 쟀다. 도구와 원자료는 `/tmp/heavym/`(`measure.py`, `measure.log`, `samples-*.json`)에 두었다(저장소에 넣지 않음).

- 작업: 저장소 사본 4개에서 동시에 시작한다. 1·2번은 `cd backend && go build -a ./...`, 3·4번은 `cd frontend && npx vitest run` 이다. 각 작업은 `taskset -c 0-3 ao agent-process supervise … -- ao lado heavy -- sh -c <작업>` 으로 띄웠다. 임시 데이터 폴더를 쓰고, 실제 워커와 같은 표식(`AO_LADO_CPU_LIMIT`, `AO_LADO_HEAVY`)을 넣었다.
- 끔은 상한 0·`policy.json` `{"maxRuns":0}` 이고, 켬은 상한 2·`{"maxRuns":2}` 이다.
- 1초마다 워커 슬라이스 안의 `R` 상태 프로세스·스레드 수를 세고, 슬라이스와 각 스코프의 `cpu.pressure` `some`, `cpu.stat`(`usage_usec`, `throttled_usec`)을 시작과 끝에 읽었다.
- vitest 는 사본 환경 때문에 매번 일부 테스트가 실패해 종료 코드 1로 끝났다(4코어 단독 실행에서도 1351초, 실패 57건). 끝까지 돌았으므로 시간은 그대로 쓴다. go build 는 모두 종료 코드 0이다.

| 회차 | 끝나는 시간 | 작업별 끝(초, 1·2·3·4) | R 프로세스 평균 | 슬라이스 pressure some | 스코프 pressure some 합 | throttled 합 | 쓴 CPU | PC load1 평균 |
|---|---|---|---|---|---|---|---|---|
| 끔 1 | 2751초 | 145·146·2736·2751 | 5.53 | 1661초 | 2614초 | 0초 | 10342초 | 21.0 |
| 켬 1 | 4465초 | 4460·120·4354·4465 | 1.80 | 794초 | 1217초 | 173초 | 8340초 | 21.0 |
| 끔 2 | 2327초 | 202·204·2327·2327 | 5.90 | 1476초 | 2442초 | 0초 | 8871초 | 17.6 |
| 켬 2 | 2681초 | 87·175·2556·2681 | 1.57 | 199초 | 220초 | 154초 | 5632초 | 3.0 |
| 끔 3 | 1885초 | 144·145·1885·1883 | 5.76 | 1187초 | 1916초 | 0초 | 7393초 | 10.6 |
| 켬 3 | 2630초 | 87·2629·2630·2539 | 1.62 | 206초 | 229초 | 153초 | 5659초 | 3.8 |

| 값 (3회 평균) | 끔 | 켬 | 켬/끔 | 기준 | 판정 |
|---|---|---|---|---|---|
| 실행 대기 프로세스 수 | 5.73 | 1.66 | 29% | 60% 이하 | 통과 |
| 워커 슬라이스 `cpu.pressure` some 증가분 | 1441초 | 399초 | 28% | 80% 이하 | 통과 |
| (참고) 스코프 pressure some 합 | 2324초 | 555초 | 24% | — | — |
| 네 개가 모두 끝나는 시간 | 2321초 | 3259초 | **1.40배** | 1.25배 이하 | **넘음** |

회차별 시간 비율은 1.62·1.15·1.40배다. 켬의 `throttled_usec` 합은 회차당 153~173초로, 슬라이스 pressure 증가분(199~794초)의 일부만 설명한다.

시간이 기준을 넘은 원인:

- **vitest 가 상한을 다 쓰지 않는다.** 켬에서 쓴 CPU 는 평균 6544초로 끔(8869초)의 74%다. 켬 2·3회차는 4코어 가운데 평균 2.1코어만 썼다. 6단계 vt3 대로 Node 22 의 `availableParallelism()` 이 `cpu.max` 를 읽어 2를 돌려주고, vitest 워커가 1개가 된다. 그래서 vitest 하나가 상한 2코어 가운데 약 1.2코어만 쓴다. `VITEST_MAX_WORKERS` 는 직렬 설정을 병렬로 바꾸므로 넣지 않기로 했다(vt6).
- **차례 순서.** 동시 2 에서 vitest 두 개가 먼저 차례를 잡으면 go build 가 그 뒤에서 기다린다(켬 1의 1번, 켬 3의 2번은 각각 4460초·2629초에 끝났다). 켬 2에서는 go build 두 개가 먼저 잡아 87·175초에 끝났고, 시간 비율도 1.15배로 가장 낮았다.
- **다른 세션의 부하.** 끔 1·켬 1 동안 PC load1 은 21이었다. 끔 1에는 통합 워커가 4~19번 코어에서 test_commands 를 함께 돌렸다. 켬 2·3은 3~4 였다. 측정은 0~3번 코어에 묶었지만, 메모리 대역과 디스크는 나눠 쓴다. 끔 1에는 다른 세션의 스코프 1개가 슬라이스에 섞였고(`foreign_scopes_max` 1), 나머지 회차는 0이다.

계획에 따라 PR 을 열지 않고 숫자를 붙여 개발자에게 물었다.

## 통합 검수

통합 워커가 여섯 파트(settings, turns, limits, screen, cli, worker)를 합친 브랜치에서 파트 사이의 계약을 맞춰 보았다.

| 확인한 것 | 결과 |
| --- | --- |
| 표식 이름 | `AO_LADO_HEAVY`·`AO_LADO_HEAVY_TURN`(domain/lado_heavy.go), `AO_LADO_CPU_LIMIT`(domain/lado_cpu_limit.go)를 모든 파트가 상수로만 쓴다. 테스트 밖에 문자열로 쓴 곳이 없다. |
| 설정 JSON | 데몬의 `workerCpuLimit`·`maxHeavyRuns`·`autoWorkerCpuLimit`·`autoMaxHeavyRuns` 와 화면의 `lib/lado.ts` 가 같은 이름이다. 실제 앱에서 고른 값이 PUT 본문으로 저장되는 것을 확인했다(16단계). |
| 정책 파일 | 데몬 배선(13단계)이 `ladoheavy.WritePolicy` 로 쓰고, 차례 명령과 훅 가드가 `ladoheavy.ReadPolicy` 로 읽는다. 폴더는 `ladoheavy.Dir` 하나다. |
| 명령 형식 | 지시문(`prompt_heavy.go`)이 알려 주는 `cd app && ao lado heavy -- ./gradlew build`·`sh -c` 형식·`run_in_background: true`·`timeout: 7200000` 이 훅 가드(`lado_heavy_guard.go`)의 통과 조건과 거절 문구에 그대로 있다. |
| 테스트의 표식 초기화 | cli 테스트는 `init()` 에서 세 표식을 비운다. session_manager 는 13단계의 `lado_worker_env_heavy_test.go` 에서 비운다. |
| affected_paths 밖 변경 | 바뀐 코드에 딸린 테스트 둘(`service/ladoqueue/dispatch_test.go`, `service/ladotask/dispatch_heavy_test.go`)뿐이다. 그대로 두었다. |

통합 워커가 고친 것:

- `LadoPlanReviewPatternsDialog.tsx` 의 screen 파트 변경(PUT 본문에 두 필드를 싣는 두 줄)을 affected_paths 밖으로 잘못 보고 되돌렸다가(dcf0afee14), 계획의 affected_paths 와 12단계가 이 파일을 이름으로 대는 것을 확인하고 다시 살렸다.
- 파트들이 남긴 생성 파일(sqlc 의 `gen/`, `openapi.yaml`, `schema.ts`)을 최신 main 위에서 다시 만들어 따로 커밋했다.
- golangci-lint 가 limits 파트의 실제 스코프 테스트 도우미(`cpulimit_linux_test.go`)에서 SA5004(빈 default 로 도는 for+select)를 짚어 `atomic.Bool` 검사 루프로 바꿨다. CPU 를 태우는 동작은 같다(비율 2.05, 기준 2.2 이하).

## #264 워커 전용 Gradle 데몬 측정

[#264](https://github.com/LJY981008/agent-orchestrator-fork/issues/264)는 #257 뒤에 남은 세 곳을 고쳤다. 첫째, 컨테이너·통합 테스트를 `--tests` 로 좁히면 가볍다. 둘째, `package.json` 스크립트는 실제로 도는 명령으로 판정한다. 셋째, 실행 워커마다 Gradle 데몬을 따로 둔다. 판정 규칙은 ADR 0032 와 TDD §5.22 에 있다. 이 절은 데몬을 이 PC 의 실제 Gradle 로 잰 결과다. 측정일은 2026-12-29(KST)다.

### 방법

도구와 원자료는 `/tmp/ao264/` 에 두었다(저장소에 넣지 않음). 개발자의 `~/.ao` 는 쓰지 않았고, 이미 도는 다른 Gradle 데몬도 끝내지 않았다.

- **격리.** `AO_*` 변수를 모두 지우고 `AO_DATA_DIR=/tmp/ao264/data` 를 주었다. `AO_RUN_FILE` 은 없는 파일을 가리켰다. `ao` 는 이 작업 트리에서 빌드한 것을 썼다.
- **워커 흉내.** `ao agent-process supervise` 로 워커를 띄웠다. 실제 실행 워커와 같은 env 를 주었다.
  - 표식: `AO_LADO_CPU_LIMIT=2`, `AO_LADO_LOW_PRIORITY=1`, `AO_LADO_OWNER`.
  - `GRADLE_OPTS`: `-Dorg.gradle.workers.max=2 "-Dorg.gradle.daemon.registry.base=<data>/lado/gradle/<세션>" -Dorg.gradle.daemon.idletimeout=<값>`.
- **빌드.** 워커 안에서 `ao lado heavy -- ./gradlew clean build` 를 두 번 돌렸다(`policy.json` `{"maxRuns":2}`).
- **프로젝트.** Java 클래스 8개다. `probe` 작업이 데몬 pid 와 `maxWorkerCount` 를 찍는다.

### 결과

| Gradle | 첫 빌드 | 두 번째 빌드 | 데몬 pid | 데몬 cgroup | workers.max | 데몬 RSS |
|---|---|---|---|---|---|---|
| 8.5 | 4320 ms | 830 ms | 같음 | 워커 scope | 2 | 약 420 MB |
| 8.7 | 3933 ms | 519 ms | 같음 | 워커 scope | 2 | 386 MB |
| 8.9 | 4059 ms | 533 ms | 같음 | 워커 scope | 2 | 428 MB |
| 8.11.1 | 4355 ms | 531 ms | 같음 | 워커 scope | 2 | 418 MB |
| 8.14 | 4468 ms | 640 ms | 같음 | 워커 scope | 2 | 422 MB |
| 9.4.0 | 4093 ms | 543 ms | 같음 | 워커 scope | 2 | 429 MB |
| 9.8.1 | 4194 ms | 618 ms | 같음 | 워커 scope | 2 | 440 MB |
| 8.14, 바깥 데몬(비교) | 978 ms | 586 ms | 같음 | 워커 scope 밖 | — | — |
| 8.14, `--no-daemon`(비교) | 3854 ms | 3584 ms | 다름 | — | — | — |

- **등록부와 상한.**
  - 등록부는 `<data>/lado/gradle/<세션>/<버전>/` 에 생겼다(`registry.bin`, `registry.bin.lock`, `daemon-<pid>.out.log`).
  - 워커 scope 의 `cpu.max` 는 `200000 100000`, 슬라이스의 `cpu.weight` 는 1 이었다.
  - 데몬의 `/proc/<pid>/environ` 에 `AO_LADO_OWNER` 와 위 `GRADLE_OPTS` 가 있었다. 그래서 Linux 의 `ladoreap` 이 정리할 수 있다.
- **바깥 데몬(비교).**
  - 워커를 띄우기 전에, 같은 등록부로 워커 밖(이 세션의 scope)에서 데몬을 먼저 띄웠다.
  - 워커의 두 빌드는 그 데몬에 붙었다. 데몬은 워커 scope 밖이라 `CPUQuota` 를 받지 않는다. 묶이는 것은 #257 의 g9 대로 `workers.max` 뿐이다.
  - 워커 전용 등록부가 없으면 이 상황이 된다. 그래서 등록부를 세션마다 둔다.
- **데몬 없음(비교).** 두 빌드 모두 새 JVM 을 띄워 매번 약 3.6~3.9초가 걸렸다.
- **쉬는 시간.** `idletimeout=20000` 으로 띄우자 8.5·9.8.1 데몬이 워커가 끝나고 26초 뒤 스스로 끝났다(로그 "Daemon will be stopped at the end of the build after being idle for 0 minutes"). 기준인 1분 안이다.
- **폴더만 지웠을 때.**
  - 8.5 데몬은 10초 뒤에, 나머지 여섯 버전은 15초 안에 끝났다.
  - 각 데몬이 끝나면서 `<세션>/<버전>/registry.bin(.lock)` 을 다시 만들었다. 한 번 더 지우자 남은 것이 없었다. 감시의 다음 주기가 이 역할을 한다.
- **공백이 든 경로.** 데이터 폴더를 `/tmp/ao264/data with space` 로 두었다.
  - 8.5 는 3408 → 480 ms, 9.8.1 은 3754 → 566 ms 였다. 데몬 pid 가 같았고 워커 scope 안이었다.
  - 등록부도 공백 경로 아래에 생겼다.
- **속성을 모르는 버전.** 모르는 버전이 없어, 8.14 에 속성 이름을 `org.gradle.daemon.registry.bsae` 로 틀리게 적어 흉내 냈다(따로 둔 `GRADLE_USER_HOME`).
  - 첫 빌드 4185 ms, 두 번째 빌드 621 ms 였다.
  - 데몬은 기본 등록부(`$GRADLE_USER_HOME/daemon/8.14`)를 썼고, `<data>/lado/gradle/` 은 생기지 않았다. `workers.max` 는 2로 묶였다.
  - 모르는 버전은 원래 데몬을 쓰고, 병렬 수만 지켜진다.
- **남은 것.** 측정 뒤 이 측정이 띄운 Gradle 데몬은 하나도 남지 않았다. `/tmp/ao264/data` 의 등록부도 지웠다.
- **Kotlin 데몬.** 확인하지 못했다. 이 PC 의 Gradle 캐시에 Kotlin Gradle 플러그인과 컴파일러가 없고, 내려받지 않았다.

계획이 멈추라고 한 경우는 없었다. 8.5·9.8.1 데몬이 scope 밖에 뜨거나, 두 번째 빌드가 새 데몬을 띄운 경우다.

### 남는 한계

- **Windows.** `ao lado heavy` 는 자식을 kill-on-close 잡 객체에 넣고, 끝날 때 함께 끝낸다. 그래서 차례 안에서 뜬 데몬은 다음 빌드에 다시 쓰이지 않는다.
- **macOS·Windows 의 상한.** 둘 다 cgroup 상한이 없다. 전용 데몬이 그곳에서 주는 것은 워커의 우선순위와 잡 객체를 따르는 것뿐이고, 재지 못했다.
- **재지 못한 버전.** Gradle 7.x 이하는 이 PC 에 없어 재지 못했다.
- **찾지 못하는 설정.** settings 스크립트 안에서 정한 등록부처럼 `gradle.properties` 한 줄로 알 수 없는 설정은 찾지 못한다. 그때는 우리 옵션이 앞선다.
- **메모리.** 워커마다 데몬 하나의 메모리를 쓴다. 위 표대로 386~440 MB 이고, 15분 쉬면 끝난다.
- **Kotlin 컴파일 데몬.** 확인하지 못했다.
