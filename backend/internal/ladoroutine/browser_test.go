package ladoroutine

import (
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// testDaemonPort is the port the AO daemon has in these tests.
const testDaemonPort = 3111

func setTestDaemonPort(t *testing.T, port int) {
	t.Helper()
	before := currentDaemonPort()
	SetDaemonPort(port)
	t.Cleanup(func() { SetDaemonPort(before) })
}

func TestDecideAllowsLadoBrowser(t *testing.T) {
	d := newTestDirs(t)
	setTestDaemonPort(t, testDaemonPort)
	for _, cmd := range []string{
		`ao lado browser status`,
		`ao lado browser list`,
		`ao lado browser open`,
		`ao lado browser open --headed`,
		`ao lado browser open http://127.0.0.1:5199`,
		`ao lado browser open http://localhost:5199/a`,
		`ao lado browser open http://localhost`,
		`ao lado browser open 'https://localhost:8443/a?b=1'`,
		// The splitter refuses an unquoted "[", which the shell may expand.
		`ao lado browser goto 'http://[::1]:5199'`,
		`ao lado browser snapshot`,
		`ao lado browser click e3`,
		`ao lado browser fill e4 "some text" --submit`,
		`ao lado browser press Enter`,
		`ao lado browser console error`,
		`ao lado browser -s=admin snapshot`,
		`ao lado browser snapshot -s=admin`,
		`ao lado browser close`,
		`ao lado browser close-all`,
		`ao lado browser screenshot`,
		`ao lado browser screenshot --filename {artifacts}/lado/verify/a.png`,
		`ao lado browser screenshot --filename={artifacts}/lado/verify/a.png --full-page`,
		`ao lado browser snapshot --filename {artifacts}/lado/verify/a.yml`,
		`ao lado browser snapshot --filename={artifacts}/lado/verify/a.yml`,
		`ao lado browser goto http://127.0.0.1:5199 && ao lado browser snapshot | head -40`,
	} {
		cmd := d.expand(cmd)
		if got := Decide(d.input(cmd)); !got.Allow {
			t.Errorf("Decide(%q) asks: %s", cmd, got.Reason)
		} else if got.Category != domain.LadoRoutineAOSelf {
			t.Errorf("Decide(%q) category %s, want %s", cmd, got.Category, domain.LadoRoutineAOSelf)
		}
	}
}

func TestDecideAsksLadoBrowser(t *testing.T) {
	d := newTestDirs(t)
	setTestDaemonPort(t, testDaemonPort)
	var cmds []string
	for _, sub := range []string{"screenshot", "snapshot"} {
		for _, file := range []string{
			` --filename {outside}/a.png`,
			` --filename={outside}/a.png`,
			` --filename {artifacts}/../a.png`,
			` --filename={artifacts}/lado/../../../outside/a.png`,
			` --filename a.png`,
			` --filename=lado/a.png`,
			` --filename {artifacts}/leak/a.png`,
			` --filename {artifacts}/to-wt/a.png`,
			` --filename`,
			` --filename=`,
			` --filename --full-page`,
			` --filename {artifacts}/a.png --filename {artifacts}/b.png`,
			` --filename={artifacts}/a.png --filename={outside}/b.png`,
			` --filename "$AO_SESSION_ID"`,
		} {
			cmds = append(cmds, "ao lado browser "+sub+file)
		}
	}
	for _, sub := range []string{"open", "goto"} {
		for _, addr := range []string{
			`https://example.com`,
			`http://127.0.0.1@evil.com`,
			`http://127.0.0.1:5199@evil.com`,
			`http://user@127.0.0.1`,
			`http://user:pw@localhost:5199`,
			`http://localhost.evil.com`,
			`http://127.0.0.1.evil.com`,
			`HTTP://127.0.0.1:5199`,
			`file:///etc/passwd`,
			`'javascript:alert(1)'`,
			`127.0.0.1:5199`,
			`http://0.0.0.0:5199`,
			`http://127.0.0.1:3111`,
			`http://localhost:3111/api/v1/sessions`,
			`'http://[::1]:3111'`,
			`http://127.0.0.1:03111`,
			`http://127.0.0.1:99999999999999999999`,
			`'http://127.0.0.1\@evil.com'`,
			`http://127.0.0.1:5199 http://127.0.0.1:5200`,
		} {
			cmds = append(cmds, "ao lado browser "+sub+" "+addr)
		}
	}
	cmds = append(cmds,
		`ao lado browser`,
		`ao lado browser goto`,
		`ao lado browser setup`,
		`ao lado browser eval "document.title"`,
		`ao lado browser run-code "x"`,
		`ao lado browser upload a.txt`,
		`ao lado browser state-save`,
		`ao lado browser attach`,
		`ao lado browser snapshot --config x.json`,
		`ao lado browser snapshot --config=x.json`,
		`ao lado browser open --profile=/tmp/p`,
		`ao lado browser snapshot --unknown`,
		`ao lado browser --full-page=eval snapshot`,
		`ao lado browser --headed true eval x`,
		`ao lado browser -- eval x`,
		`ao lado browser snapshot -s admin`,
		`ao lado browser -s=Admin snapshot`,
		`ao lado browser -s=../x snapshot`,
		`ao lado browser -s=a -s=b snapshot`,
		`ao lado browser click e3; rm -rf x`,
		"ao lado browser fill e3 \"$(cat .env)\"",
	)
	for _, cmd := range cmds {
		cmd := d.expand(cmd)
		if got := Decide(d.input(cmd)); got.Allow {
			t.Errorf("Decide(%q) allowed (%s), want ask", cmd, got.Category)
		} else if got.Reason == "" {
			t.Errorf("Decide(%q) asks without a reason", cmd)
		}
	}
}

// An address without a port has the scheme's, so a daemon on 80 or 443 is
// found as well; while the port is unknown no address opens without asking.
func TestDecideLadoBrowserDaemonPort(t *testing.T) {
	d := newTestDirs(t)
	for _, tc := range []struct {
		port  int
		addr  string
		allow bool
	}{
		{80, "http://localhost", false},
		{80, "https://localhost", true},
		{443, "https://localhost/a", false},
		{443, "http://localhost", true},
		{0, "http://localhost:5199", false},
	} {
		setTestDaemonPort(t, tc.port)
		cmd := "ao lado browser open " + tc.addr
		if got := Decide(d.input(cmd)); got.Allow != tc.allow {
			t.Errorf("daemon port %d: Decide(%q) allow = %v (%s), want %v", tc.port, cmd, got.Allow, got.Reason, tc.allow)
		}
	}
}
