# 2026-12-28 LADO 워커 CPU 우선순위 — 1단계 측정 (#248)

- 이슈: [#248](https://github.com/LJY981008/agent-orchestrator-fork/issues/248)
- 계획: 리비전 1(`lado-plan-137b2297`). 1단계는 코드를 바꾸지 않고 재며, '결정 규칙'으로 Linux 방식을 고른다.
- 결과: **결정 규칙의 두 조건이 모두 맞지 않았다.** 계획대로 구현하지 않고 숫자와 함께 멈춰 개발자 결정을 받는다. 참고값으로 계획에 없는 두 경우(5·6번)를 더 쟀다.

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
