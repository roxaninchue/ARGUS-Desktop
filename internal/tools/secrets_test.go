package tools

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"
)

const testSecret = "sk-TESTONLY-0123456789abcdef"

// fakeFiller stands in for internal/vault: {{secret:t.key}} becomes ${ARGUS_SECRET_T_KEY} with the value in env.
type fakeFiller struct{ calls []string }

func (f *fakeFiller) FillCall(agent, tool, raw, shell string) (string, []string, func(string) string, error) {
	f.calls = append(f.calls, agent+" "+tool)
	if strings.Contains(raw, "{{secret:denied}}") {
		return "", nil, nil, errors.New("\"Denied\" isn't shared with you")
	}
	if tool != "run_shell" {
		return "", nil, nil, errors.New("saved secrets can't be used in " + tool)
	}
	out := strings.ReplaceAll(raw, "{{secret:t.key}}", "${ARGUS_SECRET_T_KEY}")
	return out, []string{"ARGUS_SECRET_T_KEY=" + testSecret}, func(s string) string { return strings.ReplaceAll(s, testSecret, "[secret t.key]") }, nil
}

func (f *fakeFiller) ScrubAll(s string) string {
	return strings.ReplaceAll(s, testSecret, "[secret t.key]")
}

func secretEnv(t *testing.T, f SecretFiller) *Env {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("posix shell")
	}
	return &Env{Shell: NewShell("sh", "/bin/sh", t.TempDir()), Yolo: true, Secrets: f, Agent: "bot:nova", Jobs: &Jobs{}}
}

func TestRunFillsSecretAsEnvAndScrubs(t *testing.T) {
	f := &fakeFiller{}
	e := secretEnv(t, f)
	out := Run(e, "run_shell", `{"command":"printf 'len=%s\\n' \"${#ARGUS_SECRET_T_KEY}\"; echo \"{{secret:t.key}}\""}`)
	if strings.Contains(out, testSecret) {
		t.Fatalf("raw value reached the result: %s", out)
	}
	if !strings.Contains(out, "len=28") || !strings.Contains(out, "[secret t.key]") {
		t.Fatalf("the process didn't get the value: %s", out)
	}
	if len(f.calls) != 1 || f.calls[0] != "bot:nova run_shell" {
		t.Fatalf("calls %v", f.calls)
	}
}

func TestRunRefusesWithoutRunning(t *testing.T) {
	e := secretEnv(t, &fakeFiller{})
	out := Run(e, "run_shell", `{"command":"touch ran.txt; echo {{secret:denied}}"}`)
	if !strings.HasPrefix(out, "Not run: ") || !strings.Contains(out, "isn't shared") {
		t.Fatalf("%s", out)
	}
	if r := Run(e, "file_list", `{"path":"."}`); strings.Contains(r, "ran.txt") {
		t.Fatal("a refused call must not run")
	}
	if out := Run(e, "file_write", `{"path":"x.txt","content":"{{secret:t.key}}"}`); !strings.Contains(out, "can't be used in file_write") {
		t.Fatalf("%s", out)
	}
}

// A tool that prints a stored value it was never given (cat of a key file, a keychain dump) is cleaned too.
func TestRunScrubsEveryResult(t *testing.T) {
	e := secretEnv(t, &fakeFiller{})
	out := Run(e, "run_shell", `{"command":"echo `+testSecret+`"}`)
	if strings.Contains(out, testSecret) {
		t.Fatalf("%s", out)
	}
}

func TestBackgroundJobGetsSecretEnv(t *testing.T) {
	e := secretEnv(t, &fakeFiller{})
	out := Run(e, "run_shell", `{"command":"sleep 0.2; echo got ${#ARGUS_SECRET_T_KEY} {{secret:t.key}}","background":true}`)
	if !strings.Contains(out, "Started job") {
		t.Fatalf("%s", out)
	}
	time.Sleep(600 * time.Millisecond)
	log := Run(e, "job_log", `{}`)
	if strings.Contains(log, testSecret) || !strings.Contains(log, "got 28") {
		t.Fatalf("job log: %s", log)
	}
}

func TestSandboxRefusesSecrets(t *testing.T) {
	e := secretEnv(t, &fakeFiller{})
	e.ExecOverride = func(ctx context.Context, cmd string, to time.Duration) (string, bool) { return "ran " + cmd, true }
	if out := Run(e, "run_shell", `{"command":"echo {{secret:t.key}}"}`); !strings.Contains(out, "isolated Linux computer") {
		t.Fatalf("%s", out)
	}
}

func TestEnvContext(t *testing.T) {
	if EnvFrom(context.Background()) != nil || EnvFrom(nil) != nil {
		t.Fatal("empty")
	}
	c := WithEnv(WithEnv(context.Background(), []string{"A=1"}), []string{"B=2"})
	if strings.Join(EnvFrom(c), ",") != "A=1,B=2" {
		t.Fatal(EnvFrom(c))
	}
	if !HasSecretRef(`{"c":"{{secret:x}}"}`) || !HasSecretRef("$ARGUS_SECRET_X_KEY") || HasSecretRef("ls -la") {
		t.Fatal("HasSecretRef")
	}
}
