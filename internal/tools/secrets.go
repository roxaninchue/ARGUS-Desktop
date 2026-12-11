package tools

import (
	"context"
	"strings"
)

// 0.40.0 secure forms. A tool call can name a saved secret ({{secret:<id>.<field>}}, or its environment variable
// ARGUS_SECRET_<ID>_<FIELD>). Run asks Env.Secrets to fill it in just before the handler runs, and cleans the
// result before it is returned, so the value is never in the model's context, a trace or the chat. The values
// come from internal/vault, which the app plugs in here (this package doesn't know where secrets live).

// SecretFiller resolves secret references in one call and cleans outputs. The app implements it with internal/vault.
type SecretFiller interface {
	// FillCall resolves references in rawArgs for agent. env is NAME=value pairs for the process the tool starts
	// (a terminal command never has the value in its text); scrub cleans this call's output (it also hides short
	// values this call used). err is a refusal whose text can go back to the model.
	FillCall(agent, tool, rawArgs, shell string) (args string, env []string, scrub func(string) string, err error)
	// ScrubAll hides every stored secret value in s.
	ScrubAll(s string) string
}

type envKey struct{}

// WithEnv adds NAME=value pairs that processes started under ctx get (Shell.RunCtx, RunOrKeep, background jobs).
func WithEnv(ctx context.Context, env []string) context.Context {
	if len(env) == 0 {
		return ctx
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, envKey{}, append(EnvFrom(ctx), env...))
}

// EnvFrom is the extra environment WithEnv put on ctx (nil = none).
func EnvFrom(ctx context.Context) []string {
	if ctx == nil {
		return nil
	}
	l, _ := ctx.Value(envKey{}).([]string)
	return append([]string(nil), l...)
}

// HasSecretRef is a quick check before FillCall: does the call mention a secret at all?
func HasSecretRef(s string) bool {
	return strings.Contains(s, "{{") && (strings.Contains(s, "secret:") || strings.Contains(s, "secret.")) || strings.Contains(s, "ARGUS_SECRET_")
}

// fillSecrets runs before a handler. It returns the env to run with, the arguments to use and the scrubber, or a
// "Not run" result.
func (e *Env) fillSecrets(name, raw string) (string, []string, func(string) string, string) {
	if e == nil || e.Secrets == nil || !HasSecretRef(raw) {
		return raw, nil, nil, ""
	}
	shell := ""
	if e.Shell != nil {
		shell = e.Shell.Kind()
	}
	agent := e.Agent
	if agent == "" {
		agent = "argus"
	}
	args, env, scrub, err := e.Secrets.FillCall(agent, name, raw, shell)
	if err != nil {
		return "", nil, nil, "Not run: " + e.Secrets.ScrubAll(err.Error()) + "."
	}
	return args, env, scrub, ""
}

func (e *Env) scrubOut(s string, scrub func(string) string) string {
	if scrub != nil {
		s = scrub(s)
	}
	if e != nil && e.Secrets != nil {
		s = e.Secrets.ScrubAll(s)
	}
	return s
}
