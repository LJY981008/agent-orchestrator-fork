# 2026-12-28 LADO 워커 CPU 우선순위 — 1단계 측정과 끝 확인 (#248)

- 이슈: [#248](https://github.com/LJY981008/agent-orchestrator-fork/issues/248)
- 계획: 리비전 1(`lado-plan-137b2297`). 1단계는 코드를 바꾸지 않고 재며, '결정 규칙'으로 Linux 방식을 고른다.
- 결과: **결정 규칙의 두 조건이 모두 맞지 않았다.** 계획대로 구현하지 않고 숫자와 함께 멈춰 개발자 결정을 받는다. 참고값으로 계획에 없는 두 경우(5·6번)를 더 쟀다.
- 끝 확인: 부하 기준은 1회째에 모든 배치에서 맞았다. 유휴 기준은 1회째(PC 포화)에 못 미쳐 계획대로 다시 쟀고, 2회째에 여섯 쌍 모두 맞았다. 테스트 시간 제한은 시간 초과 없음(낮춘 쪽 528.7초, 그대로 46.1초).
- 개발자 결정: 5번(최상위 새 슬라이스 `CPUWeight=1` + nice 10)으로 구현한다. 아래 [개발자 결정](#개발자-결정)과 [끝 확인](#끝-확인-7단계).

## 실제 자리

측정한 PC: 20코어, cgroup v2, systemd 255, 커널 7.0. 사용자 매니저에 cpu 컨트롤러가 위임되어 있다.
`app.slice`·`session.slice` 의 `cpu.weight` 는 100, `background.slice` 는 30 이다.

| 프로세스 | cgroup (`user@1000.service` 아래) | nice |
|---|---|---|
| Electron 앱(`agent-orchestrator`) | `app.slice/app-gnome-lado-1164959.scope` | 0 |
| 데몬 `ao daemon`(워커 셸·`ao agent-process supervise` 포함) | `app.slice/app-orchestrator-1164959.scope` | 0 |
| 채팅 호스트 `ao-chat-host` | `app.slice/app-orchestrator-371131.scope`(앞선 데몬이 띄운 scope) | 0 |
| gnome-shell | `session.slice/org.gnome.Shell@x11.service` | 0 |
| Xorg | `/user.slice/user-1000.slice/session-1.scope`(사용자 매니저 밖) | 0 |
| Chrome | `app.slice/app-com.google.Chrome-1162359.scope` | 0 |

즉 지금 이 PC 에서 앱과 데몬은 **`app.slice` 안의 서로 다른 scope** 에 있다. 배치 다(앱 scope ↔ 다른 `app.slice` 단위)와 같은 모양이다.

## 측정 방법

계획의 '측정 방법'을 따랐다. 도구와 원자료는 `/tmp/prio248/` 에 두었다(저장소에 넣지 않음).

- 부하: `spin`(무한 루프) 8개씩, 양쪽 모두 `taskset -c 0-3`. 경우마다 20초, 3회. 회차를 바깥 고리로 두어 배경 부하 변화가 한 경우에 몰리지 않게 했다.
- 지연: 화면 쪽 자리에 `probe`(5ms 마다 `clock_nanosleep` 으로 깨어나 늦은 µs 를 줄마다 적음)를 같은 `taskset -c 0-3` 로 둔다. p50·p99 를 적는다.
- 몫: cgroup 이 다르면 두 단위 `cpu.stat` `usage_usec` 증가분, 같으면(배치 가 1·2번) 프로세스별 utime+stime 합으로 계산했다. 화면 쪽 몫 = 화면 / (화면 + 워커).
- 끝나면 `systemctl --user stop` 으로 띄운 단위를 모두 멈췄다.

배치와 단위:

| 배치 | 화면 쪽 | 워커 쪽(1·2번) |
|---|---|---|
| 가(같은 scope) | `app.slice` scope 하나에 화면·워커 모두 | 같은 scope |
| 나 | `session.slice` scope | `app.slice` scope |
| 다(사용자 서비스 흉내) | `app.slice` scope | `app.slice` 서비스(`systemd-run --user`, scope 아님) |

경우: 1 기준(nice 0), 2 nice 10, 3 `background.slice` scope(nice 0), 4 3번 + nice 10.
참고(계획 밖): 5 최상위 새 슬라이스 `CPUWeight=1` + nice 10, 6 최상위 새 슬라이스 `CPUWeight=idle` + nice 10.

다시 돌릴 수 있는 명령줄(쪽마다 `N=8`, `CORES=0-3`):

```sh
gcc -O2 -o /tmp/prio248/spin spin.c && cp spin spin_ui && cp spin spin_w
gcc -O2 -o /tmp/prio248/probe probe.c
SIDE() { for i in $(seq 8); do printf 'taskset -c 0-3 nice -n %s /tmp/prio248/%s & ' "$2" "$1"; done; }

# 배치 나, 1번 (화면 session.slice, 워커 app.slice scope)
systemd-run --user --scope --slice=session.slice --unit=prio248-ui -- sh -c "$(SIDE spin_ui 0) taskset -c 0-3 /tmp/prio248/probe 20 /tmp/prio248/p.txt & wait" &
systemd-run --user --scope --slice=app.slice     --unit=prio248-w  -- sh -c "$(SIDE spin_w 0) wait" &
# 2번: 워커 쪽 nice 10 → SIDE spin_w 10
# 3번: 워커 쪽 --slice=background.slice
# 4번: 3번 + SIDE spin_w 10
# 배치 가: 한 scope 에 두 쪽을 함께: sh -c "$(SIDE spin_ui 0) probe ... & $(SIDE spin_w 0) wait"
# 배치 다: 화면 --slice=app.slice scope, 워커는 --scope 없이 systemd-run --user --slice=app.slice (서비스)
# 5번: 워커 scope 를 --slice=prio248lado.slice 에 띄운 뒤
systemctl --user set-property --runtime prio248lado.slice CPUWeight=1
# 6번: 같은 슬라이스에 CPUWeight=idle (cpu.idle=1)
# 20초 동안 각 단위 cgroup 의 cpu.stat usage_usec 증가분을 읽고, systemctl --user stop 으로 멈춘다.
```

전체 순서는 `/tmp/prio248/runall.sh`(1–4번)와 `runextra.sh`(5·6번)가 `measure.py <배치> <경우> <회차> 20` 을 부른다.

## 결과

화면 쪽 몫(%)은 3회 값과 평균, 지연은 3회 값(µs). 워커 코어는 워커 쪽이 평균으로 쓴 코어 수(4코어 중).

### 배치 가 (같은 scope)

| 경우 | 3회 몫 | 평균 | p50 | p99 | 워커 코어 |
|---|---|---|---|---|---|
| 1 기준 | 52.1 / 50.0 / 50.0 | **50.7** | 52 / 52 / 52 | 2890 / 2890 / 2889 | 1.97 |
| 2 nice 10 | 90.1 / 89.1 / 90.3 | **89.8** | 52 / 53 / 52 | 2993 / 3000 / 2883 | 0.41 |
| 3 background | 60.7 / 63.1 / 62.5 | **62.1** | 53 / 52 / 54 | 3998 / 3548 / 4946 | 1.52 |
| 4 background + nice | 62.4 / 61.9 / 59.5 | **61.3** | 52 / 53 / 53 | 3998 / 3996 / 3091 | 1.55 |
| 5 새 슬라이스 weight 1 + nice (참고) | 98.1 / 98.8 / 98.0 | **98.3** | 52 / 52 / 52 | 57 / 2144 / 1653 | 0.07 |
| 6 새 슬라이스 idle + nice (참고) | 99.1 / 99.4 / 99.2 | **99.2** | 52 / 52 / 53 | 674 / 64 / 871 | 0.03 |

### 배치 나 (session.slice ↔ app.slice scope)

| 경우 | 3회 몫 | 평균 | p50 | p99 | 워커 코어 |
|---|---|---|---|---|---|
| 1 기준 | 63.7 / 60.8 / 68.4 | **64.3** | 52 / 53 / 54 | 3404 / 3998 / 2998 | 1.43 |
| 2 nice 10 | 61.2 / 64.7 / 67.1 | **64.3** | 52 / 53 / 53 | 3998 / 3609 / 2993 | 1.42 |
| 3 background | 72.1 / 76.7 / 75.7 | **74.8** | 53 / 52 / 53 | 2998 / 3286 / 3279 | 1.01 |
| 4 background + nice | 75.6 / 76.6 / 71.8 | **74.7** | 52 / 52 / 873 | 2998 / 3385 / 2997 | 1.01 |
| 5 새 슬라이스 weight 1 + nice (참고) | 99.0 / 98.9 / 99.1 | **99.0** | 52 / 52 / 53 | 55 / 1026 / 58 | 0.04 |
| 6 새 슬라이스 idle + nice (참고) | 99.5 / 99.6 / 99.3 | **99.5** | 52 / 52 / 52 | 2827 / 56 / 57 | 0.02 |

### 배치 다 (app.slice scope ↔ app.slice 서비스)

| 경우 | 3회 몫 | 평균 | p50 | p99 | 워커 코어 |
|---|---|---|---|---|---|
| 1 기준 | 51.8 / 50.0 / 50.0 | **50.6** | 53 / 53 / 53 | 3999 / 3892 / 3436 | 1.98 |
| 2 nice 10 | 50.0 / 51.0 / 49.9 | **50.3** | 52 / 3993 / 53 | 1997 / 5993 / 719 | 1.99 |
| 3 background | 62.1 / 66.3 / 55.0 | **61.1** | 52 / 53 / 53 | 3056 / 3606 / 2941 | 1.55 |
| 4 background + nice | 63.1 / 61.8 / 62.2 | **62.4** | 54 / 52 / 53 | 3996 / 3428 / 4998 | 1.50 |
| 5 새 슬라이스 weight 1 + nice (참고) | 98.0 / 98.4 / 97.6 | **98.0** | 52 / 52 / 52 | 1402 / 54 / 2109 | 0.08 |
| 6 새 슬라이스 idle + nice (참고) | 99.2 / 99.3 / 99.0 | **99.2** | 52 / 52 / 52 | 55 / 2890 / 55 | 0.03 |

## 판정

- **규칙 1(nice 만):** 2번이 모든 배치에서 70% 이상이어야 한다. 가 89.8% 는 넘지만 나 64.3%, 다 50.3% 로 **맞지 않는다.** nice 는 같은 cgroup 안에서만 겨루므로, cgroup 이 다른 나·다에서는 효과가 없다. 지금 PC 의 실제 자리(앱과 데몬이 다른 scope)도 이 경우다.
- **규칙 2(nice + `background.slice` scope):** 4번이 모든 배치에서 70% 이상이고 1번보다 10%p 이상 높아야 한다. 1번보다는 모두 10%p 넘게 높지만(가 +10.6, 나 +10.4, 다 +11.8), 몫은 가 61.3%, 다 62.4% 로 **70% 에 못 미친다.**
- 그래서 계획대로 구현하지 않고 멈춘다.

### background.slice 가 계산값(77%)에 못 미친 이유

CFS 그룹 스케줄링은 그룹의 가중치를 그 그룹이 부하를 가진 CPU 들에 부하 비율대로 나눈다. 워커를 둔 `background.slice`(30)는 묶인 코어 4개에만 부하가 있어 가중치 30 을 거기에 다 쓴다. 화면 쪽 `app.slice`(100)는 Chrome·Slack·앱·다른 워커 등 20개 코어에 걸친 부하를 함께 가지고 있어, 코어 0–3 에 몫으로 오는 가중치가 100 보다 훨씬 작다. 화면이 `session.slice`(다른 부하가 적음)에 있는 배치 나에서만 75% 가까이 나왔다.

### 지연

p50 은 모든 경우에 52–54µs 로 같았다(가끔 한 회차가 수 ms). p99 는 1–4번 모두 2–5ms 로, 4번이 1번보다 가 +806µs, 다 +365µs 나빠졌고 나는 −340µs 좋아졌다. 5·6번은 p99 가 회차의 절반 이상에서 0.1ms 아래였다.

### 참고값(5·6번)이 뜻하는 것

워커를 `app.slice`·`session.slice` 와 같은 높이의 새 슬라이스에 두고 그 슬라이스 가중치를 1 이나 idle 로 낮추면, 모든 배치에서 98–99.5% 가 나왔다. 같은 높이라 위 '이유'의 희석이 일어나지 않는다. 다만 화면 쪽이 코어를 꽉 채우는 동안 워커는 0.02–0.08 코어만 받는다(거의 멈춤). `background.slice` 안의 scope 에 `CPUWeight=idle` 을 거는 것만으로는 효과가 없었다(5초 시험 63.7%). 형제 scope 끼리만 영향을 주기 때문이다.

## 개발자 결정

1단계 숫자와 함께 물었고, 개발자는 권장안(선택지 A)을 골랐다("권장으로 해줘").

- Linux: 사용자 매니저 바로 아래 새 최상위 슬라이스 `ao_lado_workers.slice`(`CPUWeight=1`)에 scope 를 만들어 옮기고 nice 10 도 건다. 계획의 `background.slice` 를 이것으로 바꾼다.
- 슬라이스 이름에 `-` 를 넣지 않는다. systemd 는 `-` 를 계층으로 읽어 `ao-lado-workers.slice` 를 `ao.slice/ao-lado.slice/...` 아래에 만든다.
- 나머지(표시, 적용 자리 두 곳, 설정 하나, 끝 확인 기준)는 계획 그대로다.

## 끝 확인 (7단계)

빌드한 실행 파일(`ao-chat-host`, `ao`)로 쟀다. 빌드는 `da3a134c22` 에서 했다. 그 뒤로 기능 코드는 바뀌지 않았다(main 병합과 문서만 더해졌다). 도구와 원자료는 `/tmp/prio248/`(저장소 밖)에 있다.

```sh
cd backend && go build -o /tmp/prio248/bin/ao ./cmd/ao && go build -o /tmp/prio248/bin/ao-chat-host ./cmd/ao-chat-host
```

### 손자 프로세스의 nice 와 cgroup

`sleep` 을 이름만 바꿔 복사한 `gc_on`·`gc_off`·`sv_on`·`sv_off` 를 채팅 호스트와 감독 프로세스의 손자로 띄웠다.

```sh
cd /tmp/prio248 && for n in gc_on gc_off sv_on sv_off; do cp /usr/bin/sleep $n; done
(AO_LADO_LOW_PRIORITY=1 setsid ./bin/ao-chat-host s-on chd/on wd -- sh -c "/tmp/prio248/gc_on 30 & wait" &)
(env -u AO_LADO_LOW_PRIORITY setsid ./bin/ao-chat-host s-off chd/off wd -- sh -c "/tmp/prio248/gc_off 30 & wait" &)
(AO_LADO_LOW_PRIORITY=1 setsid ./bin/ao agent-process supervise --session ao-x --launch l-on -- sh -c "/tmp/prio248/sv_on 30 & wait" &)
(env -u AO_LADO_LOW_PRIORITY setsid ./bin/ao agent-process supervise --session ao-y --launch l-off -- sh -c "/tmp/prio248/sv_off 30 & wait" &)
sleep 3; ps -eo pid,ppid,ni,comm,cgroup | grep -E ' (gc_on|gc_off|sv_on|sv_off|ao-chat-host|ao)\b'
tr '\0' '\n' < /proc/$(pgrep -x gc_on)/environ | grep -c AO_LADO_LOW_PRIORITY   # 0
```

| 프로세스 | 표시 | nice | cgroup (`user@1000.service` 아래) |
|---|---|---|---|
| `ao-chat-host` | 있음 | 10 | `ao_lado_workers.slice/ao-lado-worker-2011535-….scope` |
| 손자 `gc_on` | 있음 | 10 | 같은 scope |
| `ao agent-process supervise` | 있음 | 10 | `ao_lado_workers.slice/ao-lado-worker-2011539-….scope` |
| 손자 `sv_on` | 있음 | 10 | 같은 scope |
| `ao-chat-host` | 없음 | 0 | `app.slice/app-orchestrator-1164959.scope`(띄운 셸의 자리) |
| 손자 `gc_off` | 없음 | 0 | 같은 자리 |
| `ao agent-process supervise` | 없음 | 0 | 같은 자리 |
| 손자 `sv_off` | 없음 | 0 | 같은 자리 |

표시를 붙인 두 손자의 환경에는 `AO_LADO_LOW_PRIORITY` 가 없었다(0개).

### 몫과 유휴 사용량: 측정 방법

1단계의 배치 가·나·다를 그대로 쓰고, 워커 쪽을 빌드한 실행 파일로 바꿨다. 워커 쪽은 `ao-chat-host`(ch) 또는 `ao agent-process supervise`(sv)가 `spin_w` 8개를 손자로 띄운다. 표시를 붙이면 실행 파일이 스스로 `ao_lado_workers.slice` 로 옮겨 가 단위를 떠나므로, 몫은 이름(`spin_ui`·`spin_w`)으로 모든 프로세스의 utime+stime 을 더해 계산했다. 화면 쪽 몫 = 화면 / (화면 + 워커).

- 부하 있음: 쪽마다 `spin` 8개, `taskset -c 0-3`, 20초, 회차 3번. 회차를 바깥 고리로 두었다.
- 유휴: 화면 쪽 `spin_ui` 없이(지연 탐침만) 15초, 회차 3번. 워커 쪽 CPU 사용량(`w_cpu_s`, 최대 4코어 × 15초 = 60초)을 표시 있음/없음으로 비교한다.
- 회차마다 `spin_w` 와 `spin_ui` 의 nice·cgroup, 측정 스크립트 자신의 nice(`self_nice`)를 함께 적어 자리가 맞는지 확인했다.

```sh
cd /tmp/prio248
python3 measure_end.py <ga|na|da> <base|mark> <ch|sv> <회차> 20            # 부하 있음
python3 measure_end.py <ga|na|da> <base|mark> <ch|sv> idle<회차> 15 --no-ui # 유휴
# 워커 쪽 명령(표시 있음; 없음은 env -u AO_LADO_LOW_PRIORITY):
# env AO_LADO_LOW_PRIORITY=1 AO_DATA_DIR=... setsid -w ./bin/ao-chat-host s-<tag> chd-<tag> wd -- sh -c '<spin_w 8개> wait'
# env AO_LADO_LOW_PRIORITY=1 AO_DATA_DIR=... setsid -w ./bin/ao agent-process supervise --session ao-<tag> --launch l-<tag> -- sh -c '...'
```

전체 순서는 `runend.sh`(1회째), `runidle2.sh`(유휴 2회째), 분석은 `doc/analyze_end.py <jsonl>`.

### 버린 첫 시도

첫 시도는 워커 쪽 실행 파일을 `setsid` 없이 띄웠다. 표시를 받은 실행 파일은 `setpriority(PRIO_PGRP, 0, 10)` 으로 **자기 프로세스 그룹 전체**를 낮추므로, 같은 그룹에 있던 측정 셸(`runend.sh`)까지 nice 10 이 되었고 그 뒤의 기준 회차가 모두 nice 10 으로 돌았다(`w_placement` 가 기준인데 10). 실제 앱은 채팅 호스트를 `Setsid` 로 띄우고 터미널 워커는 자기 창에서 돌므로 제품 결함은 아니다. 결과를 `end-invalid-pgrp.jsonl` 로 옮겨 버리고, 워커 쪽 명령에 `setsid -w` 를 넣고 `self_nice`·`ui_placement` 를 적게 고친 뒤 처음부터 다시 쟀다.

### 결과 — 1회째 (`end.jsonl`, 72행)

모든 행에서 `self_nice` 는 0, `spin_ui` 는 nice 0 으로 화면 자리에, `spin_w` 는 기준이면 그 배치의 자리(nice 0), 표시가 있으면 `ao_lado_workers.slice`(nice 10)에 있었다.

부하 있음 — 화면 쪽 몫(%):

| 배치 | 실행 파일 | 기준(회차) | 평균 | 표시(회차) | 평균 | 차이 | 지연 p99 기준→표시(µs, 중앙값) |
|---|---|---|---|---|---|---|---|
| 가 | ch | 52.1 / 52.3 / 50.5 | 51.6 | 97.8 / 96.7 / 97.8 | 97.4 | +45.8%p | 2954 → 2866 |
| 가 | sv | 49.2 / 48.5 / 50.6 | 49.4 | 97.7 / 96.7 / 97.9 | 97.4 | +48.0%p | 2969 → 1935 |
| 나 | ch | 68.0 / 77.5 / 69.5 | 71.7 | 98.9 / 99.0 / 98.9 | 98.9 | +27.3%p | 3491 → 1151 |
| 나 | sv | 72.9 / 77.1 / 73.8 | 74.6 | 98.8 / 99.0 / 99.0 | 98.9 | +24.3%p | 3367 → 995 |
| 다 | ch | 49.2 / 50.1 / 51.0 | 50.1 | 97.0 / 96.5 / 97.3 | 96.9 | +46.8%p | 4992 → 2492 |
| 다 | sv | 52.2 / 50.7 / 48.6 | 50.5 | 96.4 / 97.2 / 97.6 | 97.1 | +46.6%p | 4996 → 2310 |

**부하 기준은 맞았다.** 모든 배치·실행 파일에서 표시 쪽 화면 몫이 70% 이상이고 기준보다 10%p 이상 높다. 지연 p99 는 나빠지지 않고 줄었다.

유휴 — 워커 쪽 CPU 사용량 `w_cpu_s`(초, 최대 60):

| 배치 | 실행 파일 | 기준(회차) | 표시(회차) | 표시/기준 |
|---|---|---|---|---|
| 가 | ch | 59.5 / 59.1 / 59.9 | 54.7 / 49.9 / 59.6 | 92.0% |
| 가 | sv | 59.7 / 57.5 / 59.5 | 57.6 / 21.0 / 47.4 | 71.3% |
| 나 | ch | 59.8 / 52.6 / 57.6 | 60.0 / 22.2 / 28.4 | 65.1% |
| 나 | sv | 59.7 / 56.8 / 57.3 | 54.2 / 18.4 / 32.0 | 60.2% |
| 다 | ch | 59.5 / 55.7 / 56.8 | 39.2 / 29.1 / 37.1 | 61.3% |
| 다 | sv | 58.2 / 59.9 / 57.8 | 40.5 / 59.1 / 44.9 | 82.1% |

**유휴 기준(95% 이상)에 여섯 쌍 모두 못 미쳤다.** 이 회차들이 돌던 11:41 무렵 부하 평균은 46.5 였고, 20코어가 모두 98~100% 바빴다. 다른 세션의 `java` 빌드(실제 데몬의 `app.slice/app-orchestrator-1164959.scope`, nice 0)가 코어 0-3 에도 올라와 있었다. `CPUWeight=1` + nice 10 인 워커는 화면 쪽뿐 아니라 이 PC 의 모든 다른 사용자 프로세스에 양보하므로, "화면 쪽 부하가 없을 때"라는 전제가 맞지 않았다. 이 회차에는 다른 부하를 재는 값이 없었다.

### 결과 — 유휴 2회째 (`end-idle2.jsonl`, 36행)

계획대로 숫자를 고르지 않고 같은 측정을 한 번 더 돌렸다. 이번에는 다른 부하를 함께 적었다. 시작 전에 코어 0-3 의 다른 부하가 10초 동안 0.4코어 아래가 될 때까지 기다렸다(`quiet.py 90`, 1120초 기다림, 12:18:20 시작, 시작 때 코어 0-3 0.34코어·전체 2.57코어). 회차마다 코어 0-3 에서 `spin_ui`·`spin_w` 를 뺀 바쁜 시간(`other_cores`)도 적었다.

```sh
cd /tmp/prio248 && ./runidle2.sh      # quiet.py 90 → measure_end.py ... idle<회차> 15 --no-ui
python3 doc/analyze_end.py end-idle2.jsonl
```

| 배치 | 실행 파일 | 기준(회차) | 표시(회차) | 표시/기준 |
|---|---|---|---|---|
| 가 | ch | 60.0 / 60.1 / 60.0 | 60.0 / 60.0 / 60.0 | 100.0% |
| 가 | sv | 60.0 / 60.0 / 59.5 | 58.0 / 59.9 / 53.7 | 95.6% |
| 나 | ch | 60.1 / 60.0 / 57.8 | 60.0 / 59.8 / 58.8 | 100.4% |
| 나 | sv | 60.0 / 60.0 / 60.0 | 59.9 / 59.9 / 57.6 | 98.6% |
| 다 | ch | 60.0 / 60.0 / 59.6 | 60.0 / 59.8 / 56.0 | 97.9% |
| 다 | sv | 60.0 / 60.1 / 59.8 | 60.0 / 60.0 / 59.9 | 100.1% |

**유휴 기준은 2회째에 여섯 쌍 모두 맞았다.** 가장 낮은 가/sv(95.6%)는 3회차의 53.7초 때문인데, 그 회차의 `other_cores` 가 0.42 로 다른 부하가 겹쳤다. 다른 회차의 `other_cores` 는 거의 0.0~0.03 이었다.

정리: 다른 부하가 없으면 표시를 붙인 워커도 CPU 를 다 쓴다. 다른 세션이 PC 를 채우고 있으면 표시를 붙인 워커는 그 세션들에도 양보해 느려진다. 이는 `CPUWeight=1` 을 고른 결과이며 ADR 0030 에 적었다.

### 테스트 시간 제한

화면 쪽 부하(`spin_ui` 8개, 코어 0-3, `app.slice` scope)를 건 채, 빌드한 `ao agent-process supervise` 아래에서 `go test -count=1 ./internal/service/ladoqueue/` 를 코어 0-3 에 묶어 돌렸다. 낮추지 않은 쪽은 `env -u AO_LADO_LOW_PRIORITY`, 낮춘 쪽은 `AO_LADO_LOW_PRIORITY=1` 이다. 각 회차 전에 코어 0-3 이 조용해질 때까지 기다렸고(`quiet.py 60`), 빌드 캐시는 미리 데웠다. 이 측정은 최신 main(#256)을 합친 `963677a5f4` 의 소스로 돌았다.

```sh
cd /tmp/prio248 && ./timecheck.sh     # 결과: timecheck.jsonl, 로그: timecheck-base.log, timecheck-mark.log
# 핵심 명령(표시 있음):
# setsid -w env AO_LADO_LOW_PRIORITY=1 AO_DATA_DIR=... ./bin/ao agent-process supervise --session ao-<tag> --launch l-<tag> -- \
#   taskset -c 0-3 go test -count=1 ./internal/service/ladoqueue/
```

| 경우 | 시작(조용함 확인) | 걸린 시간 | 테스트 보고 시간 | 종료 코드 | 시간 초과 |
|---|---|---|---|---|---|
| 그대로(표시 없음) | 12:45:24, 코어 0-3 0.36코어 | 46.1초 | 44.7초 | 0 | 없음 |
| 낮춤(표시 있음) | 12:47:22, 코어 0-3 0.32코어 | 528.7초 | 508.0초 | 0 | 없음 |

**시간 초과는 없었지만 낮춘 쪽은 약 11.5배 걸렸고, Go 테스트 기본 제한(10분)의 85% 에 닿았다.** 화면이 같은 코어를 꽉 채우는 동안 낮춘 워커는 코어를 거의 받지 못한다(부하 측정의 화면 몫 96~99%). 실제 화면은 이렇게 오래 코어를 채우지 않지만, 화면 쪽이 계속 바쁜 PC 에서는 긴 테스트가 시간 제한에 걸릴 수 있다. 그때는 설정 → 실행의 스위치로 끈다(계획의 '위험과 대응'). PR 본문의 알려진 한계에 적었다.

