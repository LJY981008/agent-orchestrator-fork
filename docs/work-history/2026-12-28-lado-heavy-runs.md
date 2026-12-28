# 2026-12-28 LADO 워커 병렬 상한과 무거운 실행 차례 — 측정 (#257)

- 이슈: [#257](https://github.com/LJY981008/agent-orchestrator-fork/issues/257)
- 계획: 리비전 2(`lado-plan-bbc307ef`). 6단계는 도구별로 병렬 수 환경 변수와 스코프의 `CPUQuota` 가 듣는지 재고, 효과가 확인된 변수만 7단계(워커 시작 env)에 넣는다.
- 결과: **`CPUQuota` 는 모든 경우에 쓰는 CPU 를 상한 안으로 묶었다**(상한 2에서 1.94~1.99코어). 계획대로 간다.
  워커 시작 env 에 넣는 변수는 `GRADLE_OPTS` 의 `-Dorg.gradle.workers.max=<상한>` 과 `GOMAXPROCS=<상한>` 두 개다.
  `GOFLAGS=-p`·`VITEST_MAX_WORKERS` 는 빼고, Playwright 는 쓸 변수가 없고, cargo 는 못 쟀다. 이유는 [결정](#7단계에-넣는-변수)에 있다.
- 완료 측정(15단계)은 통합 워커가 아래 [완료 측정](#완료-측정) 절에 적는다.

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
| Go | `GOMAXPROCS=<상한>` | go2·go2b: 쓰는 코어가 줄고 `-p` 기본값도 따라 준다. Windows·macOS 에는 cgroup 인식이 없다 | 숫자가 이미 상한 이하면 그대로 둔다 |
| Go | `GOFLAGS=-p` 넣지 않음 | `-p` 기본값이 `GOMAXPROCS` 라 겹치고, 효과도 더 작다(go3·go3b) | — |
| vitest | 넣지 않음 — OS 상한만 | `VITEST_MAX_WORKERS` 가 직렬 설정을 덮어쓴다(vt6) | — |
| Playwright | 없음 — OS 상한만 | 쓸 변수가 없다(pw3) | — |
| cargo | 넣지 않음 | 못 잼 | — |

`GOMAXPROCS` 가 숫자가 아니면 건드리지 않는다. 있는 값은 세션의 env 맵에 있으면 그 값을, 없으면 데몬의 env 값을 본다. 실행 워커가 아닌 세션에는 표식도 변수도 넣지 않는다.

## 7단계 확인

`go test ./internal/ladopriority/ -run LadoCPULimitBindsARealScope -v` 로 이 PC 의 사용자 systemd 에서 확인했다. 상한 2 만 준 도우미 프로세스는 슬라이스를 지정하지 않은 스코프(`app.slice/ao-lado-worker-*.scope`)에 들어가고, `cpu.max` 는 `200000 100000` 이었다. 그 안에서 바쁜 고루틴 6개(`GOMAXPROCS=8`)가 2초 동안 쓴 CPU 는 벽시계의 2.05배였다(기준 2.2배 이하). 사용자 버스가 없으면 이 테스트는 건너뛴다.

## 한계

- 스코프 밖에 이미 떠 있는 Gradle 데몬에 붙은 빌드는 `CPUQuota` 를 받지 않는다. `GRADLE_OPTS` 의 최대 워커 수만 묶는다(g6·g9).
- vitest 는 Linux 상한 아래에서 워커가 `상한 - 1` 로 줄어 상한보다 덜 쓴다(vt3).
- Playwright 의 워커 수는 줄지 않는다. Linux·Windows 의 OS 상한이 CPU 만 묶는다.
- Windows 의 JVM·Node 는 잡 객체 CPU 상한을 코어 수로 보지 않는다. 그래서 Windows 에서는 변수가 도구의 병렬 수를 정하는 유일한 길이다. Windows 실제 기기 측정은 못 했다.
- Windows 에서 채팅 호스트나 감독 프로세스가 이미 다른 잡 안에 있으면 중첩 잡에 CPU 상한을 거는 호출이 거부될 수 있다. 그때는 메모에 실패로 남고 에이전트는 상한 없이 뜨며, 변수만 듣는다.

## 완료 측정

(통합 워커가 15단계에서 적는다.)
