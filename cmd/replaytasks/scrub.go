package main

import (
	"strings"
)

// modulePlaceholder stands in a task's test patch for the module path, which names the module's owner. Export
// and validation put the base commit's module path back before the patch is applied.
const modulePlaceholder = "{{module}}"

// namedReason is the skip reason for a candidate whose test patch still names someone after scrubbing.
const namedReason = "test patch names someone"

// modulePath is the module path in rev's go.mod, or "" when it has none.
func modulePath(repo, rev string) string {
	out, err := git(repo, "show", rev+":go.mod")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && f[0] == "module" {
			return strings.Trim(f[1], `"`)
		}
	}
	return ""
}

// scrubPatch keeps names out of a test patch without changing what it does to the tree it applies to. The module
// path becomes modulePlaceholder on every line (restoreModule puts it back), and the -redact words are replaced
// on added lines only: removed and context lines must match the base as it is, so a name there is left for
// namesLeft to find. Build directives are never touched.
func scrubPatch(patch, module string, red []redaction) string {
	if module != "" {
		patch = strings.ReplaceAll(patch, module, modulePlaceholder)
	}
	if len(red) == 0 {
		return patch
	}
	lines := strings.Split(patch, "\n")
	for i, line := range lines {
		if !strings.HasPrefix(line, "+") || strings.HasPrefix(line, "+++ ") {
			continue
		}
		body := strings.TrimSpace(line[1:])
		if strings.HasPrefix(body, "//go:") || strings.HasPrefix(body, "// +build") {
			continue
		}
		for _, r := range red {
			line = r.re.ReplaceAllString(line, r.With)
		}
		lines[i] = line
	}
	return strings.Join(lines, "\n")
}

// restoreModule puts the module path back where scrubPatch left modulePlaceholder.
func restoreModule(patch, module string) string {
	if module == "" {
		return patch
	}
	return strings.ReplaceAll(patch, modulePlaceholder, module)
}

// namesLeft lists the -redact words a scrubbed patch still carries.
func namesLeft(patch string, red []redaction) []string {
	var out []string
	for _, r := range red {
		if r.re.MatchString(patch) {
			out = append(out, r.Word)
		}
	}
	return out
}

// taskPatch is a candidate's test patch as git has it, the scrubbed patch a task ships, and the words the
// scrubbed patch still names.
func taskPatch(o mineOptions, c *candidate) (orig, scrubbed string, left []string, err error) {
	orig, err = testPatch(o.Repo, c)
	if err != nil {
		return "", "", nil, err
	}
	scrubbed = scrubPatch(orig, modulePath(o.Repo, c.Parent), o.Redact)
	return orig, scrubbed, namesLeft(scrubbed, o.Redact), nil
}
