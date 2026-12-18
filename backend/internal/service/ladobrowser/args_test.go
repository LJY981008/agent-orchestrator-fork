package ladobrowser

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckArgsPasses(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"--help"},
		{"open"},
		{"open", "http://127.0.0.1:5199"},
		{"open", "--headed", "http://127.0.0.1:5199"},
		{"snapshot"},
		{"snapshot", "--filename", "/abs/home.yml"},
		{"screenshot", "--filename", "/abs/x.png", "--full-page"},
		{"screenshot", "--filename=/abs/x.png"},
		{"click", "e3"},
		{"fill", "e5", "some text", "--submit"},
		{"console", "error"},
		{"close"},
		{"close-all"},
		{"list"},
		{"-s", "admin", "open", "http://127.0.0.1:5199"},
		{"-s=admin", "snapshot"},
		{"--session", "admin-2", "close"},
		{"--session=a", "close"},
		{"open", "-s=abcdefghijklmnop"},
		{"mousewheel", "--", "0", "-300"},
		{"type", "--", "--profile"}, // after --, text to type
		{"-h"},
		{"-v"},
	} {
		if err := CheckArgs(args); err != nil {
			t.Errorf("CheckArgs(%q) = %v, want nil", args, err)
		}
	}
}

func TestCheckArgsRefusesCommands(t *testing.T) {
	for _, cmd := range []string{"attach", "kill-all", "show", "install", "install-browser"} {
		for _, args := range [][]string{
			{cmd},
			{cmd, "extra"},
			{"-s", "admin", cmd},
			{"--json", cmd},
			{"--", cmd},
			{"--filename", "x", cmd},
		} {
			if err := CheckArgs(args); !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), cmd) {
				t.Errorf("CheckArgs(%q) = %v, want a refusal naming %s", args, err, cmd)
			}
		}
	}
}

func TestCheckArgsRefusesFlags(t *testing.T) {
	for _, flag := range []string{"profile", "persistent", "extension", "cdp", "endpoint", "browser", "config"} {
		for _, args := range [][]string{
			{"open", "--" + flag, "value"},
			{"open", "--" + flag + "=value"},
			{"open", "--" + flag},
			{"--" + flag, "value", "open"},
			{"open", "--no-" + flag},
			{"open", "--" + strings.ToUpper(flag[:1]) + flag[1:] + "=value"},
		} {
			if err := CheckArgs(args); !errors.Is(err, ErrRefused) {
				t.Errorf("CheckArgs(%q) = %v, want a refusal", args, err)
			}
		}
	}
}

func TestCheckArgsRefusesSessionNames(t *testing.T) {
	for _, name := range []string{"Admin", "a_b", "a/b", "../x", "abcdefghijklmnopq", "", "a b", "ä"} {
		for _, args := range [][]string{
			{"-s", name, "open"},
			{"-s=" + name, "open"},
			{"--session", name, "open"},
			{"--session=" + name, "open"},
		} {
			if err := CheckArgs(args); !errors.Is(err, ErrRefused) {
				t.Errorf("CheckArgs(%q) = %v, want a refusal", args, err)
			}
		}
	}
	for _, args := range [][]string{
		{"-s"},               // no name
		{"-s", "--json"},     // the next argument is a flag
		{"--session"},        // no name
		{"--no-session"},     // unsets the name
		{"-s=a", "-s=b"},     // two names
		{"-s", "a", "-s=b"},  // two names
		{"-sadmin", "open"},  // a bundle of single-letter flags
		{"-x", "open"},       // another single-dash flag
		{"mousewheel", "-3"}, // a negative number before --
		{"--=x", "open"},     // no flag name
	} {
		if err := CheckArgs(args); !errors.Is(err, ErrRefused) {
			t.Errorf("CheckArgs(%q) = %v, want a refusal", args, err)
		}
	}
}
