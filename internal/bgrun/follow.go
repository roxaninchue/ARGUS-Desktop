package bgrun

import (
	"context"
	"errors"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"regexp"
	"strings"
	"time"
)

// Device runs one tool call on this computer. ok is false when the tool failed (its result is
// still sent back, so the model can say so honestly).
type Device func(ctx context.Context, call ToolCall) (result string, ok bool)

// Follower follows one run to its final, answering device tool calls on the way.
type Follower struct {
	API    API
	Device Device
	// OnDelta gets streamed reply text (reset=true: drop what this step showed so far). Optional:
	// only a run the user is watching in the foreground streams.
	OnDelta func(text string, reset bool)
	// OnEvent sees every run event and OnCall every device tool call before it runs (the chat's
	// working pill and delivery status read them through internal/runevents). Optional.
	OnEvent func(e Event)
	OnCall  func(c ToolCall)
	// NewTools, after a batch of device calls ran, returns the tool schemas to add to the run from
	// its next step (find_tools turned tools on), or nil. The gateway merges them by name. Optional;
	// only an API with ToolResultsWithTools sends them.
	NewTools func(calls []ToolCall) any
	// Sleep waits between polls; tests replace it. It returns early when ctx ends.
	Sleep func(ctx context.Context, d time.Duration) error
	// Poll is the first wait between polls (it grows to MaxPoll while nothing happens).
	Poll, MaxPoll time.Duration
	// NetTries is how many failed polls in a row end the follow (the run stays on the gateway
	// and the next resume picks it up).
	NetTries int
	// Extend (0.24.5): a run the gateway stopped at its step limit ("The run stopped after 12 steps") carries on
	// in a new run instead of ending in "Couldn't finish". Extend gets the stopped run's id and what this computer
	// ran for it so far, starts the next run and returns its id. Optional: without it the run ends as before.
	Extend func(ctx context.Context, from string, done []DoneStep) (string, error)
	// MaxExtends caps how many times one request is carried on (default DefaultMaxExtends).
	MaxExtends int
	// OnExtend is told the run that now carries the request (the app keeps it for resumes). Optional.
	OnExtend func(from, to string)
	// Untested (0.25.3) reads what this computer ran for the request and returns why the work isn't
	// proven ("" when it is): something changed and nothing tested it since, or the last test failed.
	// Verify starts a run that tests and fixes it (like Extend), at most MaxVerifies times; after that
	// the final carries Untested. Both optional.
	Untested    func(done []DoneStep) string
	Verify      func(ctx context.Context, from string, done []DoneStep, reply, note string) (string, error)
	MaxVerifies int
}

// DefaultMaxExtends: with the gateway's 12 steps a run, one request gets about 100 steps before it stops.
const DefaultMaxExtends = 8

// DefaultMaxVerifies caps the runs started to test one request's untested work (0.25.3).
const DefaultMaxVerifies = 2

// DoneStep is one tool call this computer ran for a run, and what came back.
type DoneStep struct {
	Name   string
	Args   string
	Result string
	OK     bool
}

// stepLimitRe is a failed run that ran out of steps (not a real failure: the work just needs more of them).
var stepLimitRe = regexp.MustCompile(`(?i)\b(stopped|ended|halted|ran out|out of|used up|hit|reached)\b[^.]{0,40}\b(steps?|step limit|step budget|turns?)\b|\bstep[ _-]?(limit|budget|cap)\b|\bmax(imum)?[ _-]?(steps|turns)\b|\btoo many (steps|turns|tool calls)\b`)

// StepLimit reports a failed run that stopped only because it ran out of steps.
func StepLimit(code, reason string) bool {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "steps", "step_limit", "max_steps", "too_many_steps", "steps_exhausted", "max_turns", "turn_limit":
		return true
	}
	return stepLimitRe.MatchString(reason)
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// ErrLost is a follow that gave up on the network; the run is still on the gateway.
var ErrLost = errors.New("lost touch with the run")

// Follow polls run id (events after `after`) until it is done or failed. action marks a request
// that had an ack (its done shows "Done ✓ …"). It returns ctx.Err() when ctx ends first: the run
// keeps going on the gateway and can be followed again.
func (f *Follower) Follow(ctx context.Context, id string, after int, action bool) (Final, error) {
	sleep := f.Sleep
	if sleep == nil {
		sleep = sleepCtx
	}
	poll, maxPoll := f.Poll, f.MaxPoll
	if poll <= 0 {
		poll = 500 * time.Millisecond
	}
	if maxPoll <= 0 {
		maxPoll = 3 * time.Second
	}
	tries := f.NetTries
	if tries <= 0 {
		tries = 6
	}
	fin := Final{RunID: id, Action: action, DeviceOK: true}
	var done, failed *Event
	answered := map[string]bool{} // tool calls already answered (a slow status never re-runs a tool)
	wait, fails := poll, 0
	var log []DoneStep // what this computer ran for the request, across every run that carried it
	verifies := 0      // 0.25.3: runs started to test untested work
	extends, maxExt := 0, f.MaxExtends
	if maxExt == 0 {
		maxExt = DefaultMaxExtends
	}
	for {
		if err := ctx.Err(); err != nil {
			return fin, err
		}
		v, err := f.API.Get(ctx, id, after)
		if err != nil {
			if ctx.Err() != nil {
				return fin, ctx.Err()
			}
			if c := StatusOf(err); c == 404 || c == 410 {
				fin.Kind, fin.Code = KindFailed, "gone"
				fin.Reason = "This task is no longer on " + brand.NAME + " Cloud, so I can't tell how it ended."
				fin.Try = "Ask again and I'll start it fresh."
				return fin, nil
			}
			fails++
			if fails >= tries {
				return fin, ErrLost
			}
			if err := sleep(ctx, backoff(fails)); err != nil {
				return fin, err
			}
			continue
		}
		fails = 0
		moved := len(v.Events) > 0
		for i := range v.Events {
			e := v.Events[i]
			if f.OnEvent != nil {
				f.OnEvent(e)
			}
			switch e.Type {
			case "delta":
				if f.OnDelta != nil && e.Text != "" {
					f.OnDelta(e.Text, false)
				}
			case "reset":
				if f.OnDelta != nil {
					f.OnDelta("", true)
				}
			case "done":
				done = &e
			case "failed":
				failed = &e
			case "error":
				if failed == nil {
					failed = &e
				}
			}
		}
		if v.NextAfter > after {
			after = v.NextAfter
		}
		switch {
		case v.Status == StDone:
			fin.Kind = KindDone
			if done != nil {
				fin.Reply, fin.Receipt, fin.Cut = done.Reply, done.Receipt, done.Cut
			}
			if strings.TrimSpace(fin.Reply) == "" {
				fin.Reply = v.Reply
			}
			if f.Untested != nil && fin.Cut == "" {
				if why := f.Untested(log); why != "" {
					maxV := f.MaxVerifies
					if maxV == 0 {
						maxV = DefaultMaxVerifies
					}
					if f.Verify != nil && verifies < maxV {
						nid, err := f.Verify(ctx, id, log, fin.Reply, why)
						if ctx.Err() != nil {
							return fin, ctx.Err()
						}
						if err == nil && nid != "" {
							// The same request goes on in a run that tests the work; same follow, same bubble.
							if f.OnDelta != nil {
								f.OnDelta("", true)
							}
							if f.OnExtend != nil {
								f.OnExtend(id, nid)
							}
							verifies++
							id, fin.RunID, after = nid, nid, 0
							fin.Kind, fin.Reply, fin.Receipt = "", "", nil
							done, failed = nil, nil
							answered = map[string]bool{}
							wait = poll
							continue
						}
					}
					fin.Untested = true
				}
			}
			return fin, nil
		case v.Status == StFailed || v.Status == StCancelled || v.Status == StExpired:
			code, reason, try := failReason(v, failed)
			if v.Status == StFailed && StepLimit(code, reason) {
				if f.Extend != nil && extends < maxExt {
					nid, err := f.Extend(ctx, id, log)
					if ctx.Err() != nil {
						return fin, ctx.Err()
					}
					if err == nil && nid != "" {
						// The same request goes on in the new run: same follow, same chat bubble, no failure shown.
						if f.OnExtend != nil {
							f.OnExtend(id, nid)
						}
						extends++
						id, fin.RunID, after = nid, nid, 0
						done, failed = nil, nil
						answered = map[string]bool{}
						wait = poll
						continue
					}
				}
				// Out of carry-ons (or none could start): say so plainly, and how to go on.
				try = "Say \"continue\" and " + brand.NAME + " picks up from where it stopped."
			}
			fin.Kind = KindFailed
			fin.Code, fin.Reason, fin.Try = code, reason, try
			return fin, nil
		case v.Status == StNeedsDevice && len(v.Pending) > 0:
			var res []ToolResult
			for _, c := range v.Pending {
				if answered[c.ID] {
					continue
				}
				if f.OnCall != nil {
					f.OnCall(c)
				}
				out, ok := "Error: this computer can't run that tool.", false
				if f.Device != nil {
					out, ok = f.Device(ctx, c)
				}
				fin.DeviceRan = true
				fin.DeviceOK = fin.DeviceOK && ok
				res = append(res, ToolResult{ToolCallID: c.ID, Content: out})
				log = append(log, DoneStep{Name: c.Function.Name, Args: c.Function.Arguments, Result: out, OK: ok})
			}
			if ctx.Err() != nil {
				return fin, ctx.Err()
			}
			if len(res) > 0 {
				var add any
				if f.NewTools != nil {
					add = f.NewTools(v.Pending)
				}
				var err error
				if ta, ok := f.API.(ToolAdder); ok && add != nil {
					err = ta.ToolResultsWithTools(ctx, id, res, add)
				} else {
					err = f.API.ToolResults(ctx, id, res)
				}
				if err != nil && StatusOf(err) != 409 {
					// 409: already answered (another follower or a retry). Anything else: try again.
					fails++
					if fails >= tries {
						return fin, ErrLost
					}
					if err := sleep(ctx, backoff(fails)); err != nil {
						return fin, err
					}
					continue
				}
				for _, r := range res {
					answered[r.ToolCallID] = true
				}
				wait = poll
				continue
			}
		}
		if v.More {
			continue
		}
		if moved {
			wait = poll
		} else if wait < maxPoll {
			wait = wait * 3 / 2
			if wait > maxPoll {
				wait = maxPoll
			}
		}
		if v.RetryInMs > 0 && time.Duration(v.RetryInMs)*time.Millisecond > wait {
			wait = time.Duration(v.RetryInMs) * time.Millisecond
			if wait > 15*time.Second {
				wait = 15 * time.Second
			}
		}
		if err := sleep(ctx, wait); err != nil {
			return fin, err
		}
	}
}

func backoff(n int) time.Duration {
	d := time.Duration(n) * time.Second
	if d > 10*time.Second {
		d = 10 * time.Second
	}
	return d
}

// failReason is an honest reason for a failed / cancelled / expired run, from the failed event
// (gateway 0.8.38), else the older error event or the view's error. Never a provider or model.
func failReason(v *View, e *Event) (code, reason, try string) {
	if e != nil {
		code, reason, try = e.Code, e.Reason, e.Try
		if reason == "" {
			reason = e.MessageText()
		}
	}
	if v.Error != nil {
		if code == "" {
			code = v.Error.Code
		}
		if reason == "" {
			reason = v.Error.Message
		}
	}
	switch v.Status {
	case StCancelled:
		if reason == "" {
			reason = "This task was stopped before it finished."
		}
		if code == "" {
			code = "cancelled"
		}
	case StExpired:
		if reason == "" {
			reason = "This task ran out of time before it finished."
		}
		if code == "" {
			code = "expired"
		}
	}
	if reason == "" {
		reason = brand.NAME + " Cloud couldn't finish this."
	}
	if try == "" {
		switch code {
		case "models_busy":
			try = "Try again in a minute."
		default:
			try = "Ask again and I'll have another go."
		}
	}
	return code, reason, try
}

// ContinueNote is the message that starts a carry-on run: the model was cut off by the step limit (not by the
// user), so it goes on from where it stopped without redoing what already ran. The newest steps are listed with
// their results (clipped), so it knows where it is; older ones are only counted.
func ContinueNote(done []DoneStep) string {
	const keep, clipAt, budget = 24, 700, 14000
	var b strings.Builder
	b.WriteString("[Continue] The last run stopped at its step limit, not because anything failed. Carry on with the same request from exactly where it stopped: don't start over, don't repeat steps that already worked, and don't ask whether to continue. When the request is done, give the final answer.")
	writeRan(&b, done, keep, clipAt, budget)
	return b.String()
}

// VerifyNote (0.25.3) is the message that starts the run checking a request's untested work: the reply
// the last run ended on, why it isn't finished (note: it changed things and never tested them), and
// what already ran on this computer.
func VerifyNote(done []DoneStep, reply, note string) string {
	var b strings.Builder
	b.WriteString("[Check] Your last reply was:\n\n" + clipRunes(strings.TrimSpace(StripFollowups(reply)), 1500) + "\n\n" + note + " Don't start over and don't redo steps that worked; test, fix what fails, then give the final answer (it replaces the last reply, so make it complete).")
	writeRan(&b, done, 24, 700, 14000)
	return b.String()
}

func writeRan(b *strings.Builder, done []DoneStep, keep, clipAt, budget int) {
	if len(done) == 0 {
		return
	}
	start := 0
	if len(done) > keep {
		start = len(done) - keep
	}
	b.WriteString("\n\nWhat already ran on this computer")
	if start > 0 {
		b.WriteString(" (" + itoa(start) + " earlier steps not shown)")
	}
	b.WriteString(":")
	var lines []string
	size := 0
	for i := len(done) - 1; i >= start; i-- {
		d := done[i]
		res := strings.TrimSpace(d.Result)
		if r := []rune(res); len(r) > clipAt {
			res = string(r[:clipAt]) + " …"
		}
		args := strings.TrimSpace(d.Args)
		if r := []rune(args); len(r) > 300 {
			args = string(r[:300]) + " …"
		}
		mark := "ok"
		if !d.OK {
			mark = "failed"
		}
		line := "\n- " + d.Name + " " + args + " → " + mark + ": " + res
		if size+len(line) > budget {
			break
		}
		size += len(line)
		lines = append(lines, line)
	}
	for i := len(lines) - 1; i >= 0; i-- {
		b.WriteString(lines[i])
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var d []byte
	for n > 0 {
		d = append([]byte{byte('0' + n%10)}, d...)
		n /= 10
	}
	return string(d)
}
